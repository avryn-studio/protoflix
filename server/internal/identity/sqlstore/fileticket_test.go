package sqlstore_test

import (
	"testing"
	"time"
)

// A file ticket opens what it was given for, and ends with its time and with its session.
func TestAFileTicketOpensOneFileOnly(t *testing.T) {
	const target = "offline:off_1"
	e := newEnv(t)
	grant := e.setupAdmin(t)
	me, token := e.principal(t, grant), grant.Token
	give := func() string {
		t.Helper()
		ticket, _, err := e.svc.FileTicket(token, target, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		return ticket
	}
	opens := func(ticket, target string) bool {
		p, err := e.svc.AuthenticateTicket(e.ctx, ticket, target, local)
		return err == nil && p.AccountID == me.AccountID
	}

	ticket := give()
	if !opens(ticket, target) {
		t.Fatal("the ticket does not open its file")
	}
	if opens(ticket, "offline:off_2") || opens(ticket, "app:android-tv") {
		t.Error("the ticket opens another file")
	}
	if opens(ticket[:len(ticket)-4]+"AAAA", target) || opens("", target) {
		t.Error("an altered ticket opens the file")
	}
	if _, err := e.svc.Authenticate(e.ctx, ticket, local); err == nil {
		t.Error("the ticket works as a session")
	}
	e.clock.t = e.clock.t.Add(61 * time.Minute)
	if opens(ticket, target) {
		t.Error("the ticket outlives its hour")
	}
	ticket = give()
	if err := e.svc.Logout(e.ctx, me, false); err != nil {
		t.Fatal(err)
	}
	if opens(ticket, target) {
		t.Error("the ticket outlives its session")
	}
}
