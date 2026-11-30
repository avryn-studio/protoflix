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
	return name, err
}

// cleanServerName trims the spaces around the name and checks it: not empty,
// MaxServerNameRunes at most, no control characters, which would break a line.
func cleanServerName(name string) (string, error) {
	name = strings.TrimSpace(name)
	v := validation{}
	switch {
	case name == "":
		v.add("server_name", "must not be empty")
	case !utf8.ValidString(name):
		v.add("server_name", "must be valid UTF-8")
	case utf8.RuneCountInString(name) > MaxServerNameRunes:
		v.add("server_name", "at most 60 characters")
	case strings.IndexFunc(name, unicode.IsControl) >= 0:
		v.add("server_name", "must not contain control characters")
	}
	return name, v.err()
}
