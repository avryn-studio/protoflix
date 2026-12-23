package club

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/mail"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"protoflix/server/internal/sqlitedb"
)

// Account is a row of accounts.
type Account struct {
	ID              string
	Email           string
	Name            string
	EmailVerified   bool
	CreatedAt       time.Time
	LastSeen        time.Time
	Suspended       bool
	SuspendedReason string
	TOTP            bool
	AuthorName      string
	AuthorTerms     string
	AuthorSince     time.Time

	passwordHash string
	totpSecret   []byte
	totpPending  []byte
	totpLastStep int64
}

// Author says whether the account is an author.
func (a *Account) Author() bool { return a.AuthorName != "" }

const accountCols = `id, email, name, password_hash, email_verified, created_at, last_seen, suspended, suspended_reason,
	totp_secret, totp_pending, totp_last_step, coalesce(author_name, ''), coalesce(author_terms, ''), author_since`

type scanner interface{ Scan(dest ...any) error }

func scanAccount(r scanner) (*Account, error) {
	var a Account
	var created, seen, since int64
	if err := r.Scan(&a.ID, &a.Email, &a.Name, &a.passwordHash, &a.EmailVerified, &created, &seen, &a.Suspended, &a.SuspendedReason,
		&a.totpSecret, &a.totpPending, &a.totpLastStep, &a.AuthorName, &a.AuthorTerms, &since); err != nil {
		return nil, err
	}
	a.CreatedAt, a.LastSeen, a.AuthorSince = fromMS(created), fromMS(seen), fromMS(since)
	a.TOTP = len(a.totpSecret) > 0
	return &a, nil
}

func accountByID(ctx context.Context, q querier, id string) (*Account, error) {
	a, err := scanAccount(q.QueryRowContext(ctx, `SELECT `+accountCols+` FROM accounts WHERE id = ?`, id))
	if err == sql.ErrNoRows {
		return nil, Refuse(404, "not_found", "Aucun compte de ce nom.")
	}
	return a, err
}

// accountByEmail gives nil, without an error, when there is none.
func accountByEmail(ctx context.Context, q querier, email string) (*Account, error) {
	a, err := scanAccount(q.QueryRowContext(ctx, `SELECT `+accountCols+` FROM accounts WHERE email = ?`, email))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return a, err
}

// Account gives an account by its id.
func (s *Service) Account(ctx context.Context, id string) (*Account, error) {
	return accountByID(ctx, s.db.Reader(), id)
}

// ----- what is typed -----

func cleanEmail(email string) (string, error) {
	email = strings.TrimSpace(email)
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email || len(email) > 254 || !strings.Contains(email, "@") {
		return "", Refuse(400, "email", "Cette adresse électronique n'est pas valable.")
	}
	return strings.ToLower(email), nil
}

func cleanName(name string, max int) (string, error) {
	name = strings.TrimSpace(name)
	n := utf8.RuneCountInString(name)
	if n < 1 || n > max || strings.IndexFunc(name, unicode.IsControl) >= 0 || !utf8.ValidString(name) {
		return "", Refuse(400, "name", "Un nom de 1 à %d caractères.", max)
	}
	return name, nil
}

func checkPassword(password, email, name string) error {
	if utf8.RuneCountInString(password) < minPassword {
		return Refuse(400, "password", "Un mot de passe de %d caractères au moins.", minPassword)
	}
	if len(password) > maxPassword {
		return Refuse(400, "password", "Un mot de passe de %d octets au plus.", maxPassword)
	}
	p := strings.ToLower(strings.TrimSpace(password))
	if p == strings.ToLower(email) || p == strings.ToLower(strings.TrimSpace(name)) {
		return Refuse(400, "password", "Le mot de passe ne peut pas être votre adresse ni votre nom.")
	}
	return nil
}

// ----- the journal -----

// Audit writes an entry of the team's journal.
func (s *Service) Audit(ctx context.Context, tx *sql.Tx, who *Who, action, target, detail string) error {
	return s.audit(ctx, tx, who, action, target, detail)
}

func (s *Service) audit(ctx context.Context, tx *sql.Tx, who *Who, action, target, detail string) error {
	var id, name string
	if who != nil && who.Account != nil {
		id, name = who.Account.ID, who.Account.Name
		if who.TokenID != "" {
			name += " (jeton)"
		}
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO audit (at, actor_id, actor_name, action, target, detail) VALUES (?, ?, ?, ?, ?, ?)`,
		ms(s.o.Now()), id, name, action, target, detail)
	return err
}

// ----- signing up -----

// verifyData goes with a sign-up's link. Links made before 2026-12-22 also hold a
// password's hash, which is ignored.
type verifyData struct {
	Name string `json:"name"`
}

// SignUp opens an account, to be verified by a link. The answer is the same
// whether the address has an account or not: the address learns it by mail.
//
// No password is taken here: it is chosen once the link is open (Verify). Anybody
// can sign up again with an address still waiting, and every link reaches its
// holder: a password typed here would be a stranger's as easily as theirs, and
// following the wrong link would give the account away (audit 2026-12, D2).
func (s *Service) SignUp(ctx context.Context, email, name, ip string) error {
	if s.o.SignupClosed {
		return Refuse(403, "signup_closed", "Les inscriptions ouvrent bientôt : pour l'instant, les comptes sont réservés à l'équipe.")
	}
	email, err := cleanEmail(email)
	if err != nil {
		return err
	}
	if name, err = cleanName(name, 80); err != nil {
		return err
	}
	now := s.o.Now()
	if !s.lim.take("signup:"+ipKey(ip), now, 24*time.Hour, maxSignupsPerIPDay) {
		return Refuse(429, "rate_limited", "Trop d'inscriptions depuis cette adresse aujourd'hui.")
	}
	if !s.lim.take("link:"+email, now, time.Hour, maxLinksPerHour) {
		return Refuse(429, "rate_limited", "Trop de messages demandés pour cette adresse : réessayez dans une heure.")
	}
	data, _ := json.Marshal(verifyData{Name: name})
	t := randomToken()
	exists := false
	err = s.db.WithTx(ctx, func(tx *sql.Tx) error {
		a, err := accountByEmail(ctx, tx, email)
		if err != nil {
			return err
		}
		if a != nil && a.EmailVerified {
			exists = true
			return nil
		}
		id := newID("acc_")
		if a == nil {
			// s.dummy: the hash of a secret nobody keeps, until the link sets a real one.
			if _, err := tx.ExecContext(ctx, `INSERT INTO accounts (id, email, name, password_hash, created_at) VALUES (?, ?, ?, ?, ?)`,
				id, email, name, s.dummy, ms(now)); err != nil {
				return err
			}
		} else {
			id = a.ID
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO links (hash, account_id, kind, data, expires_at) VALUES (?, ?, 'verify', ?, ?)`,
			hash(t), id, string(data), ms(now.Add(verifyLife)))
		return err
	})
	if err != nil {
		return err
	}
	if exists {
		s.Mail(email, "Votre compte ProtoFlix existe déjà", fmt.Sprintf("Bonjour,\n\nQuelqu'un, peut-être vous, a voulu ouvrir un compte sur protoflix.club avec cette adresse. Elle a déjà un compte.\n\nVous avez oublié votre mot de passe ? Demandez-en un nouveau ici :\n\n%s\n\nSi vous n'avez rien demandé, ignorez ce message : rien n'a changé.\n%s",
			s.Link("/compte/"), signature))
		return nil
	}
	s.Mail(email, "Confirmez votre adresse pour ProtoFlix", fmt.Sprintf("Bonjour %s,\n\nPour ouvrir votre compte sur protoflix.club, confirmez votre adresse et choisissez votre mot de passe en suivant ce lien dans les 24 heures :\n\n%s\n\nSans cette confirmation, la demande est oubliée au bout d'un jour.\nSi vous n'avez rien demandé, ignorez ce message : rien ne se passera.\n%s",
		name, s.Link("/compte/?verifier="+t), signature))
	return nil
}

// readLink reads a link without using it. kinds are those accepted.
func (s *Service) readLink(ctx context.Context, q querier, token string, kinds ...string) (accountID, kind, data string, err error) {
	if token == "" || len(token) > 200 {
		return "", "", "", errLink
	}
	var expires int64
	err = q.QueryRowContext(ctx, `SELECT account_id, kind, data, expires_at FROM links WHERE hash = ?`, hash(token)).Scan(&accountID, &kind, &data, &expires)
	if err == sql.ErrNoRows {
		return "", "", "", errLink
	}
	if err != nil {
		return "", "", "", err
	}
	if !slices.Contains(kinds, kind) || !s.o.Now().Before(fromMS(expires)) {
		return "", "", "", errLink
	}
	return accountID, kind, data, nil
}

// takeLink uses a link once. kinds are those accepted.
func (s *Service) takeLink(ctx context.Context, tx *sql.Tx, token string, kinds ...string) (accountID, kind, data string, err error) {
	if accountID, kind, data, err = s.readLink(ctx, tx, token, kinds...); err != nil {
		return "", "", "", err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM links WHERE hash = ?`, hash(token)); err != nil {
		return "", "", "", err
	}
	return accountID, kind, data, nil
}

// Verify follows a link that confirms an address: a new account's, or the new
// address of an account.
//
// A new account's password is chosen here, by who opened the link. Without one the
// refusal is "password_required"; neither it nor a refused password costs the link.
func (s *Service) Verify(ctx context.Context, token, password string) (*Account, error) {
	id, kind, data, err := s.readLink(ctx, s.db.Reader(), token, "verify", "email")
	if err != nil {
		return nil, err
	}
	var d verifyData
	h := ""
	if kind == "verify" {
		if err := json.Unmarshal([]byte(data), &d); err != nil {
			return nil, errLink
		}
		if password == "" {
			return nil, Refuse(400, "password_required", "Choisissez le mot de passe de votre compte.")
		}
		a, err := accountByID(ctx, s.db.Reader(), id)
		if err != nil {
			return nil, err
		}
		if err := checkPassword(password, a.Email, d.Name); err != nil {
			return nil, err
		}
		if h, err = s.hasher.Hash(ctx, password); err != nil {
			return nil, err
		}
	}
	var out *Account
	before := "" // the address an account leaves
	err = s.db.WithTx(ctx, func(tx *sql.Tx) error {
		// Used only now: of two requests with the same link, one wins.
		if _, _, _, err := s.takeLink(ctx, tx, token, kind); err != nil {
			return err
		}
		switch kind {
		case "verify":
			if _, err := tx.ExecContext(ctx, `UPDATE accounts SET email_verified = 1, name = ?, password_hash = ? WHERE id = ?`, d.Name, h, id); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM links WHERE account_id = ? AND kind = 'verify'`, id); err != nil {
				return err
			}
		case "email":
			old, err := accountByID(ctx, tx, id)
			if err != nil {
				return err
			}
			before = old.Email
			if _, err := tx.ExecContext(ctx, `UPDATE accounts SET email = ?, email_verified = 1 WHERE id = ?`, data, id); err != nil {
				if sqlitedb.IsUniqueViolation(err) {
					return Refuse(409, "taken", "Cette adresse a déjà un compte.")
				}
				return err
			}
		}
		var err error
		out, err = accountByID(ctx, tx, id)
		return err
	})
	if err == nil && before != "" {
		s.Mail(before, "L'adresse de votre compte ProtoFlix a changé", fmt.Sprintf("Bonjour %s,\n\nVotre compte protoflix.club utilise maintenant une autre adresse : celle-ci n'y donne plus accès.\n\nSi ce n'est pas vous, écrivez tout de suite à l'équipe.\n%s", out.Name, signature))
	}
	return out, err
}

// ----- signing in -----

// SignIn checks an address and a password. An account with TOTP gives a challenge
// instead, to be answered with SignInTOTP. A refusal never says whether the
// address has an account.
func (s *Service) SignIn(ctx context.Context, email, password, ip string) (*Account, string, error) {
	now := s.o.Now()
	email = strings.ToLower(strings.TrimSpace(email))
	// Counted before the password is checked, given back when it is right. An account's own counter is
	// per network: a stranger's tries do not lock its owner out (audit V1, 9.1).
	net := ipKey(ip)
	keys := []limit{{"failip:" + net, maxFailuresPerIP}, {"fail:" + email + "|" + net, maxFailuresPerAccount}, {"failall:" + email, maxFailuresAllNets}}
	if !s.lim.takeAll(now, failureWindow, keys...) {
		return nil, "", errRateLimited
	}
	fail := func() (*Account, string, error) {
		return nil, "", errCredentials
	}
	if len(password) > maxPassword || len(email) > 254 {
		return fail()
	}
	a, err := accountByEmail(ctx, s.db.Reader(), email)
	if err != nil {
		return nil, "", err
	}
	if a == nil || !a.EmailVerified {
		_, _, _ = s.hasher.Verify(ctx, password, s.dummy) // the same time either way
		return fail()
	}
	ok, rehash, err := s.hasher.Verify(ctx, password, a.passwordHash)
	if err != nil {
		return nil, "", err
	}
	if !ok {
		return fail()
	}
	if rehash {
		if h, err := s.hasher.Hash(ctx, password); err == nil {
			_ = s.setPassword(ctx, a.ID, h)
		}
	}
	s.lim.forgive("failip:"+net, "failall:"+email)
	if !a.TOTP {
		// With a second factor, the account's counter waits for the code: a known password must not
		// give each new challenge a fresh budget of codes.
		s.lim.reset("fail:" + email + "|" + net)
	}
	return s.signedIn(ctx, a, email)
}

// signedIn ends a first step: a suspended account stops here, one with TOTP gets
// a challenge.
func (s *Service) signedIn(ctx context.Context, a *Account, limitKey string) (*Account, string, error) {
	if a.Suspended {
		return nil, "", Refuse(403, "suspended", "Ce compte est suspendu. Écrivez à l'équipe de ProtoFlix pour en savoir plus.")
	}
	if !a.TOTP {
		return a, "", nil
	}
	c := randomToken()
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO challenges (hash, account_id, expires_at) VALUES (?, ?, ?)`, hash(c), a.ID, ms(s.o.Now().Add(challengeLife)))
		return err
	})
	return nil, c, err
}

// SignInTOTP answers a challenge with a TOTP code or a recovery code.
func (s *Service) SignInTOTP(ctx context.Context, challenge, code, ip string) (*Account, error) {
	now := s.o.Now()
	net := ipKey(ip)
	expired := Refuse(400, "challenge", "Cette connexion a expiré : recommencez.")
	if challenge == "" || len(challenge) > 200 {
		return nil, expired
	}
	var accountID string
	var expires int64
	var attempts int
	err := s.db.Reader().QueryRowContext(ctx, `SELECT account_id, expires_at, attempts FROM challenges WHERE hash = ?`, hash(challenge)).Scan(&accountID, &expires, &attempts)
	if err == sql.ErrNoRows || (err == nil && (!now.Before(fromMS(expires)) || attempts >= maxChallengeAttempts)) {
		return nil, expired
	}
	if err != nil {
		return nil, err
	}
	a, err := accountByID(ctx, s.db.Reader(), accountID)
	if err != nil {
		return nil, expired
	}
	// Codes are counted per account whatever the network, and a right password does not reset them
	// (audit V1, 9.1).
	if !s.lim.takeAll(now, failureWindow, limit{"failip:" + net, maxFailuresPerIP}, limit{"totp:" + a.ID, maxFailuresPerAccount}) {
		return nil, errRateLimited
	}
	// The attempt is counted before the code is read, in one statement: simultaneous tries cannot
	// all pass the cap of a challenge.
	var counted int64
	err = s.db.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE challenges SET attempts = attempts + 1 WHERE hash = ? AND attempts < ? AND expires_at > ?`,
			hash(challenge), maxChallengeAttempts, ms(now))
		if err != nil {
			return err
		}
		counted, err = res.RowsAffected()
		return err
	})
	if err != nil {
		return nil, err
	}
	if counted == 0 {
		return nil, expired
	}
	ok, err := s.checkTOTP(ctx, a, code, true)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, Refuse(400, "code", "Ce code n'est pas le bon.")
	}
	if err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM challenges WHERE hash = ?`, hash(challenge))
		return err
	}); err != nil {
		return nil, err
	}
	if a.Suspended {
		return nil, Refuse(403, "suspended", "Ce compte est suspendu.")
	}
	s.lim.forgive("failip:" + net)
	s.lim.reset("totp:" + a.ID)
	s.lim.reset("fail:" + a.Email + "|" + net)
	return a, nil
}

// checkTOTP takes a TOTP code once, or, when allowed, a recovery code once.
func (s *Service) checkTOTP(ctx context.Context, a *Account, code string, recovery bool) (bool, error) {
	if !a.TOTP {
		return false, nil
	}
	code = cleanCode(code)
	if recovery && normalizeRecovery(code) != "" && len(code) != totpDigits {
		var used bool
		err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
			r, err := tx.ExecContext(ctx, `DELETE FROM recovery_codes WHERE account_id = ? AND hash = ?`, a.ID, s.recoveryHash(a.ID, code))
			if err != nil {
				return err
			}
			n, _ := r.RowsAffected()
			used = n == 1
			return nil
		})
		if used {
			left, _ := s.count(ctx, `SELECT count(*) FROM recovery_codes WHERE account_id = ?`, a.ID)
			s.Mail(a.Email, "Un code de secours a servi", fmt.Sprintf("Bonjour %s,\n\nUn code de secours vient de servir pour votre compte protoflix.club. Il vous en reste %d.\n\nSi ce n'est pas vous, changez votre mot de passe et écrivez à l'équipe.\n%s", a.Name, left, signature))
		}
		return used, err
	}
	secret, err := s.unseal(a.ID, a.totpSecret)
	if err != nil {
		return false, err
	}
	step := totpMatch(secret, code, s.o.Now(), a.totpLastStep)
	if step == 0 {
		return false, nil
	}
	// The step only grows: two requests with the same code, one wins.
	var ok bool
	err = s.db.WithTx(ctx, func(tx *sql.Tx) error {
		r, err := tx.ExecContext(ctx, `UPDATE accounts SET totp_last_step = ? WHERE id = ? AND totp_last_step < ?`, step, a.ID, step)
		if err != nil {
			return err
		}
		n, _ := r.RowsAffected()
		ok = n == 1
		return nil
	})
	if ok {
		a.totpLastStep = step
	}
	return ok, err
}

// SendLink mails a link to sign in, valid 15 minutes and once, to an address
// with an account. The answer is the same either way.
func (s *Service) SendLink(ctx context.Context, email, ip string) error {
	return s.sendLink(ctx, email, "signin", ip)
}

// Forgot mails a link to choose a new password.
func (s *Service) Forgot(ctx context.Context, email, ip string) error {
	return s.sendLink(ctx, email, "reset", ip)
}

func (s *Service) sendLink(ctx context.Context, email, kind, ip string) error {
	email, err := cleanEmail(email)
	if err != nil {
		return err
	}
	now := s.o.Now()
	// Per network and address, then for the address from every network: a stranger cannot use up the
	// links of an account whose owner asks from elsewhere (audit V1, 9.1).
	net := ipKey(ip)
	if !s.lim.takeAll(now, time.Hour, limit{"linkip:" + net, 2 * maxLinksPerHour}, limit{"link:" + email + "|" + net, maxLinksPerHour},
		limit{"linkall:" + email, 4 * maxLinksPerHour}) {
		return Refuse(429, "rate_limited", "Trop de messages demandés pour cette adresse : réessayez dans une heure.")
	}
	a, err := accountByEmail(ctx, s.db.Reader(), email)
	if err != nil {
		return err
	}
	if a == nil || !a.EmailVerified || a.Suspended {
		return nil
	}
	t := randomToken()
	err = s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO links (hash, account_id, kind, expires_at) VALUES (?, ?, ?, ?)`, hash(t), a.ID, kind, ms(now.Add(linkLife)))
		return err
	})
	if err != nil {
		return err
	}
	if kind == "reset" {
		s.Mail(email, "Choisir un nouveau mot de passe ProtoFlix", fmt.Sprintf("Bonjour %s,\n\nPour choisir un nouveau mot de passe, suivez ce lien dans les 15 minutes. Il ne sert qu'une fois :\n\n%s\n\nSi vous n'avez rien demandé, ignorez ce message : votre mot de passe ne change pas.\n%s",
			a.Name, s.Link("/compte/?oubli="+t), signature))
		return nil
	}
	s.Mail(email, "Votre lien de connexion ProtoFlix", fmt.Sprintf("Bonjour %s,\n\nPour vous connecter à protoflix.club, suivez ce lien dans les 15 minutes. Il ne sert qu'une fois :\n\n%s\n\nSi vous n'avez rien demandé, ignorez ce message : personne ne pourra s'en servir sans votre boîte.\n%s",
		a.Name, s.Link("/compte/?lien="+t), signature))
	return nil
}

// UseLink follows a link to sign in. With TOTP, a challenge comes instead.
func (s *Service) UseLink(ctx context.Context, token string) (*Account, string, error) {
	var a *Account
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		id, _, _, err := s.takeLink(ctx, tx, token, "signin")
		if err != nil {
			return err
		}
		a, err = accountByID(ctx, tx, id)
		return err
	})
	if err != nil {
		return nil, "", err
	}
	return s.signedIn(ctx, a, a.Email)
}

// Reset follows a link to choose a new password. Every session ends.
func (s *Service) Reset(ctx context.Context, token, password string) error {
	var a *Account
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		var err error
		if token == "" {
			return errLink
		}
		var id string
		var expires int64
		var kind string
		err = tx.QueryRowContext(ctx, `SELECT account_id, kind, expires_at FROM links WHERE hash = ?`, hash(token)).Scan(&id, &kind, &expires)
		if err == sql.ErrNoRows || (err == nil && (kind != "reset" || !s.o.Now().Before(fromMS(expires)))) {
			return errLink
		}
		if err != nil {
			return err
		}
		a, err = accountByID(ctx, tx, id)
		return err
	})
	if err != nil {
		return err
	}
	// The password is checked before the link is used: a refused password does
	// not cost the link.
	if err := checkPassword(password, a.Email, a.Name); err != nil {
		return err
	}
	h, err := s.hasher.Hash(ctx, password)
	if err != nil {
		return err
	}
	err = s.db.WithTx(ctx, func(tx *sql.Tx) error {
		if _, _, _, err := s.takeLink(ctx, tx, token, "reset"); err != nil {
			return err
		}
		for _, q := range []string{`UPDATE accounts SET password_hash = ? WHERE id = ?`} {
			if _, err := tx.ExecContext(ctx, q, h, a.ID); err != nil {
				return err
			}
		}
		// Personal tokens end too: a reset takes an account back (audit V1, 9.1).
		for _, q := range []string{`DELETE FROM sessions WHERE account_id = ?`, `DELETE FROM challenges WHERE account_id = ?`, `DELETE FROM links WHERE account_id = ? AND kind IN ('reset', 'signin', 'email')`, `DELETE FROM api_tokens WHERE account_id = ?`} {
			if _, err := tx.ExecContext(ctx, q, a.ID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.Mail(a.Email, "Votre mot de passe ProtoFlix a changé", fmt.Sprintf("Bonjour %s,\n\nVotre mot de passe vient de changer, et vos sessions sont fermées.\n\nSi ce n'est pas vous, demandez tout de suite un nouveau mot de passe et écrivez à l'équipe.\n%s", a.Name, signature))
	return nil
}

func (s *Service) setPassword(ctx context.Context, id, h string) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE accounts SET password_hash = ? WHERE id = ?`, h, id)
		return err
	})
}

// checkOwnPassword verifies the password of a signed-in account, counted as a
// failure when wrong.
func (s *Service) checkOwnPassword(ctx context.Context, a *Account, password string) error {
	// A signed-in account's own checks: counted apart from sign-in, which strangers can reach
	// (audit V1, 9.1); counted before the work.
	if !s.lim.takeAll(s.o.Now(), failureWindow, limit{"own:" + a.ID, maxFailuresPerAccount}) {
		return errRateLimited
	}
	if len(password) <= maxPassword {
		if ok, _, err := s.hasher.Verify(ctx, password, a.passwordHash); err != nil {
			return err
		} else if ok {
			s.lim.forgive("own:" + a.ID)
			return nil
		}
	}
	return Refuse(403, "password", "Ce mot de passe n'est pas le bon.")
}

// checkOwnCode takes a code of a signed-in account, or a recovery code, after its
// password: a wrong one is counted as a failure.
func (s *Service) checkOwnCode(ctx context.Context, a *Account, code string) error {
	if !s.lim.takeAll(s.o.Now(), failureWindow, limit{"own:" + a.ID, maxFailuresPerAccount}) {
		return errRateLimited
	}
	ok, err := s.checkTOTP(ctx, a, code, true)
	if err != nil {
		return err
	}
	if !ok {
		return Refuse(400, "code", "Ce code n'est pas le bon.")
	}
	s.lim.forgive("own:" + a.ID)
	return nil
}

// ----- the account itself -----

// Rename changes the name shown.
func (s *Service) Rename(ctx context.Context, who *Who, name string) error {
	name, err := cleanName(name, 80)
	if err != nil {
		return err
	}
	who.Account.Name = name
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE accounts SET name = ? WHERE id = ?`, name, who.Account.ID)
		return err
	})
}

// ChangePassword changes the password, and ends the other sessions. revokeTokens
// ends the personal tokens too: whoever had the old password may have made one, but
// a routine change need not stop the programs that use them, so the account chooses.
func (s *Service) ChangePassword(ctx context.Context, who *Who, current, password string, revokeTokens bool) error {
	a := who.Account
	if err := s.checkOwnPassword(ctx, a, current); err != nil {
		return err
	}
	if err := checkPassword(password, a.Email, a.Name); err != nil {
		return err
	}
	h, err := s.hasher.Hash(ctx, password)
	if err != nil {
		return err
	}
	keep := ""
	if who.Session != nil {
		keep = who.Session.ID
	}
	err = s.db.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE accounts SET password_hash = ? WHERE id = ?`, h, a.ID); err != nil {
			return err
		}
		// What was asked with the old password ends with it: a change of address above all, whose link
		// would give the account to whoever asked for it (audit 2026-12).
		if _, err := tx.ExecContext(ctx, `DELETE FROM links WHERE account_id = ? AND kind IN ('reset', 'signin', 'email')`, a.ID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM challenges WHERE account_id = ?`, a.ID); err != nil {
			return err
		}
		if revokeTokens {
			if _, err := tx.ExecContext(ctx, `DELETE FROM api_tokens WHERE account_id = ?`, a.ID); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE account_id = ? AND id != ?`, a.ID, keep)
		return err
	})
	if err != nil {
		return err
	}
	tokens := ""
	if left, err := s.count(ctx, `SELECT count(*) FROM api_tokens WHERE account_id = ? AND expires_at > ?`, a.ID, ms(s.o.Now())); err == nil && left > 0 {
		tokens = " Vos jetons d'API restent valables : révoquez dans « Mon compte » ceux que vous ne reconnaissez pas."
	} else if revokeTokens {
		tokens = " Vos jetons d'API ne servent plus."
	}
	s.Mail(a.Email, "Votre mot de passe ProtoFlix a changé", fmt.Sprintf("Bonjour %s,\n\nVotre mot de passe vient de changer, et vos autres sessions sont fermées.%s\n\nSi ce n'est pas vous, demandez tout de suite un nouveau mot de passe et écrivez à l'équipe.\n%s", a.Name, tokens, signature))
	return nil
}

// ChangeEmail sends a link to the new address; the address changes when it is
// followed. An address that already has an account gets nothing, and the answer
// is the same.
//
// With TOTP on, a code is asked too: the address receives the links to sign in and
// to reset the password (audit 2026-12, D3).
func (s *Service) ChangeEmail(ctx context.Context, who *Who, email, password, code string) error {
	a := who.Account
	if err := s.checkOwnPassword(ctx, a, password); err != nil {
		return err
	}
	email, err := cleanEmail(email)
	if err != nil {
		return err
	}
	if email == a.Email {
		return Refuse(400, "email", "C'est déjà votre adresse.")
	}
	if a.TOTP {
		if strings.TrimSpace(code) == "" {
			return Refuse(400, "code", "Donnez aussi le code de votre application d'authentification.")
		}
		if err := s.checkOwnCode(ctx, a, code); err != nil {
			return err
		}
	}
	now := s.o.Now()
	if !s.lim.take("link:"+email, now, time.Hour, maxLinksPerHour) {
		return errRateLimited
	}
	other, err := accountByEmail(ctx, s.db.Reader(), email)
	if err != nil {
		return err
	}
	if other != nil {
		return nil
	}
	t := randomToken()
	err = s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO links (hash, account_id, kind, data, expires_at) VALUES (?, ?, 'email', ?, ?)`, hash(t), a.ID, email, ms(now.Add(verifyLife)))
		return err
	})
	if err != nil {
		return err
	}
	s.Mail(email, "Confirmez votre nouvelle adresse pour ProtoFlix", fmt.Sprintf("Bonjour %s,\n\nPour que votre compte protoflix.club passe à cette adresse, suivez ce lien dans les 24 heures :\n\n%s\n\nSi vous n'avez rien demandé, ignorez ce message.\n%s",
		a.Name, s.Link("/compte/?verifier="+t), signature))
	s.Mail(a.Email, "Changement d'adresse demandé", fmt.Sprintf("Bonjour %s,\n\nUn changement d'adresse vers %s vient d'être demandé pour votre compte protoflix.club. Il se fera quand le lien envoyé à cette adresse sera suivi.\n\nSi ce n'est pas vous, changez votre mot de passe.\n%s", a.Name, email, signature))
	return nil
}

// DeleteSelf erases the account, asked by the account with its password.
func (s *Service) DeleteSelf(ctx context.Context, who *Who, password string) error {
	if err := s.checkOwnPassword(ctx, who.Account, password); err != nil {
		return err
	}
	if slices.ContainsFunc(who.Roles, func(r RoleRef) bool { return r.ID == OwnerRole }) {
		n, err := s.count(ctx, `SELECT count(*) FROM account_roles a JOIN accounts c ON c.id = a.account_id WHERE a.role_id = ? AND c.suspended = 0`, OwnerRole)
		if err != nil {
			return err
		}
		if n <= 1 {
			return Refuse(409, "last_owner", "Vous êtes le seul propriétaire : désignez-en un autre avant de partir.")
		}
	}
	return s.deleteAccount(ctx, who.Account.ID)
}

// deleteAccount erases an account: its sessions, follows, ratings, exchanges and
// files. Its reports stay for the team, without its name; its published modules
// stay in the repository with the author's name, as the terms say.
func (s *Service) deleteAccount(ctx context.Context, id string) error {
	s.mu.Lock()
	hooks := slices.Clone(s.onDelete)
	s.mu.Unlock()
	for _, fn := range hooks {
		fn(ctx, id)
	}
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM accounts WHERE id = ?`, id)
		return err
	})
}

// BecomeAuthor accepts the authors' terms, in a version, under an author's name.
func (s *Service) BecomeAuthor(ctx context.Context, who *Who, name, terms string) error {
	name, err := cleanName(name, 80)
	if err != nil {
		return err
	}
	if utf8.RuneCountInString(name) < 2 {
		return Refuse(400, "name", "Un nom d'auteur de 2 caractères au moins.")
	}
	terms = strings.TrimSpace(terms)
	if terms == "" || len(terms) > 40 {
		return Refuse(400, "terms", "Acceptez les conditions des auteurs.")
	}
	a := who.Account
	if !s.o.AuthorsOpen && !who.Staff() && !a.Author() {
		return Refuse(403, "authors_closed", "Proposer vos modules ouvrira avec la version 2.0 de ProtoFlix.")
	}
	since := a.AuthorSince
	if since.IsZero() {
		since = s.o.Now()
	}
	err = s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE accounts SET author_name = ?, author_terms = ?, author_since = ? WHERE id = ?`, name, terms, ms(since), a.ID)
		if sqlitedb.IsUniqueViolation(err) {
			return Refuse(409, "taken", "Un autre auteur porte déjà ce nom.")
		}
		return err
	})
	if err != nil {
		return err
	}
	a.AuthorName, a.AuthorTerms, a.AuthorSince = name, terms, since.UTC()
	return nil
}

// ----- TOTP -----

// StartTOTP prepares a TOTP secret, active once a first code proves it.
//
// The password is asked first (audit V1, 9.1): a stolen session alone would otherwise
// put the thief's phone on the account, and lock its owner out.
func (s *Service) StartTOTP(ctx context.Context, who *Who, password string) (secret, uri string, err error) {
	a := who.Account
	if a.TOTP {
		return "", "", Refuse(409, "totp_enabled", "La double authentification est déjà active.")
	}
	if err := s.checkOwnPassword(ctx, a, password); err != nil {
		return "", "", err
	}
	k := newTOTPSecret()
	err = s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE accounts SET totp_pending = ? WHERE id = ?`, s.seal(a.ID, k), a.ID)
		return err
	})
	return b32.EncodeToString(k), totpURI(a.Email, k), err
}

// EnableTOTP activates the secret prepared, on a first good code, and gives the
// recovery codes, shown this once.
func (s *Service) EnableTOTP(ctx context.Context, who *Who, code string) ([]string, error) {
	a, err := accountByID(ctx, s.db.Reader(), who.Account.ID)
	if err != nil {
		return nil, err
	}
	if a.TOTP {
		return nil, Refuse(409, "totp_enabled", "La double authentification est déjà active.")
	}
	if len(a.totpPending) == 0 {
		return nil, Refuse(409, "totp_start", "Commencez par afficher le secret à ajouter à votre application.")
	}
	secret, err := s.unseal(a.ID, a.totpPending)
	if err != nil {
		return nil, err
	}
	now := s.o.Now()
	if !s.lim.takeAll(now, failureWindow, limit{"own:" + a.ID, maxFailuresPerAccount}) {
		return nil, errRateLimited
	}
	step := totpMatch(secret, cleanCode(code), now, a.totpLastStep)
	if step == 0 {
		return nil, Refuse(400, "code", "Ce code n'est pas le bon : vérifiez l'heure de votre téléphone.")
	}
	s.lim.forgive("own:" + a.ID)
	codes := make([]string, recoveryCodes)
	err = s.db.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE accounts SET totp_secret = totp_pending, totp_pending = NULL, totp_last_step = ? WHERE id = ?`, step, a.ID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM recovery_codes WHERE account_id = ?`, a.ID); err != nil {
			return err
		}
		for i := range codes {
			codes[i] = newRecoveryCode()
			if _, err := tx.ExecContext(ctx, `INSERT INTO recovery_codes (account_id, hash) VALUES (?, ?)`, a.ID, s.recoveryHash(a.ID, codes[i])); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	who.Account.TOTP = true
	s.Mail(a.Email, "Double authentification activée", fmt.Sprintf("Bonjour %s,\n\nLa double authentification est maintenant active sur votre compte protoflix.club. Gardez vos codes de secours en lieu sûr.\n\nSi ce n'est pas vous, écrivez tout de suite à l'équipe.\n%s", a.Name, signature))
	return codes, nil
}

// DisableTOTP turns TOTP off, with the password and a code. The team keeps it.
func (s *Service) DisableTOTP(ctx context.Context, who *Who, password, code string) error {
	a := who.Account
	if who.Staff() {
		return Refuse(403, "totp_staff", "La double authentification est obligatoire pour l'équipe.")
	}
	if !a.TOTP {
		return Refuse(409, "totp_disabled", "La double authentification n'est pas active.")
	}
	if err := s.checkOwnPassword(ctx, a, password); err != nil {
		return err
	}
	if err := s.checkOwnCode(ctx, a, code); err != nil {
		return err
	}
	if err := s.clearTOTP(ctx, nil, a.ID); err != nil {
		return err
	}
	a.TOTP = false
	s.Mail(a.Email, "Double authentification désactivée", fmt.Sprintf("Bonjour %s,\n\nLa double authentification vient d'être désactivée sur votre compte protoflix.club.\n\nSi ce n'est pas vous, changez votre mot de passe et écrivez à l'équipe.\n%s", a.Name, signature))
	return nil
}

func (s *Service) clearTOTP(ctx context.Context, tx *sql.Tx, id string) error {
	run := func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE accounts SET totp_secret = NULL, totp_pending = NULL WHERE id = ?`, id); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM recovery_codes WHERE account_id = ?`, id)
		return err
	}
	if tx != nil {
		return run(tx)
	}
	return s.db.WithTx(ctx, run)
}

// ----- what the site shows of an account -----

// AuthorView is the author's part of an account.
type AuthorView struct {
	Name         string    `json:"name"`
	TermsVersion string    `json:"terms_version"`
	Since        time.Time `json:"since"`
}

// AccountView is GET /api/account.
type AccountView struct {
	ID             string      `json:"id"`
	Email          string      `json:"email"`
	Name           string      `json:"name"`
	EmailVerified  bool        `json:"email_verified"`
	CreatedAt      time.Time   `json:"created_at"`
	TOTP           bool        `json:"totp"`
	Author         *AuthorView `json:"author"`
	Roles          []RoleRef   `json:"roles"`
	Permissions    []string    `json:"permissions"`
	Staff          bool        `json:"staff"`
	ConfirmedUntil *time.Time  `json:"confirmed_until"`
}

// View gives what the site shows of the account behind a request.
func (s *Service) View(who *Who) AccountView {
	a := who.Account
	v := AccountView{ID: a.ID, Email: a.Email, Name: a.Name, EmailVerified: a.EmailVerified, CreatedAt: a.CreatedAt, TOTP: a.TOTP,
		Roles: who.Roles, Permissions: who.Perms, Staff: who.Staff()}
	if v.Roles == nil {
		v.Roles = []RoleRef{}
	}
	if v.Permissions == nil {
		v.Permissions = []string{}
	}
	if a.Author() {
		v.Author = &AuthorView{Name: a.AuthorName, TermsVersion: a.AuthorTerms, Since: a.AuthorSince}
	}
	if who.Session != nil && s.o.Now().Before(who.Session.ConfirmedUntil) {
		t := who.Session.ConfirmedUntil.UTC()
		v.ConfirmedUntil = &t
	}
	return v
}

// WhoOf gives the Who of an account, without a session: for the views right
// after a sign-in, and the tools.
func (s *Service) WhoOf(ctx context.Context, a *Account) (*Who, error) { return s.whoFor(ctx, a) }

// CreateVerified makes a verified account at once, without a mail: for the seed of
// the dev mode and for tests.
func (s *Service) CreateVerified(ctx context.Context, email, password, name string) (*Account, error) {
	email, err := cleanEmail(email)
	if err != nil {
		return nil, err
	}
	if name, err = cleanName(name, 80); err != nil {
		return nil, err
	}
	if err := checkPassword(password, email, name); err != nil {
		return nil, err
	}
	h, err := s.hasher.Hash(ctx, password)
	if err != nil {
		return nil, err
	}
	id := newID("acc_")
	err = s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO accounts (id, email, name, password_hash, email_verified, created_at) VALUES (?, ?, ?, ?, 1, ?)`,
			id, email, name, h, ms(s.o.Now()))
		if sqlitedb.IsUniqueViolation(err) {
			return Refuse(409, "taken", "Cette adresse a déjà un compte.")
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return accountByID(ctx, s.db.Reader(), id)
}

func itoa(n int) string { return strconv.Itoa(n) }
