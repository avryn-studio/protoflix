package identity

import (
	"context"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxServerNameRunes bounds the server's name: what a screen of server
// choices, an invitation or a linked server shows on one line.
const MaxServerNameRunes = 60

// DefaultServerName is the name of a server nobody named.
const DefaultServerName = "ProtoFlix"

// ServerName is the name the administrator gave the server, at install or in
// its settings (V1 review, 1.11 and 5.8); "" when none was given. Public, like
// the language: the login screen and invitations show it.
func (s *Service) ServerName(ctx context.Context) (string, error) {
	n, err := s.store.GetServerName(ctx)
	if errors.Is(err, ErrNotFound) {
		return "", nil
	}
	return n, err
}

// SetDefaultServerName gives the name of a server nobody named: "ProtoFlix (machine)", the one discovery,
// linked servers and the Freebox say too, so that every app shows the same (decided by the owner,
// 2026-12-10). The administrator's name replaces it whole. Nil: DefaultServerName.
func (s *Service) SetDefaultServerName(f func() string) {
	s.defaultName = f
}

// ShownServerName is the server's name as people see it: the one given, else the default.
func (s *Service) ShownServerName(ctx context.Context) string {
	if n, err := s.ServerName(ctx); err == nil && n != "" {
		return n
	}
	if s.defaultName != nil {
		if n := s.defaultName(); n != "" {
			return n
		}
	}
	return DefaultServerName
}

// SetServerName renames the server (admin).
func (s *Service) SetServerName(ctx context.Context, p Principal, name string) (string, error) {
	if !p.IsAdmin() {
		return "", ErrForbidden
	}
	name, err := cleanServerName(name)
	if err != nil {
		return "", err
	}
	now := s.clock()
	err = s.store.Atomic(ctx, func(st Store) error {
		if err := st.PutServerName(ctx, name, p.AccountID, now); err != nil {
			return err
		}
		return st.Audit(ctx, AuditEvent{At: now, Actor: &p.AccountID, Action: "server.name_updated", TargetType: "server",
			Details: map[string]any{"name": name}})
	})
	if err == nil && s.serverRenamed != nil {
		s.serverRenamed(name)
	}
	return name, err
}

// cleanServerName trims the spaces around the name and checks it: not empty,
// MaxServerNameRunes at most, no control characters, which would break a line.
func cleanServerName(name string) (string, error) {
	name = strings.TrimSpace(name)
	v := validation{}
	switch {
	case name == "":
		v.addCode("server_name", "server_name_empty", "must not be empty")
	case !utf8.ValidString(name):
		v.addCode("server_name", "server_name_invalid_utf8", "must be valid UTF-8")
	case utf8.RuneCountInString(name) > MaxServerNameRunes:
		v.addCode("server_name", "server_name_too_long", "at most 60 characters")
	case strings.IndexFunc(name, unicode.IsControl) >= 0:
		v.addCode("server_name", "server_name_control_characters", "must not contain control characters")
	}
	return name, v.err()
}
