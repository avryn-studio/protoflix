package main

// Each listener's own YouTube account (ADR 0059). The module's own account
// (often Premium) fetches the sound for everyone; a listener who links theirs
// gets their own suggestions, history, liked songs and playlists from it, and
// nothing else: it never fetches a sound, and nobody else's call is made as it.
//
// The server names the listener by a pseudonym of this module's (the subject
// of ADR 0030), never the account itself. Each sign-in is sealed by the
// server, as the module's own is, in viewers/<pseudonym>.sealed, and erased
// when the listener unlinks it or their account goes (subject.forget).

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"protoflix/server/internal/downloads/ytmusicwire"
)

const viewersFolder = "viewers"

// reViewer: a pseudonym is base64url (subject.Of): safe as a file name.
var reViewer = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)

// tvAccount is one signed-in YouTube account: the module's own, or a listener's.
type tvAccount struct {
	key      string // what caches are kept under: "main", or "v:" and the pseudonym
	listener bool
	acc      *accounts // where a renewed sign-in is kept

	mu   sync.Mutex
	auth *signIn // nil: not signed in
}

func (t *tvAccount) signedIn() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.auth != nil
}

func (t *tvAccount) set(s *signIn) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.auth = s
}

// owner is the server's account whose suggestions the module's own account
// draws: "" when none claimed it yet.
func (t *tvAccount) owner() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.auth == nil {
		return ""
	}
	return t.auth.Owner
}

// setOwner gives the account's suggestions to viewer ("" to nobody); with
// onlyIfNone, only when nobody has them yet. Kept with the sign-in.
func (t *tvAccount) setOwner(viewer string, onlyIfNone bool) bool {
	t.mu.Lock()
	if t.auth == nil || (onlyIfNone && t.auth.Owner != "") || t.auth.Owner == viewer {
		ok := t.auth != nil && t.auth.Owner == viewer
		t.mu.Unlock()
		return ok
	}
	t.auth.Owner = viewer
	s := *t.auth
	t.mu.Unlock()
	if t.acc != nil {
		_ = t.acc.save(&s)
	}
	return true
}

/* ---------- Whose account a call is made as ---------- */

type whoKey struct{}

type who struct{ t *tvAccount }

// as makes the YouTube calls of ctx as t: its history, its lists (nil: no
// account at all). The sound never follows it (Client.api).
func as(ctx context.Context, t *tvAccount) context.Context {
	return context.WithValue(ctx, whoKey{}, who{t})
}

// whoOf is the account ctx's calls are made as; nil without one.
func whoOf(ctx context.Context) *tvAccount {
	w, _ := ctx.Value(whoKey{}).(who)
	return w.t
}

// whose is the account a call of the server's for viewer is made as: the
// listener's own, else the module's own for the administrator it belongs to,
// else none. claim: an administrator takes the module's own account's
// suggestions when nobody has them yet (an account signed in before 1.0.9,
// or whose owner went). A server before 1.0.9 names nobody: the account then
// goes to every administrator, as it did.
func (e *engine) whose(viewer string, guest, claim bool) *tvAccount {
	if !reViewer.MatchString(viewer) {
		if viewer == "" && !guest && e.c.signedIn() {
			return e.c.me
		}
		return nil
	}
	if t := e.viewers.get(viewer); t != nil {
		return t
	}
	if guest || !e.c.signedIn() {
		return nil
	}
	if e.c.me.owner() == viewer || (claim && e.c.me.setOwner(viewer, true)) {
		return e.c.me
	}
	return nil
}

/* ---------- The listeners' sign-ins ---------- */

type viewers struct {
	dir  string
	main *accounts // the keeper
	http *http.Client

	mu   sync.Mutex
	accs map[string]*accounts  // a listener's sign-in, and the one under way
	open map[string]*tvAccount // loaded, by pseudonym
}

// accounts is where viewer's sign-in is kept, and asked.
func (v *viewers) accounts(viewer string) *accounts {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.accs == nil {
		v.accs = map[string]*accounts{}
	}
	a := v.accs[viewer]
	if a == nil {
		a = &accounts{dir: v.dir, http: v.http, file: viewer + ".sealed", parent: v.main}
		v.accs[viewer] = a
	}
	return a
}

// get is viewer's own account, nil when they linked none. Read from the
// disk once, then kept.
func (v *viewers) get(viewer string) *tvAccount {
	v.mu.Lock()
	t := v.open[viewer]
	v.mu.Unlock()
	if t != nil {
		return t
	}
	a := v.accounts(viewer)
	if !a.saved() {
		return nil
	}
	s := a.load()
	if s == nil {
		return nil
	}
	t = &tvAccount{key: "v:" + viewer, listener: true, acc: a, auth: s}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.open == nil {
		v.open = map[string]*tvAccount{}
	}
	if o := v.open[viewer]; o != nil {
		return o
	}
	v.open[viewer] = t
	return t
}

// drop forgets the loaded account: the next call reads it again.
func (v *viewers) drop(viewer string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	delete(v.open, viewer)
}

// forget erases viewer's sign-in, and any under way.
func (v *viewers) forget(viewer string) error {
	err := v.accounts(viewer).forget()
	v.drop(viewer)
	v.mu.Lock()
	delete(v.accs, viewer)
	v.mu.Unlock()
	return err
}

// link answers ytmusic.link: a listener's own account, linked, asked or unlinked.
func (e *engine) link(in ytmusicwire.LinkRequest) (ytmusicwire.LinkState, error) {
	if !reViewer.MatchString(in.Viewer) {
		return ytmusicwire.LinkState{}, errBadLink
	}
	switch in.Action {
	case ytmusicwire.LinkStatus:
	case ytmusicwire.LinkStart:
		a := e.viewers.accounts(in.Viewer)
		a.ask(func() {
			e.viewers.drop(in.Viewer)
			e.home.forget(in.Viewer) // drawn from their own account from now on
		})
	case ytmusicwire.LinkCancel, ytmusicwire.LinkUnlink:
		if err := e.viewers.forget(in.Viewer); err != nil {
			return ytmusicwire.LinkState{}, err
		}
		e.home.forget(in.Viewer)
	default:
		return ytmusicwire.LinkState{}, errBadLink
	}
	return e.linkState(in.Viewer), nil
}

func (e *engine) linkState(viewer string) ytmusicwire.LinkState {
	p, asking, saved := e.viewers.accounts(viewer).current()
	st := ytmusicwire.LinkState{Linked: saved, Asking: asking}
	if p != nil {
		if p.Err != "" {
			st.Error = p.Err
		} else {
			st.Code, st.URL = p.Code, p.URL
			until := p.Until
			st.Until = &until
		}
	}
	return st
}

// forgetSubject drops what is kept for an account gone from the server.
func (e *engine) forgetSubject(viewer string) error {
	if !reViewer.MatchString(viewer) {
		return nil
	}
	if err := e.viewers.forget(viewer); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	e.home.forget(viewer)
	if e.c.me.owner() == viewer {
		e.c.me.setOwner("", false)
	}
	return nil
}

// forget drops the homes drawn for viewer.
func (cache *homeCache) forget(viewer string) {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	for k := range cache.entries {
		if strings.HasSuffix(k, "\x00"+viewer) {
			delete(cache.entries, k)
		}
	}
}

// linkedCount: how many listeners linked their account, for the module's page.
func (v *viewers) linkedCount() int {
	n, _ := filepath.Glob(filepath.Join(v.dir, "*.sealed"))
	return len(n)
}
