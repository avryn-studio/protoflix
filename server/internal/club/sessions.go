package club

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Who is the account behind a request, by its session or by one of its tokens.
type Who struct {
	Account *Account
	Roles   []RoleRef
	// AccountPerms are those of the account's roles; Perms what this request may
	// use: the same for a session, their part for a token.
	AccountPerms []string
	Perms        []string
	Session      *Session // nil for a token
	TokenID      string   // "" for a session
}

// Can says whether the request holds a permission.
func (w *Who) Can(p string) bool { return w != nil && slices.Contains(w.Perms, p) }

// Staff says whether the account is of the team: it holds a permission.
func (w *Who) Staff() bool { return w != nil && len(w.AccountPerms) > 0 }

// Confirmed says whether the session's TOTP was confirmed in the last minutes.
// A token is never confirmed: the sensitive actions are done from a session.
func (w *Who) Confirmed(now time.Time) bool {
	return w.Session != nil && now.Before(w.Session.ConfirmedUntil)
}

// Session is one signed-in device.
type Session struct {
	ID             string    `json:"id"`
	Device         string    `json:"device"`
	CreatedAt      time.Time `json:"created_at"`
	LastSeen       time.Time `json:"last_seen"`
	Current        bool      `json:"current"`
	ConfirmedUntil time.Time `json:"-"`
	hash           string
}

// device sums up a User-Agent: a browser and a system, nothing that tells one
// person from another.
func device(ua string) string {
	browser := "Navigateur"
	for _, b := range []struct{ key, name string }{
		{"Edg/", "Edge"}, {"OPR/", "Opera"}, {"Firefox/", "Firefox"}, {"Chrome/", "Chrome"}, {"Safari/", "Safari"},
		{"curl/", "curl"}, {"Go-http-client", "Programme"},
	} {
		if strings.Contains(ua, b.key) {
			browser = b.name
			break
		}
	}
	system := ""
	for _, o := range []struct{ key, name string }{
		{"Android", "Android"}, {"iPhone", "iPhone"}, {"iPad", "iPad"}, {"Windows", "Windows"},
		{"Mac OS X", "macOS"}, {"CrOS", "ChromeOS"}, {"Linux", "Linux"},
	} {
		if strings.Contains(ua, o.key) {
			system = o.name
			break
		}
	}
	if system == "" {
		return browser
	}
	return browser + " sur " + system
}

// StartSession opens a session for an account and gives its cookie's value. The
// session it replaces, if any, ends: a sign-in always gets a new cookie.
func (s *Service) StartSession(ctx context.Context, accountID, userAgent, previous string) (string, error) {
	t := randomToken()
	now := ms(s.o.Now())
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		if previous != "" {
			if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE hash = ?`, hash(previous)); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE accounts SET last_seen = ? WHERE id = ?`, now, accountID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO sessions (id, hash, account_id, device, created_at, last_seen) VALUES (?, ?, ?, ?, ?, ?)`,
			newID("ses_"), hash(t), accountID, device(userAgent), now, now)
		return err
	})
	return t, err
}

// EndSession ends the session of a cookie.
func (s *Service) EndSession(ctx context.Context, cookie string) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE hash = ?`, hash(cookie))
		return err
	})
}

// whoFor completes a Who with the account's roles.
func (s *Service) whoFor(ctx context.Context, a *Account) (*Who, error) {
	roles, perms, err := rolesOf(ctx, s.db.Reader(), a.ID)
	if err != nil {
		return nil, err
	}
	return &Who{Account: a, Roles: roles, AccountPerms: perms, Perms: perms}, nil
}

// BySession gives who holds a session cookie, nil when nobody: unknown, expired,
// idle too long, or the account is suspended. A session of the team lasts 12 hours.
func (s *Service) BySession(ctx context.Context, cookie string) (*Who, error) {
	if cookie == "" || len(cookie) > 200 {
		return nil, nil
	}
	now := s.o.Now()
	var ses Session
	var accountID string
	var created, seen, confirmed int64
	err := s.db.Reader().QueryRowContext(ctx, `SELECT id, account_id, device, created_at, last_seen, confirmed_until FROM sessions WHERE hash = ?`,
		hash(cookie)).Scan(&ses.ID, &accountID, &ses.Device, &created, &seen, &confirmed)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	ses.CreatedAt, ses.LastSeen, ses.ConfirmedUntil, ses.hash = fromMS(created), fromMS(seen), fromMS(confirmed), hash(cookie)
	a, err := accountByID(ctx, s.db.Reader(), accountID)
	if err != nil {
		return nil, nil
	}
	who, err := s.whoFor(ctx, a)
	if err != nil {
		return nil, err
	}
	life := sessionLife
	if who.Staff() {
		life = staffSessionLife
	}
	if a.Suspended || !a.EmailVerified || now.Sub(ses.CreatedAt) > life || now.Sub(ses.LastSeen) > sessionIdle {
		_ = s.EndSession(ctx, cookie)
		return nil, nil
	}
	// The last activity is written at most once a minute.
	if now.Sub(ses.LastSeen) > time.Minute {
		_ = s.db.WithTx(ctx, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, `UPDATE sessions SET last_seen = ? WHERE id = ?`, ms(now), ses.ID); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, `UPDATE accounts SET last_seen = ? WHERE id = ?`, ms(now), a.ID)
			return err
		})
		ses.LastSeen = now
	}
	ses.Current = true
	who.Session = &ses
	return who, nil
}

// Sessions lists an account's sessions, the latest first.
func (s *Service) Sessions(ctx context.Context, who *Who) ([]Session, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT id, device, created_at, last_seen FROM sessions WHERE account_id = ? ORDER BY last_seen DESC`, who.Account.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Session{}
	for rows.Next() {
		var x Session
		var c, l int64
		if err := rows.Scan(&x.ID, &x.Device, &c, &l); err != nil {
			return nil, err
		}
		x.CreatedAt, x.LastSeen = fromMS(c), fromMS(l)
		x.Current = who.Session != nil && x.ID == who.Session.ID
		out = append(out, x)
	}
	return out, rows.Err()
}

// CloseSession ends one of the account's sessions.
func (s *Service) CloseSession(ctx context.Context, who *Who, id string) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		r, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE id = ? AND account_id = ?`, id, who.Account.ID)
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); n == 0 {
			return Refuse(404, "not_found", "Aucune session de ce nom.")
		}
		return nil
	})
}

// Confirm takes a fresh TOTP code: the session may then do the team's sensitive
// actions for 10 minutes.
func (s *Service) Confirm(ctx context.Context, who *Who, code string) error {
	if who.Session == nil {
		return Refuse(403, "session", "Une confirmation se fait depuis une session.")
	}
	if !who.Account.TOTP {
		return Refuse(403, "totp_required", "Activez d'abord la double authentification.")
	}
	// The session's own counter, counted before the work (audit V1, 9.1).
	if !s.lim.takeAll(s.o.Now(), failureWindow, limit{"own:" + who.Account.ID, maxFailuresPerAccount}) {
		return errRateLimited
	}
	ok, err := s.checkTOTP(ctx, who.Account, code, false)
	if err != nil {
		return err
	}
	if !ok {
		return Refuse(400, "code", "Ce code n'est pas le bon.")
	}
	s.lim.forgive("own:" + who.Account.ID)
	until := s.o.Now().Add(confirmLife)
	who.Session.ConfirmedUntil = until
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE sessions SET confirmed_until = ? WHERE id = ?`, ms(until), who.Session.ID)
		return err
	})
}

// ----- personal API tokens -----

// TokenPrefix starts every personal token.
const TokenPrefix = "pfc_"

// Token is a personal API token, as listed.
type Token struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Permissions []string   `json:"permissions"`
	CreatedAt   time.Time  `json:"created_at"`
	ExpiresAt   time.Time  `json:"expires_at"`
	LastUsed    *time.Time `json:"last_used"`
	Token       string     `json:"token,omitempty"` // once, at its creation
}

// CreateToken makes a personal token with part of the account's permissions, for
// at most a year.
func (s *Service) CreateToken(ctx context.Context, who *Who, name string, perms []string, days int) (*Token, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 60 {
		return nil, Refuse(400, "invalid", "Un nom de jeton de 60 caractères au plus.")
	}
	if days < 1 || days > maxTokenDays {
		return nil, Refuse(400, "invalid", "Un jeton dure de 1 à %d jours.", maxTokenDays)
	}
	for _, p := range perms {
		if !knownPermission(p) {
			return nil, Refuse(400, "invalid", "La permission %q n'existe pas.", p)
		}
	}
	perms = cleanPerms(perms)
	if len(perms) == 0 {
		return nil, Refuse(400, "invalid", "Un jeton porte au moins une permission.")
	}
	if err := beyond(who, perms); err != nil {
		return nil, err
	}
	now := s.o.Now()
	t := &Token{ID: newID("tok_"), Name: name, Permissions: perms, CreatedAt: now.UTC(), ExpiresAt: now.Add(time.Duration(days) * 24 * time.Hour).UTC(),
		Token: TokenPrefix + randomToken()}
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO api_tokens (id, hash, account_id, name, permissions, created_at, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			t.ID, hash(t.Token), who.Account.ID, name, encodePerms(perms), ms(now), ms(t.ExpiresAt)); err != nil {
			return err
		}
		return s.audit(ctx, tx, who, "token.create", t.ID, name+" : "+strings.Join(perms, ", "))
	})
	if err != nil {
		return nil, err
	}
	return t, nil
}

// Tokens lists the account's tokens.
func (s *Service) Tokens(ctx context.Context, who *Who) ([]Token, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT id, name, permissions, created_at, expires_at, last_used FROM api_tokens
		WHERE account_id = ? ORDER BY created_at DESC`, who.Account.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Token{}
	for rows.Next() {
		var t Token
		var p string
		var c, e, l int64
		if err := rows.Scan(&t.ID, &t.Name, &p, &c, &e, &l); err != nil {
			return nil, err
		}
		t.Permissions, t.CreatedAt, t.ExpiresAt, t.LastUsed = parsePerms(p), fromMS(c), fromMS(e), timePtr(l)
		out = append(out, t)
	}
	return out, rows.Err()
}

// DeleteToken revokes one of the account's tokens.
func (s *Service) DeleteToken(ctx context.Context, who *Who, id string) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		r, err := tx.ExecContext(ctx, `DELETE FROM api_tokens WHERE id = ? AND account_id = ?`, id, who.Account.ID)
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); n == 0 {
			return Refuse(404, "not_found", "Aucun jeton de ce nom.")
		}
		return s.audit(ctx, tx, who, "token.delete", id, "")
	})
}

// ByToken gives who holds a personal token, nil when nobody. A token loses what
// its account loses: its permissions are those it was given that the account
// still holds.
func (s *Service) ByToken(ctx context.Context, token string) (*Who, error) {
	if !strings.HasPrefix(token, TokenPrefix) || len(token) > 200 {
		return nil, nil
	}
	now := s.o.Now()
	var id, accountID, p string
	var expires, used int64
	err := s.db.Reader().QueryRowContext(ctx, `SELECT id, account_id, permissions, expires_at, last_used FROM api_tokens WHERE hash = ?`, hash(token)).
		Scan(&id, &accountID, &p, &expires, &used)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !now.Before(fromMS(expires)) {
		return nil, nil
	}
	a, err := accountByID(ctx, s.db.Reader(), accountID)
	if err != nil || a.Suspended || !a.EmailVerified {
		return nil, nil
	}
	who, err := s.whoFor(ctx, a)
	if err != nil {
		return nil, err
	}
	var perms []string
	for _, x := range parsePerms(p) {
		if slices.Contains(who.AccountPerms, x) {
			perms = append(perms, x)
		}
	}
	who.Perms, who.TokenID = perms, id
	if now.Sub(fromMS(used)) > time.Minute {
		_ = s.db.WithTx(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `UPDATE api_tokens SET last_used = ? WHERE id = ?`, ms(now), id)
			return err
		})
	}
	return who, nil
}
