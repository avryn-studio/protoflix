package discovery

import (
	"net"
	"testing"

	"golang.org/x/net/dns/dnsmessage"
)

var records = Records{Instance: "ProtoFlix (salon)", Host: "protoflix-salon", Port: 8097}

func query(t *testing.T, name string, kind dnsmessage.Type) []byte {
	t.Helper()
	n, err := dnsmessage.NewName(name)
	if err != nil {
		t.Fatal(err)
	}
	m := dnsmessage.Message{Questions: []dnsmessage.Question{{Name: n, Type: kind, Class: dnsmessage.ClassINET}}}
	b, err := m.Pack()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestAQueryForTheServiceGetsWhereToConnect(t *testing.T) {
	reply := records.answer(query(t, ServiceType, dnsmessage.TypePTR), net.IPv4(192, 168, 1, 134))
	if reply == nil {
		t.Fatal("no reply")
	}
	var m dnsmessage.Message
	if err := m.Unpack(reply); err != nil {
		t.Fatal(err)
	}
	if !m.Response || !m.Authoritative {
		t.Fatalf("header: %+v", m.Header)
	}
	var port uint16
	var addr [4]byte
	var target string
	for _, a := range m.Answers {
		switch b := a.Body.(type) {
		case *dnsmessage.SRVResource:
			port, target = b.Port, b.Target.String()
		case *dnsmessage.AResource:
			addr = b.A
		}
	}
	if port != 8097 || target != "protoflix-salon.local." || addr != [4]byte{192, 168, 1, 134} {
		t.Fatalf("records: %v %s %v", port, target, addr)
	}
}

func TestOtherTrafficGetsNoReply(t *testing.T) {
	ip := net.IPv4(192, 168, 1, 134)
	if records.answer(query(t, "_googlecast._tcp.local.", dnsmessage.TypePTR), ip) != nil {
		t.Error("answered another service")
	}
	if records.answer([]byte{1, 2, 3}, ip) != nil {
		t.Error("answered garbage")
	}
	own, err := records.announcement(ip)
	if err != nil {
		t.Fatal(err)
	}
	if records.answer(own, ip) != nil {
		t.Error("answered a response, which would loop")
	}
	if _, err := records.announcement(net.ParseIP("fe80::1")); err == nil {
		t.Error("announced a non-IPv4 address")
	}
}
