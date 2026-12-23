package identity

import (
	"context"
	"errors"
	"time"

	"protoflix/server/internal/platform/id"
)

func requireAdmin(p Principal) error {
	if !p.IsAdmin() {
		return ErrForbidden
	}
	return nil
}

// ownerOnlyForAdmins: an administrator changes their own account and those of the others, but another
// administrator's account (its role, state, rights, password, existence) is the owner's alone, the one
// who created the server. Otherwise any administrator could take another's account by resetting its
// password, or demote it first and then reset it (audit V1, 1.1; decided by the owner, 2026-11-29).
func ownerOnlyForAdmins(ctx context.Context, st Store, p Principal, target Account) error {
	if target.ID == p.AccountID || target.Role != RoleAdmin {
		return nil
	}
	owner, err := st.OwnerAccount(ctx)
	if err != nil {
		return err
	}
	if owner != p.AccountID {
		return ErrOwnerOnly
	}
	return nil
}

// SetAccountCleanup says what else must go with an account: its files, its
// playback, its downloads. It runs after the account is disabled and before it
// is removed, so a failure leaves a disabled account to delete again.
func (s *Service) SetAccountCleanup(f func(ctx context.Context, accountID id.ID) error) {
	s.cleanup = f
}

// SetServerRenamed is told of the server's new name, so that what announces it (discovery, the Freebox)
// says it without a restart.
func (s *Service) SetServerRenamed(f func(name string)) {
	s.serverRenamed = f
}

// SetPolicyChanged is told of an account whose rights an administrator changed.
func (s *Service) SetPolicyChanged(f func(ctx context.Context, accountID id.ID)) {
	s.policyChanged = f
}

// DeleteAccount removes an account for good, its private space included. This
// cannot be undone: confirm must repeat the account's id. To keep what an
// account holds, disable it instead. Nobody deletes themselves, and the last
// active administrator stays.
func (s *Service) DeleteAccount(ctx context.Context, p Principal, target id.ID, confirm string) error {
	if err := requireAdmin(p); err != nil {
		return err
	}
	if confirm != id.Encode(id.Account, target) {
		return ErrConfirmDelete
	}
	if target == p.AccountID {
		return ErrDeleteSelf
	}
	disabled := StateDisabled
	if _, err := s.UpdateAccount(ctx, p, target, AccountChange{State: &disabled}); err != nil {
		return err
	}
	if s.cleanup != nil {
		if err := s.cleanup(ctx, target); err != nil {
			return err
		}
	}
	now := s.clock()
	return s.store.Atomic(ctx, func(st Store) error {
		ok, err := st.DeleteAccount(ctx, target)
		if err != nil {
			return err
		}
		if !ok {
			return ErrNotFound
		}
		// Only its id stays: who it was goes with it.
		return st.Audit(ctx, AuditEvent{At: now, Actor: &p.AccountID, Action: "account.deleted", TargetType: "account",
			TargetID: &target})
	})
}

// RecordAdminAction adds an administrator's action on something outside this
// domain (a module) to the audit log.
func (s *Service) RecordAdminAction(ctx context.Context, p Principal, action, targetType string, details map[string]any) error {
	if err := requireAdmin(p); err != nil {
		return err
	}
	now := s.clock()
	return s.store.Atomic(ctx, func(st Store) error {
		return st.Audit(ctx, AuditEvent{At: now, Actor: &p.AccountID, Action: action, TargetType: targetType, Details: details})
	})
}

// RecordSystemAction audits what the server did on its own, or what was done
// with it stopped: nobody is signed in to name.
func (s *Service) RecordSystemAction(ctx context.Context, action, targetType string, details map[string]any) error {
	now := s.clock()
	return s.store.Atomic(ctx, func(st Store) error {
		return st.Audit(ctx, AuditEvent{At: now, Action: action, TargetType: targetType, Details: details})
	})
}

// ListAccounts returns every account with activity data, never private
// data (lists, history, files).
func (s *Service) ListAccounts(ctx context.Context, p Principal) ([]AccountSummary, error) {
	if err := requireAdmin(p); err != nil {
		return nil, err
	}
	accs, err := s.store.ListAccounts(ctx)
	if err != nil {
		return nil, err
	}
	owner, err := s.store.OwnerAccount(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]AccountSummary, 0, len(accs))
	for _, a := range accs {
		last, dev, n, err := s.store.AccountActivity(ctx, a.ID)
		if err != nil {
			return nil, err
		}
		pol, err := s.store.GetPolicy(ctx, a.ID)
		if err != nil {
			return nil, err
		}
		sf, err := s.HasSecondFactor(ctx, a.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, AccountSummary{Account: a, LastActiveAt: last, LastDeviceName: dev, DeviceCount: n,
			PrivateQuotaBytes: pol.PrivateQuotaBytes, Owner: a.ID == owner, SecondFactor: sf})
	}
	return out, nil
}

// AccountChange holds optional admin changes to an account.
type AccountChange struct {
	Role  *Role
	State *AccountState
	// Password is the caller's, asked to make somebody an administrator.
	Password string
}

// UpdateAccount changes an account's role or state. The last active
// administrator can be neither demoted nor disabled. Disabling an account
// signs it out everywhere.
func (s *Service) UpdateAccount(ctx context.Context, p Principal, target id.ID, ch AccountChange) (Account, error) {
	if err := requireAdmin(p); err != nil {
		return Account{}, err
	}
	v := validation{}
	if ch.Role != nil && !ch.Role.valid() {
		v.add("role", "expected admin, adult or child")
	}
	if ch.State != nil && *ch.State != StateActive && *ch.State != StateDisabled {
		v.add("state", "expected active or disabled")
	}
	if err := v.err(); err != nil {
		return Account{}, err
	}
	promotes := func(acc Account) bool { return ch.Role != nil && *ch.Role == RoleAdmin && acc.Role != RoleAdmin }
	before, err := s.store.GetAccount(ctx, target)
	if err != nil {
		return Account{}, err
	}
	confirmed := promotes(before)
	if confirmed {
		if err := s.confirmOwnPassword(ctx, p, ch.Password); err != nil {
			return Account{}, err
		}
	}
	var out Account
	err = s.store.Atomic(ctx, func(st Store) error {
		acc, err := st.GetAccount(ctx, target)
		if err != nil {
			return err
		}
		if promotes(acc) && !confirmed {
			return ErrPasswordAgain // demoted meanwhile
		}
		if err := ownerOnlyForAdmins(ctx, st, p, acc); err != nil {
			return err
		}
		role, state := acc.Role, acc.State
		if ch.Role != nil {
			role = *ch.Role
		}
		if ch.State != nil {
			state = *ch.State
		}
		wasActiveAdmin := acc.Role == RoleAdmin && acc.State == StateActive
		staysActiveAdmin := role == RoleAdmin && state == StateActive
		if wasActiveAdmin && !staysActiveAdmin {
			n, err := st.CountActiveAdmins(ctx)
			if err != nil {
				return err
			}
			if n <= 1 {
				return ErrLastAdmin
			}
		}
		now := s.clock()
		if err := st.UpdateRoleState(ctx, target, role, state, now); err != nil {
			return err
		}
		if role == RoleChild && acc.Role != RoleChild {
			// A child always has an age limit: keep a stricter one, else the default.
			// Live TV has no ratings.
			pol, err := st.GetPolicy(ctx, target)
			if err != nil {
				return err
			}
			if pol.AgeLimit == AgeNone {
				pol.AgeLimit = DefaultPolicy(RoleChild).AgeLimit
			}
			pol.LiveTVAllowed = false // the admin may open it again, knowingly
			if err := st.PutPolicy(ctx, target, pol, now); err != nil {
				return err
			}
		}
		if wasActiveAdmin && !staysActiveAdmin {
			// No way back left behind: neither an invitation nor a code for somebody else's account.
			if err := st.RevokeInvitationsBy(ctx, target, now); err != nil {
				return err
			}
			if err := st.DeletePasswordResetsBy(ctx, target); err != nil {
				return err
			}
		}
		if state == StateDisabled && acc.State != StateDisabled {
			if err := st.RevokeAccountSessions(ctx, target, nil); err != nil {
				return err
			}
		}
		acc.Role, acc.State = role, state
		out = acc
		return st.Audit(ctx, AuditEvent{At: now, Actor: &p.AccountID, Action: "account.updated", TargetType: "account",
			TargetID: &target, Details: map[string]any{"role": string(role), "state": string(state)}})
	})
	// A child's limits come with the role: what plays now is cut as for a new policy.
	if err == nil && ch.Role != nil && s.policyChanged != nil {
		s.policyChanged(ctx, target)
	}
	return out, err
}

// AccountPolicy returns the rights of an account (admin).
func (s *Service) AccountPolicy(ctx context.Context, p Principal, target id.ID) (Policy, error) {
	if err := requireAdmin(p); err != nil {
		return Policy{}, err
	}
	if _, err := s.store.GetAccount(ctx, target); err != nil {
		return Policy{}, err
	}
	return s.store.GetPolicy(ctx, target)
}

// PutAccountPolicy replaces the rights of an account (admin).
func (s *Service) PutAccountPolicy(ctx context.Context, p Principal, target id.ID, pol Policy) (Policy, error) {
	if err := requireAdmin(p); err != nil {
		return Policy{}, err
	}
	if err := s.validatePolicy(ctx, pol); err != nil {
		return Policy{}, err
	}
	err := s.store.Atomic(ctx, func(st Store) error {
		acc, err := st.GetAccount(ctx, target)
		if err != nil {
			return err
		}
		if err := ownerOnlyForAdmins(ctx, st, p, acc); err != nil {
			return err
		}
		if err := childHasAgeLimit(acc.Role, pol); err != nil {
			return err
		}
		now := s.clock()
		if err := st.PutPolicy(ctx, target, pol, now); err != nil {
			return err
		}
		return st.Audit(ctx, AuditEvent{At: now, Actor: &p.AccountID, Action: "account.policy_updated", TargetType: "account", TargetID: &target})
	})
	if err == nil && s.policyChanged != nil {
		s.policyChanged(ctx, target)
	}
	return pol, err
}

// childHasAgeLimit keeps "child" meaningful: an account without any limit is
// not a child account.
func childHasAgeLimit(r Role, p Policy) error {
	if r == RoleChild && p.AgeLimit == AgeNone {
		return validation{"age_limit": "a child account needs an age limit"}.err()
	}
	return nil
}

func (s *Service) validatePolicy(ctx context.Context, p Policy) error {
	v := validation{}
	switch p.AgeLimit {
	case AgeAll, Age10, Age12, Age16, AgeNone:
	default:
		v.add("age_limit", "expected all, 10, 12, 16 or none")
	}
	switch p.RemoteMaxQuality {
	case QualityOriginal, Quality2160p, Quality1080p, Quality720p, Quality480p:
	default:
		v.add("remote_max_quality", "expected original, 2160p, 1080p, 720p or 480p")
	}
	if p.PrivateQuotaBytes < 0 {
		v.add("private_quota_bytes", "must be ≥ 0")
	}
	if !p.AllLibraries && len(p.LibraryIDs) > 0 {
		ok := false
		if s.libsOK != nil {
			var err error
			if ok, err = s.libsOK(ctx, dedupIDs(p.LibraryIDs)); err != nil {
				return err
			}
		}
		if !ok {
			v.add("library_ids", "unknown library")
		}
	}
	return v.err()
}

func dedupIDs(ids []id.ID) []id.ID {
	seen := map[id.ID]bool{}
	out := make([]id.ID, 0, len(ids))
	for _, x := range ids {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

// ---------- invitations ----------

// InvitationRequest is what an admin fills in.
type InvitationRequest struct {
	Role   Role
	Policy *Policy // nil: DefaultPolicy(Role)
	Note   string
	// Password is the caller's, asked to invite an administrator.
	Password string
}

// CreateInvitation issues a single-use invitation. The returned Code is
// shown once; only its hash is stored.
func (s *Service) CreateInvitation(ctx context.Context, p Principal, req InvitationRequest) (Invitation, error) {
	if err := requireAdmin(p); err != nil {
		return Invitation{}, err
	}
	v := validation{}
	if !req.Role.valid() {
		v.add("role", "expected admin, adult or child")
	}
	if len([]rune(req.Note)) > 120 {
		v.add("note", "120 characters at most")
	}
	if err := v.err(); err != nil {
		return Invitation{}, err
	}
	pol := DefaultPolicy(req.Role)
	if req.Policy != nil {
		pol = *req.Policy
		if err := s.validatePolicy(ctx, pol); err != nil {
			return Invitation{}, err
		}
		if err := childHasAgeLimit(req.Role, pol); err != nil {
			return Invitation{}, err
		}
	}
	if req.Role == RoleAdmin {
		if err := s.confirmOwnPassword(ctx, p, req.Password); err != nil {
			return Invitation{}, err
		}
	}
	code, codeHash := newSecret(18)
	now := s.clock()
	inv := Invitation{ID: id.New(), Code: code, Role: req.Role, Policy: pol, Note: req.Note,
		CreatedAt: now, ExpiresAt: now.Add(s.cfg.InvitationTTL)}
	err := s.store.Atomic(ctx, func(st Store) error {
		if err := st.CreateInvitation(ctx, inv, codeHash, p.AccountID); err != nil {
			return err
		}
		return st.Audit(ctx, AuditEvent{At: now, Actor: &p.AccountID, Action: "invitation.created", TargetType: "invitation",
			TargetID: &inv.ID, Details: map[string]any{"role": string(req.Role)}})
	})
	return inv, err
}

// ListInvitations returns the open invitations (codes are not returned).
func (s *Service) ListInvitations(ctx context.Context, p Principal) ([]Invitation, error) {
	if err := requireAdmin(p); err != nil {
		return nil, err
	}
	return s.store.ListOpenInvitations(ctx, s.clock())
}

// RevokeInvitation cancels an open invitation.
func (s *Service) RevokeInvitation(ctx context.Context, p Principal, invitationID id.ID) error {
	if err := requireAdmin(p); err != nil {
		return err
	}
	return s.store.Atomic(ctx, func(st Store) error {
		now := s.clock()
		ok, err := st.RevokeInvitation(ctx, invitationID, now)
		if err != nil {
			return err
		}
		if !ok {
			return ErrNotFound
		}
		return st.Audit(ctx, AuditEvent{At: now, Actor: &p.AccountID, Action: "invitation.revoked", TargetType: "invitation", TargetID: &invitationID})
	})
}

// InvitationInfo is the public view of an invitation.
type InvitationInfo struct {
	ExpiresAt time.Time
	Role      Role
}

// LookupInvitation checks a code without consuming it. Wrong codes count
// against the caller's IP, so codes cannot be enumerated.
func (s *Service) LookupInvitation(ctx context.Context, code string, meta RequestMeta) (InvitationInfo, error) {
	inv, err := s.openInvitation(ctx, s.store, code, meta)
	if err != nil {
		return InvitationInfo{}, err
	}
	return InvitationInfo{ExpiresAt: inv.ExpiresAt, Role: inv.Role}, nil
}

func (s *Service) openInvitation(ctx context.Context, st Store, code string, meta RequestMeta) (Invitation, error) {
	keys := []string{ipKey(meta)}
	if wait := s.throttle.Allow(keys...); wait > 0 {
		return Invitation{}, rateLimited(wait)
	}
	if code == "" || len(code) > 64 {
		s.fail(ctx, "invitation", keys...)
		return Invitation{}, ErrInvitationInvalid
	}
	inv, revoked, err := st.GetInvitationByCodeHash(ctx, hashSecret(code))
	if errors.Is(err, ErrNotFound) {
		s.fail(ctx, "invitation", keys...)
		return Invitation{}, ErrInvitationInvalid
	}
	if err != nil {
		return Invitation{}, err
	}
	if revoked || inv.AcceptedAt != nil || !s.clock().Before(inv.ExpiresAt) {
		return Invitation{}, ErrInvitationInvalid
	}
	return inv, nil
}

// AcceptInvitation creates the invitee's account and opens a session.
func (s *Service) AcceptInvitation(ctx context.Context, code string, in NewAccount, dev DeviceInfo, deviceSecret string, meta RequestMeta) (SessionGrant, error) {
	if _, err := s.openInvitation(ctx, s.store, code, meta); err != nil {
		return SessionGrant{}, err
	}
	in, err := s.withDefaultLocale(ctx, in)
	if err != nil {
		return SessionGrant{}, err
	}
	acc, err := s.validateNewAccount(in, &dev)
	if err != nil {
		return SessionGrant{}, err
	}
	hash, err := s.hasher.Hash(ctx, in.Password)
	if err != nil {
		return SessionGrant{}, err
	}
	var grant SessionGrant
	err = s.store.Atomic(ctx, func(st Store) error {
		inv, err := s.openInvitation(ctx, st, code, meta) // re-check inside the transaction
		if err != nil {
			return err
		}
		if _, _, err := st.GetAccountByEmail(ctx, normalizeEmailMust(acc.Email)); err == nil {
			return ErrEmailTaken
		} else if !errors.Is(err, ErrNotFound) {
			return err
		}
		now := s.clock()
		acc.Role = inv.Role
		if err := st.CreateAccount(ctx, acc, hash, now); err != nil {
			return err
		}
		if err := st.PutPolicy(ctx, acc.ID, inv.Policy, now); err != nil {
			return err
		}
		ok, err := st.AcceptInvitation(ctx, inv.ID, acc.ID, now)
		if err != nil {
			return err
		}
		if !ok {
			return ErrInvitationInvalid
		}
		if err := st.Audit(ctx, AuditEvent{At: now, Actor: &acc.ID, Action: "invitation.accepted", TargetType: "invitation", TargetID: &inv.ID}); err != nil {
			return err
		}
		acc.CreatedAt, acc.PasswordChangedAt, acc.State = now, now, StateActive
		grant, err = s.openSession(ctx, st, acc, inv.Policy, dev, deviceSecret, meta, now, true)
		return err
	})
	return grant, err
}
