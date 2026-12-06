package club

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	"protoflix/server/internal/sqlitedb"
)

// The team's permissions, fixed in the code (ADR 0045): the service knows no other.
const (
	PermReview        = "submissions.review"
	PermPublish       = "submissions.publish"
	PermReports       = "reports.handle"
	PermRatings       = "ratings.moderate"
	PermAccountsRead  = "accounts.read"
	PermAccountsAdmin = "accounts.manage"
	PermRolesAssign   = "roles.assign"
	PermRolesManage   = "roles.manage"
	PermAudit         = "audit.read"
)

// OwnerRole is the role nobody changes, and that always has a holder.
const OwnerRole = "owner"

// Permission is shown in the management pages.
type Permission struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

// Permissions lists every permission, in the order of the pages.
var Permissions = []Permission{
	{PermReview, "Relire les soumissions", "La file de relecture : fiche, fichier, décisions, échanges avec l'auteur."},
	{PermPublish, "Publier les soumissions", "Marquer une soumission publiée (pfrepo community published)."},
	{PermReports, "Traiter les signalements", "Les signalements : leur état et les réponses à ceux qui signalent."},
	{PermRatings, "Modérer les avis", "Masquer un avis, avec un motif que voit son auteur, et le rétablir."},
	{PermAccountsRead, "Voir les comptes", "Les comptes, leur état et leurs rôles."},
	{PermAccountsAdmin, "Gérer les comptes", "Suspendre, rétablir et supprimer un compte, retirer sa double authentification."},
	{PermRolesAssign, "Attribuer les rôles", "Donner ou retirer un rôle, parmi ceux dont on tient toutes les permissions."},
	{PermRolesManage, "Gérer les rôles", "Créer, modifier et supprimer les rôles."},
	{PermAudit, "Lire le journal", "Le journal des actions de l'équipe."},
	{PermErrorReports, "Lire les rapports d'erreur", "Les rapports d'erreur envoyés par les serveurs ProtoFlix, et leur état (ADR 0053)."},
	{PermStats, "Voir les téléchargements", "Les compteurs anonymes : téléchargements par jour, et serveurs qui cherchent une mise à jour, par version."},
}

func knownPermission(p string) bool {
	return slices.ContainsFunc(Permissions, func(x Permission) bool { return x.ID == p })
}

func permissionLabel(p string) string {
	for _, x := range Permissions {
		if x.ID == p {
			return x.Label
		}
	}
	return p
}

// cleanPerms keeps the known permissions, sorted, once each.
func cleanPerms(in []string) []string {
	out := []string{}
	for _, p := range in {
		if knownPermission(p) && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out
}

func parsePerms(s string) []string {
	var p []string
	_ = json.Unmarshal([]byte(s), &p)
	return cleanPerms(p)
}

func encodePerms(p []string) string {
	b, _ := json.Marshal(cleanPerms(p))
	return string(b)
}

// subset says whether every permission of a is in b.
func subset(a, b []string) bool {
	for _, p := range a {
		if !slices.Contains(b, p) {
			return false
		}
	}
	return true
}

// Role is a name, a description and a set of permissions.
type Role struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Permissions []string `json:"permissions"`
	Builtin     bool     `json:"builtin"`
	Locked      bool     `json:"locked"`
	Members     int      `json:"members"`
}

// RoleRef names a role on an account.
type RoleRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type querier interface {
	QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row
}

func rolesOf(ctx context.Context, q querier, accountID string) ([]RoleRef, []string, error) {
	rows, err := q.QueryContext(ctx, `SELECT r.id, r.name, r.permissions FROM roles r JOIN account_roles a ON a.role_id = r.id
		WHERE a.account_id = ? ORDER BY r.name`, accountID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	refs, perms := []RoleRef{}, []string{}
	for rows.Next() {
		var r RoleRef
		var p string
		if err := rows.Scan(&r.ID, &r.Name, &p); err != nil {
			return nil, nil, err
		}
		refs = append(refs, r)
		perms = append(perms, parsePerms(p)...)
	}
	return refs, cleanPerms(perms), rows.Err()
}

func getRole(ctx context.Context, q querier, id string) (*Role, error) {
	var r Role
	var p string
	err := q.QueryRowContext(ctx, `SELECT id, name, description, permissions, builtin, locked,
		(SELECT count(*) FROM account_roles WHERE role_id = roles.id) FROM roles WHERE id = ?`, id).
		Scan(&r.ID, &r.Name, &r.Description, &p, &r.Builtin, &r.Locked, &r.Members)
	if err == sql.ErrNoRows {
		return nil, Refuse(404, "not_found", "Aucun rôle de ce nom.")
	}
	if err != nil {
		return nil, err
	}
	r.Permissions = parsePerms(p)
	return &r, nil
}

// Roles lists the roles.
func (s *Service) Roles(ctx context.Context) ([]Role, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT id, name, description, permissions, builtin, locked,
		(SELECT count(*) FROM account_roles WHERE role_id = roles.id) FROM roles ORDER BY locked DESC, builtin DESC, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Role{}
	for rows.Next() {
		var r Role
		var p string
		if err := rows.Scan(&r.ID, &r.Name, &r.Description, &p, &r.Builtin, &r.Locked, &r.Members); err != nil {
			return nil, err
		}
		r.Permissions = parsePerms(p)
		out = append(out, r)
	}
	return out, rows.Err()
}

func checkRoleFields(name, description string, perms []string) (string, string, []string, error) {
	name, description = strings.TrimSpace(name), strings.TrimSpace(description)
	if name == "" || utf8.RuneCountInString(name) > 60 {
		return "", "", nil, Refuse(400, "invalid", "Un nom de rôle de 60 caractères au plus.")
	}
	if utf8.RuneCountInString(description) > 300 {
		return "", "", nil, Refuse(400, "invalid", "Une description de 300 caractères au plus.")
	}
	for _, p := range perms {
		if !knownPermission(p) {
			return "", "", nil, Refuse(400, "invalid", "La permission %q n'existe pas.", p)
		}
	}
	return name, description, cleanPerms(perms), nil
}

// beyond refuses a set of permissions that the actor does not hold whole.
func beyond(who *Who, perms []string) error {
	for _, p := range perms {
		if !slices.Contains(who.Perms, p) {
			return Refuse(403, "escalation", "Vous ne tenez pas la permission « %s » : ce rôle vous dépasse.", permissionLabel(p))
		}
	}
	return nil
}

// CreateRole makes a role whose permissions are all the actor's.
func (s *Service) CreateRole(ctx context.Context, who *Who, name, description string, perms []string) (*Role, error) {
	name, description, perms, err := checkRoleFields(name, description, perms)
	if err != nil {
		return nil, err
	}
	if err := beyond(who, perms); err != nil {
		return nil, err
	}
	r := &Role{ID: newID("rol_"), Name: name, Description: description, Permissions: perms}
	err = s.db.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO roles (id, name, description, permissions, created_at) VALUES (?, ?, ?, ?, ?)`,
			r.ID, r.Name, r.Description, encodePerms(perms), ms(s.o.Now())); err != nil {
			if sqlitedb.IsUniqueViolation(err) {
				return Refuse(409, "taken", "Un rôle porte déjà ce nom.")
			}
			return err
		}
		return s.audit(ctx, tx, who, "role.create", r.ID, r.Name+" : "+strings.Join(perms, ", "))
	})
	if err != nil {
		return nil, err
	}
	return r, nil
}

// UpdateRole changes a role. The actor holds all its permissions, before and after.
func (s *Service) UpdateRole(ctx context.Context, who *Who, id, name, description string, perms []string) (*Role, error) {
	name, description, perms, err := checkRoleFields(name, description, perms)
	if err != nil {
		return nil, err
	}
	var out *Role
	err = s.db.WithTx(ctx, func(tx *sql.Tx) error {
		r, err := getRole(ctx, tx, id)
		if err != nil {
			return err
		}
		if r.Locked {
			return Refuse(403, "locked", "Le rôle %s ne se modifie pas.", r.Name)
		}
		if err := beyond(who, r.Permissions); err != nil {
			return err
		}
		if err := beyond(who, perms); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE roles SET name = ?, description = ?, permissions = ? WHERE id = ?`,
			name, description, encodePerms(perms), id); err != nil {
			if sqlitedb.IsUniqueViolation(err) {
				return Refuse(409, "taken", "Un rôle porte déjà ce nom.")
			}
			return err
		}
		if err := s.audit(ctx, tx, who, "role.update", id, name+" : "+strings.Join(r.Permissions, ", ")+" → "+strings.Join(perms, ", ")); err != nil {
			return err
		}
		out, err = getRole(ctx, tx, id)
		return err
	})
	return out, err
}

// DeleteRole removes a role from the roles and from its holders.
func (s *Service) DeleteRole(ctx context.Context, who *Who, id string) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		r, err := getRole(ctx, tx, id)
		if err != nil {
			return err
		}
		if r.Locked {
			return Refuse(403, "locked", "Le rôle %s ne se supprime pas.", r.Name)
		}
		if err := beyond(who, r.Permissions); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM roles WHERE id = ?`, id); err != nil {
			return err
		}
		return s.audit(ctx, tx, who, "role.delete", id, r.Name+fmtMembers(r.Members))
	})
}

func fmtMembers(n int) string {
	if n == 0 {
		return ""
	}
	return " (" + itoa(n) + " titulaire(s))"
}

// SetAccountRoles gives an account exactly these roles. Each role given or taken
// is one whose permissions are all the actor's; nobody changes their own roles;
// only an owner gives or takes the owner's role, and one owner always remains.
func (s *Service) SetAccountRoles(ctx context.Context, who *Who, accountID string, roleIDs []string) ([]RoleRef, error) {
	if accountID == who.Account.ID {
		return nil, Refuse(403, "self", "Vous ne changez pas vos propres rôles.")
	}
	var out []RoleRef
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		target, err := accountByID(ctx, tx, accountID)
		if err != nil {
			return err
		}
		if !target.EmailVerified {
			return Refuse(409, "unverified", "Ce compte n'a pas vérifié son adresse.")
		}
		before, _, err := rolesOf(ctx, tx, accountID)
		if err != nil {
			return err
		}
		want := map[string]bool{}
		for _, id := range roleIDs {
			want[id] = true
		}
		had := map[string]bool{}
		for _, r := range before {
			had[r.ID] = true
		}
		var changes []string
		check := func(id string) (*Role, error) {
			r, err := getRole(ctx, tx, id)
			if err != nil {
				return nil, err
			}
			if err := beyond(who, r.Permissions); err != nil {
				return nil, err
			}
			if id == OwnerRole && !slices.ContainsFunc(who.Roles, func(x RoleRef) bool { return x.ID == OwnerRole }) {
				return nil, Refuse(403, "owner", "Seul un propriétaire donne ou retire le rôle Propriétaire.")
			}
			return r, nil
		}
		for id := range want {
			if had[id] {
				continue
			}
			r, err := check(id)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO account_roles (account_id, role_id) VALUES (?, ?)`, accountID, id); err != nil {
				return err
			}
			changes = append(changes, "+"+r.Name)
		}
		for id := range had {
			if want[id] {
				continue
			}
			r, err := check(id)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM account_roles WHERE account_id = ? AND role_id = ?`, accountID, id); err != nil {
				return err
			}
			changes = append(changes, "-"+r.Name)
		}
		if had[OwnerRole] && !want[OwnerRole] {
			if err := ownerRemains(ctx, tx); err != nil {
				return err
			}
		}
		slices.Sort(changes)
		if len(changes) > 0 {
			if err := s.audit(ctx, tx, who, "account.roles", accountID, target.Email+" : "+strings.Join(changes, " ")); err != nil {
				return err
			}
		}
		// A new member of the team without TOTP keeps the session it has; the
		// management will ask for TOTP. Its tokens lose what its roles lose.
		out, _, err = rolesOf(ctx, tx, accountID)
		return err
	})
	return out, err
}

func ownerRemains(ctx context.Context, q querier) error {
	var n int
	if err := q.QueryRowContext(ctx, `SELECT count(*) FROM account_roles a JOIN accounts c ON c.id = a.account_id
		WHERE a.role_id = ? AND c.suspended = 0`, OwnerRole).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return Refuse(409, "last_owner", "Il doit toujours rester un propriétaire.")
	}
	return nil
}

// SignupClosed says whether the sign-up is shut (GET /api/status).
func (s *Service) SignupClosed() bool { return s.o.SignupClosed }

// MakeAccount makes an account whose address the server's operator vouches
// for, with no usable password: its holder sets one with « Mot de passe oublié »
// or signs in by a link. Only the command line calls it, never the web. An
// account that exists already is left as it is.
func (s *Service) MakeAccount(ctx context.Context, email, name string) (created bool, err error) {
	if email, err = cleanEmail(email); err != nil {
		return false, err
	}
	if name, err = cleanName(name, 80); err != nil {
		return false, err
	}
	// an Argon2 hash of a secret nobody keeps: no password matches it
	h, err := s.hasher.Hash(ctx, randomToken())
	if err != nil {
		return false, err
	}
	now := s.o.Now()
	err = s.db.WithTx(ctx, func(tx *sql.Tx) error {
		a, err := accountByEmail(ctx, tx, email)
		if err != nil || a != nil {
			return err
		}
		id := newID("acc_")
		if _, err := tx.ExecContext(ctx, `INSERT INTO accounts (id, email, name, password_hash, email_verified, created_at) VALUES (?, ?, ?, ?, 1, ?)`,
			id, email, name, h, ms(now)); err != nil {
			return err
		}
		created = true
		return s.audit(ctx, tx, &Who{Account: &Account{Name: "pfclub account"}}, "account.create", id, email)
	})
	return created, err
}

// GrantOwner gives the owner's role to a verified account. Only the command line
// calls it, on the server: never the web.
func (s *Service) GrantOwner(ctx context.Context, email string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		a, err := accountByEmail(ctx, tx, email)
		if err != nil {
			return err
		}
		if a == nil || !a.EmailVerified {
			return Refuse(404, "not_found", "Aucun compte vérifié à l'adresse %s.", email)
		}
		if a.Suspended {
			return Refuse(409, "suspended", "Ce compte est suspendu.")
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO account_roles (account_id, role_id) VALUES (?, ?)`, a.ID, OwnerRole); err != nil {
			return err
		}
		return s.audit(ctx, tx, &Who{Account: &Account{Name: "pfclub owner"}}, "owner.grant", a.ID, email)
	})
}
