package discovery

import (
	"net"
	"testing"

	"golang.org/x/net/dns/dnsmessage"
)

// A server renamed while it runs answers under its new name at once, and says goodbye to the old one
// (V2, administration).
func TestRenamedServerAnswersUnderItsNewName(t *testing.T) {
	live := NewName("ProtoFlix (salon)")
	r := Records{Live: live, Host: "protoflix-salon", Port: 8097}
	ip := net.IPv4(192, 168, 1, 134)
	changed := live.Changed()
	live.Set("Maison")
	select {
	case <-changed:
	default:
		t.Fatal("no change heard")
	}
	again := live.Changed()
	live.Set("Maison") // the same name: nothing to say
	select {
	case <-again:
		t.Fatal("same name heard as a change")
	default:
	}
	if r.answer(query(t, "Maison."+ServiceType, dnsmessage.TypeSRV), ip) == nil {
		t.Fatal("new name not answered")
	}
	if r.answer(query(t, "ProtoFlix (salon)."+ServiceType, dnsmessage.TypeSRV), ip) != nil {
		t.Fatal("old name still answered")
	}
	b, err := goodbye("ProtoFlix (salon)")
	if err != nil {
		t.Fatal(err)
	}
	var m dnsmessage.Message
	if err := m.Unpack(b); err != nil {
		t.Fatal(err)
	}
	if len(m.Answers) != 1 || m.Answers[0].Header.TTL != 0 {
		t.Fatalf("goodbye: %+v", m.Answers)
	}
	if ptr := m.Answers[0].Body.(*dnsmessage.PTRResource).PTR.String(); ptr != "ProtoFlix (salon)."+ServiceType {
		t.Fatalf("goodbye names %q", ptr)
	}
}
