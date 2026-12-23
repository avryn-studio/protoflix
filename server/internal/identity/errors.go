package identity

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Error is a domain error with a stable code (the same codes as the API's
// ErrorCode). The transport maps codes to HTTP statuses.
type Error struct {
	Code    string
	Message string
	// Fields lists invalid input fields for validation errors.
	Fields map[string]string
	// FieldCodes gives a stable code to the field errors that have one.
	FieldCodes map[string]string
	// RetryAfter is set for rate limiting.
	RetryAfter time.Duration
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// Is lets errors.Is match on the code.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Code == e.Code
}

// Sentinel errors, comparable with errors.Is.
var (
	ErrUnauthenticated    = &Error{Code: "unauthenticated", Message: "authentication required"}
	ErrSessionExpired     = &Error{Code: "session_expired", Message: "the session has expired, sign in again"}
	ErrSessionLocked      = &Error{Code: "session_locked", Message: "this account is locked on this device, unlock it first"}
	ErrInvalidCredentials = &Error{Code: "invalid_credentials", Message: "wrong email or password"}
	ErrForbidden          = &Error{Code: "forbidden", Message: "not allowed"}
	// ErrSecondFactorUnreadable: the server's secrets key changed (a database restored without it), so
	// the account's second factor cannot be read; an administrator resets it (audit V1, 7.2).
	ErrSecondFactorUnreadable = &Error{Code: "second_factor_unreadable", Message: "this account's double authentication cannot be read on this server (its secrets key changed): an administrator can reset it with `protoflix account reset-password`"}
	ErrNotFound               = &Error{Code: "not_found", Message: "not found"}
	ErrSetupDone              = &Error{Code: "setup_done", Message: "the server is already set up"}
	ErrSetupToken             = &Error{Code: "setup_token_invalid", Message: "wrong or missing setup code: it is in the setup-code file of the server's data folder, and in its logs"}
	ErrEmailTaken             = &Error{Code: "email_taken", Message: "an account already uses this email"}
	ErrInvitationInvalid      = &Error{Code: "invitation_expired", Message: "this invitation is no longer valid"}
	ErrConfirmDelete          = &Error{Code: "confirmation_required", Message: "deleting an account needs X-Confirm-Delete with its id"}
	ErrDeleteSelf             = &Error{Code: "cannot_delete_self", Message: "an administrator cannot delete their own account"}
	// ErrOwnerOnly: another administrator's account is the owner's business (audit V1, 1.1).
	ErrOwnerOnly = &Error{Code: "forbidden", Message: "only the server's owner, who created it, may change another administrator's account"}
	// ErrOwnerResetOnly: a code for the owner's account comes from the owner or the machine (ADR 0056).
	ErrOwnerResetOnly      = &Error{Code: "forbidden", Message: "only the server's owner may get a password reset code for their own account; otherwise use the command on the server's machine"}
	ErrLastAdmin           = &Error{Code: "last_admin", Message: "the last active administrator cannot be demoted or disabled"}
	ErrRemoteAccessDenied  = &Error{Code: "remote_access_denied", Message: "this account may not be used outside the home network"}
	ErrQuickCodeNotAllowed = &Error{Code: "quick_code_not_allowed", Message: "quick code is not available here, use the password"}
	ErrQuickCodeLocked     = &Error{Code: "quick_code_locked", Message: "too many wrong quick codes, use the password"}
	// ErrQuickCodeExpired keeps the code clients already know: the password, then a new quick code.
	ErrQuickCodeExpired = &Error{Code: "quick_code_locked", Message: "the password was not entered on this device for 90 days: use it, then set a new quick code"}
	ErrPasswordFirst    = &Error{Code: "forbidden", Message: "enter your password first: a session opened by quick code cannot do this"}
	// ErrPasswordAgain: what lets somebody else administer the server, or the caller choose another
	// password, asks for the password: a session left open would do it otherwise (audit 2026-12).
	ErrPasswordAgain = &Error{Code: "password_required", Message: "enter your password to confirm; if this app does not ask for it, update it or use the web page"}
	ErrDeviceUnknown = &Error{Code: "device_unknown", Message: "unknown device"}
	ErrRateLimited   = &Error{Code: "rate_limited", Message: "too many attempts, try again later"}
)

func rateLimited(after time.Duration) error {
	return &Error{Code: ErrRateLimited.Code, Message: ErrRateLimited.Message, RetryAfter: after}
}

// validation collects field errors.
type validation map[string]string

func (v validation) add(field, msg string) { v[field] = msg }

// addCode adds a field error with its stable code, kept as "code\x00message"
// until err splits them.
func (v validation) addCode(field, code, msg string) { v[field] = code + "\x00" + msg }

func (v validation) err() error {
	if len(v) == 0 {
		return nil
	}
	fields, codes := map[string]string{}, map[string]string{}
	parts := make([]string, 0, len(v))
	for f, m := range v {
		if code, msg, ok := strings.Cut(m, "\x00"); ok {
			codes[f], m = code, msg
		}
		fields[f] = m
		parts = append(parts, fmt.Sprintf("%s: %s", f, m))
	}
	if len(codes) == 0 {
		codes = nil
	}
	return &Error{Code: "validation_failed", Message: strings.Join(parts, "; "), Fields: fields, FieldCodes: codes}
}

// IsValidation reports whether err is a validation error.
func IsValidation(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Code == "validation_failed"
}
