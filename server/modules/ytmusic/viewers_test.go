package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"protoflix/server/internal/downloads/ytmusicwire"
)

// A test engine whose module account is signed in, sealed by fakeKeeper.
func signedEngine(t *testing.T, owner string) *engine {
	t.Helper()
	e := newEngine(t.TempDir())
	e.acc.useKeeper(fakeKeeper{})
	s := &signIn{Access: "main", Type: "Bearer", Refresh: "1//main", Expires: time.Now().Add(time.Hour), Owner: owner}
	if err := e.acc.save(s); err != nil {
		t.Fatal(err)
	}
	e.c.useAccount(e.acc.load())
	return e
}

// linkOwn saves a listener's own sign-in, as a typed code would.
func linkOwn(t *testing.T, e *engine, viewer string) {
	t.Helper()
	a := e.viewers.accounts(viewer)
	if err := a.save(&signIn{Access: "own-" + viewer, Type: "Bearer", Refresh: "1//" + viewer, Expires: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	e.viewers.drop(viewer)
}

const (
	alice = "aliceAAAAAAAAAAAAAAAAAAAAAAAAAAA" // the administrator who signed the module in
	bob   = "bobBBBBBBBBBBBBBBBBBBBBBBBBBBBBB" // another administrator
	carol = "carolCCCCCCCCCCCCCCCCCCCCCCCCCCC" // an account that may download
)

func TestWhoseAccount(t *testing.T) {
	e := signedEngine(t, alice)
	if e.whose(alice, false, true) != e.c.me {
		t.Error("the owner does not get the module's account")
	}
	if e.whose(bob, false, true) != nil {
		t.Error("another administrator got the owner's account")
	}
	if e.whose(carol, true, true) != nil {
		t.Error("a guest got an account")
	}
	linkOwn(t, e, carol)
	if w := e.whose(carol, true, false); w == nil || !w.listener || w.auth.Refresh != "1//"+carol {
		t.Fatalf("carol's own account: %+v", w)
	}
	linkOwn(t, e, alice) // the owner links theirs: theirs wins
	if w := e.whose(alice, false, true); w == e.c.me || w == nil {
		t.Error("the owner's own account does not come first")
	}
	if e.whose("../../etc", false, true) != nil || e.whose("x", false, true) != nil {
		t.Error("a malformed pseudonym was served")
	}
	// A server before 1.0.9 names nobody: every administrator, as before.
	if e.whose("", false, false) != e.c.me || e.whose("", true, false) != nil {
		t.Error("the old rule changed")
	}
}

func TestOwnerClaimed(t *testing.T) {
	e := signedEngine(t, "") // signed in before 1.0.9
	if e.whose(bob, false, false) != nil {
		t.Error("served without a claim")
	}
	if e.whose(carol, true, true) != nil {
		t.Error("a guest claimed the account")
	}
	if e.whose(bob, false, true) != e.c.me {
		t.Fatal("the first administrator did not claim it")
	}
	if e.whose(alice, false, true) != nil {
		t.Error("a second administrator claimed it too")
	}
	// Kept with the sign-in, sealed.
	if got := e.acc.load(); got == nil || got.Owner != bob {
		t.Errorf("owner saved = %+v", got)
	}
	// The owner's account gone: nobody has the suggestions until claimed again.
	if err := e.forgetSubject(bob); err != nil {
		t.Fatal(err)
	}
	if e.c.me.owner() != "" || !e.c.signedIn() {
		t.Error("forgetting the owner should keep the account, without owner")
	}
}

func TestLinkAndUnlink(t *testing.T) {
	e := signedEngine(t, alice)
	if _, err := e.link(ytmusicwire.LinkRequest{Viewer: "../x", Action: ytmusicwire.LinkStatus}); err == nil {
		t.Error("a malformed pseudonym was accepted")
	}
	if _, err := e.link(ytmusicwire.LinkRequest{Viewer: carol, Action: "drop-all"}); err == nil {
		t.Error("an unknown action was accepted")
	}
	st, err := e.link(ytmusicwire.LinkRequest{Viewer: carol, Action: ytmusicwire.LinkStatus})
	if err != nil || st.Linked {
		t.Fatalf("status before = %+v, %v", st, err)
	}
	linkOwn(t, e, carol)
	file := filepath.Join(e.dir, viewersFolder, carol+".sealed")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw[:7]) != "SEALED:" {
		t.Error("a listener's sign-in is not sealed")
	}
	if st, _ := e.link(ytmusicwire.LinkRequest{Viewer: carol, Action: ytmusicwire.LinkStatus}); !st.Linked {
		t.Error("not linked")
	}
	if n := e.viewers.linkedCount(); n != 1 {
		t.Errorf("linkedCount = %d", n)
	}
	e.home.mu.Lock()
	e.home.entries = map[string]*homeEntry{"own\x00" + carol: {at: time.Now()}, "guest\x00" + bob: {at: time.Now()}}
	e.home.mu.Unlock()
	st, err = e.link(ytmusicwire.LinkRequest{Viewer: carol, Action: ytmusicwire.LinkUnlink})
	if err != nil || st.Linked {
		t.Fatalf("unlink = %+v, %v", st, err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Error("the sign-in stayed on disk")
	}
	if e.whose(carol, true, false) != nil {
		t.Error("still served after unlinking")
	}
	if e.home.entries["own\x00"+carol] != nil || e.home.entries["guest\x00"+bob] == nil {
		t.Error("the homes forgotten are not carol's alone")
	}
}

func TestAccountGoneForgotten(t *testing.T) {
	e := signedEngine(t, alice)
	linkOwn(t, e, carol)
	if err := e.forgetSubject(carol); err != nil {
		t.Fatal(err)
	}
	if e.viewers.accounts(carol).saved() || e.whose(carol, true, false) != nil {
		t.Error("an account gone kept its YouTube sign-in")
	}
	if e.c.me.owner() != alice {
		t.Error("forgetting a listener changed the owner")
	}
}

// Two listeners downloading their own liked songs get two downloads.
func TestOwnPlaylistsApart(t *testing.T) {
	e := signedEngine(t, alice)
	linkOwn(t, e, carol)
	e.turn <- struct{}{} // nothing runs: only the refs are looked at
	defer func() { <-e.turn }()
	liked := "https://music.youtube.com/playlist?list=LM"
	a, err := e.add(ytmusicwire.AddRequest{Link: liked, Viewer: carol, Guest: true})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := e.add(ytmusicwire.AddRequest{Link: liked, Viewer: alice})
	c, _ := e.add(ytmusicwire.AddRequest{Link: liked, Viewer: bob, Guest: true})
	if a.Ref == b.Ref || a.Ref == c.Ref {
		t.Error("a listener's own list shares a download with another account's")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.jobs[a.Ref].who == nil || !e.jobs[a.Ref].who.listener || e.jobs[b.Ref].who != e.c.me || e.jobs[c.Ref].who != nil {
		t.Error("a download is made as the wrong account")
	}
	for _, j := range e.jobs {
		j.cancel()
	}
}

func TestAsCarriesAccount(t *testing.T) {
	e := signedEngine(t, alice)
	if whoOf(context.Background()) != nil {
		t.Error("an account without as")
	}
	if whoOf(as(context.Background(), e.c.me)) != e.c.me || whoOf(as(context.Background(), nil)) != nil {
		t.Error("as does not carry the account")
	}
}
