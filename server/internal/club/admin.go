package club

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// AdminAccount is an account as the team sees it.
type AdminAccount struct {
	ID            string     `json:"id"`
	Email         string     `json:"email"`
	Name          string     `json:"name"`
	EmailVerified bool       `json:"email_verified"`
	Suspended     bool       `json:"suspended"`
	TOTP          bool       `json:"totp"`
	Author        bool       `json:"author"`
	Roles         []RoleRef  `json:"roles"`
	CreatedAt     time.Time  `json:"created_at"`
	LastSeen      *time.Time `json:"last_seen"`
	// The detail of one account adds these.
	SuspendedReason *string `json:"suspended_reason,omitempty"`
	AuthorName      *string `json:"author_name,omitempty"`
	Sessions        *int    `json:"sessions,omitempty"`
	Reports         *int    `json:"reports,omitempty"`
	Submissions     *int    `json:"submissions,omitempty"`
}

func (s *Service) adminAccount(ctx context.Context, a *Account) (AdminAccount, error) {
	roles, _, err := rolesOf(ctx, s.db.Reader(), a.ID)
	if err != nil {
		return AdminAccount{}, err
	}
	var seen *time.Time
	if !a.LastSeen.IsZero() {
		t := a.LastSeen
		seen = &t
	}
	return AdminAccount{ID: a.ID, Email: a.Email, Name: a.Name, EmailVerified: a.EmailVerified, Suspended: a.Suspended, TOTP: a.TOTP,
		Author: a.Author(), Roles: roles, CreatedAt: a.CreatedAt, LastSeen: seen}, nil
}

// Accounts lists the accounts matching q (address or name), 50 a page from 1.
func (s *Service) Accounts(ctx context.Context, q string, page int) ([]AdminAccount, int, error) {
	if page < 1 {
		page = 1
	}
	like := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(strings.ToLower(strings.TrimSpace(q))) + "%"
	where := `WHERE lower(email) LIKE ? ESCAPE '\' OR lower(name) LIKE ? ESCAPE '\' OR lower(coalesce(author_name, '')) LIKE ? ESCAPE '\'`
	total, err := s.count(ctx, `SELECT count(*) FROM accounts `+where, like, like, like)
	if err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT `+accountCols+` FROM accounts `+where+` ORDER BY created_at DESC LIMIT ? OFFSET ?`,
		like, like, like, accountsPerPage, (page-1)*accountsPerPage)
	if err != nil {
		return nil, 0, err
	}
	var list []*Account
	for rows.Next() {
		a, err := scanAccount(rows)
		if err != nil {
			rows.Close()
			return nil, 0, err
		}
		list = append(list, a)
	}
	rows.Close()
	out := []AdminAccount{}
	for _, a := range list {
		v, err := s.adminAccount(ctx, a)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, v)
	}
	return out, total, nil
}

// AdminAccountDetail gives one account, with its counts.
func (s *Service) AdminAccountDetail(ctx context.Context, id string) (*AdminAccount, error) {
	a, err := accountByID(ctx, s.db.Reader(), id)
	if err != nil {
		return nil, err
	}
	v, err := s.adminAccount(ctx, a)
	if err != nil {
		return nil, err
	}
	counts := make([]int, 3)
	for i, q := range []string{`SELECT count(*) FROM sessions WHERE account_id = ?`, `SELECT count(*) FROM reports WHERE reporter_id = ?`,
		`SELECT count(*) FROM submissions WHERE account_id = ?`} {
		if counts[i], err = s.count(ctx, q, id); err != nil {
			return nil, err
		}
	}
	v.Sessions, v.Reports, v.Submissions = &counts[0], &counts[1], &counts[2]
	v.SuspendedReason, v.AuthorName = &a.SuspendedReason, &a.AuthorName
	return &v, nil
}

// target loads an account the actor may act on: not itself, and holding no
// permission the actor lacks.
func (s *Service) target(ctx context.Context, q querier, who *Who, id string) (*Account, error) {
	if id == who.Account.ID {
		return nil, Refuse(403, "self", "Pas sur votre propre compte : passez par « Mon compte ».")
	}
	a, err := accountByID(ctx, q, id)
	if err != nil {
		return nil, err
	}
	roles, perms, err := rolesOf(ctx, q, id)
	if err != nil {
		return nil, err
	}
	if err := beyond(who, perms); err != nil {
		return nil, Refuse(403, "escalation", "Ce compte tient des permissions que vous n'avez pas.")
	}
	// A role made with every permission is not the owner's: only an owner acts on an owner
	// (audit V1, 9.1).
	isOwner := func(rs []RoleRef) bool {
		return slices.ContainsFunc(rs, func(x RoleRef) bool { return x.ID == OwnerRole })
	}
	if isOwner(roles) && !isOwner(who.Roles) {
		return nil, Refuse(403, "owner", "Seul un propriétaire agit sur le compte d'un propriétaire.")
	}
	return a, nil
}

// Suspend suspends an account: its sessions and tokens end at once.
func (s *Service) Suspend(ctx context.Context, who *Who, id, reason string) error {
	reason = strings.TrimSpace(reason)
	if reason == "" || utf8.RuneCountInString(reason) > 500 {
		return Refuse(400, "reason", "Un motif de 500 caractères au plus.")
	}
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		a, err := s.target(ctx, tx, who, id)
		if err != nil {
			return err
		}
		for _, q := range []string{`DELETE FROM sessions WHERE account_id = ?`, `DELETE FROM api_tokens WHERE account_id = ?`, `DELETE FROM challenges WHERE account_id = ?`} {
			if _, err := tx.ExecContext(ctx, q, id); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE accounts SET suspended = 1, suspended_reason = ? WHERE id = ?`, reason, id); err != nil {
			return err
		}
		if refs, _, err := rolesOf(ctx, tx, id); err != nil {
			return err
		} else if slices.ContainsFunc(refs, func(r RoleRef) bool { return r.ID == OwnerRole }) {
			if err := ownerRemains(ctx, tx); err != nil {
				return err
			}
		}
		return s.audit(ctx, tx, who, "account.suspend", id, a.Email+" : "+reason)
	})
}

// Restore lifts a suspension.
func (s *Service) Restore(ctx context.Context, who *Who, id string) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		a, err := s.target(ctx, tx, who, id)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE accounts SET suspended = 0, suspended_reason = '' WHERE id = ?`, id); err != nil {
			return err
		}
		return s.audit(ctx, tx, who, "account.restore", id, a.Email)
	})
}

// ResetTOTP takes an account's TOTP off, for one that lost its phone and its
// codes. Its sessions end.
func (s *Service) ResetTOTP(ctx context.Context, who *Who, id string) error {
	var a *Account
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		var err error
		if a, err = s.target(ctx, tx, who, id); err != nil {
			return err
		}
		if err := s.clearTOTP(ctx, tx, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE account_id = ?`, id); err != nil {
			return err
		}
		// Its personal tokens too: an account taken back keeps nothing of whoever held it (audit V1, 9.1).
		if _, err := tx.ExecContext(ctx, `DELETE FROM api_tokens WHERE account_id = ?`, id); err != nil {
			return err
		}
		return s.audit(ctx, tx, who, "account.reset_totp", id, a.Email)
	})
	if err == nil {
		s.Mail(a.Email, "Double authentification retirée", "Bonjour "+a.Name+",\n\nL'équipe de ProtoFlix a retiré la double authentification de votre compte protoflix.club, et fermé vos sessions. Reconnectez-vous, puis activez-la de nouveau.\n"+signature)
	}
	return err
}

// AdminDelete erases an account, as DeleteSelf does.
func (s *Service) AdminDelete(ctx context.Context, who *Who, id string) error {
	var a *Account
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		var err error
		if a, err = s.target(ctx, tx, who, id); err != nil {
			return err
		}
		// An owner must remain once this one is gone (audit V1, 9.1).
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM account_roles r JOIN accounts c ON c.id = r.account_id
			WHERE r.role_id = ? AND c.suspended = 0 AND c.id <> ?`, OwnerRole, id).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return Refuse(409, "last_owner", "Il doit toujours rester un propriétaire.")
		}
		// The journal says it before the account goes; the deletion follows.
		return s.audit(ctx, tx, who, "account.delete", id, a.Email)
	})
	if err != nil {
		return err
	}
	// The actor holds every permission of the account, so an owner is only
	// deleted by another owner, who remains.
	return s.deleteAccount(ctx, id)
}

// AuditEntry is a line of the team's journal.
type AuditEntry struct {
	ID     int64     `json:"id"`
	At     time.Time `json:"at"`
	Actor  RoleRef   `json:"actor"` // id and name
	Action string    `json:"action"`
	Target string    `json:"target"`
	Detail string    `json:"detail"`
}

// AuditLog gives the journal, the latest first, 100 a page from 1.
func (s *Service) AuditLog(ctx context.Context, page int) ([]AuditEntry, int, error) {
	if page < 1 {
		page = 1
	}
	total, err := s.count(ctx, `SELECT count(*) FROM audit`)
	if err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT id, at, actor_id, actor_name, action, target, detail FROM audit ORDER BY id DESC LIMIT ? OFFSET ?`,
		auditPerPage, (page-1)*auditPerPage)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []AuditEntry{}
	for rows.Next() {
		var e AuditEntry
		var at int64
		if err := rows.Scan(&e.ID, &at, &e.Actor.ID, &e.Actor.Name, &e.Action, &e.Target, &e.Detail); err != nil {
			return nil, 0, err
		}
		e.At = fromMS(at)
		out = append(out, e)
	}
	return out, total, rows.Err()
}
