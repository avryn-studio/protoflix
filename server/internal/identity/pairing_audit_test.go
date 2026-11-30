package identity

import (
	"context"
	"fmt"
	"net/netip"
	"testing"
	"time"
)

// Audit V1, 1.6: strangers asking for codes from many addresses cannot take all the room; a
// device at home still gets one.
func TestStrangersCannotTakeEveryPairing(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s, err := NewService(nil, Options{Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	dev := DeviceInfo{Name: "tv", Client: "protoflix-androidtv"}
	refused := 0
	for i := range maxPairings {
		ip := netip.MustParseAddr(fmt.Sprintf("2001:db8:%x:%x::1", i>>8, i&255))
		if _, err := s.StartPairing(ctx, dev, RequestMeta{ClientIP: ip, Network: NetworkRemote}); err != nil {
			refused++
		}
	}
	if refused == 0 {
		t.Fatal("strangers took every place")
	}
	home := RequestMeta{ClientIP: netip.MustParseAddr("192.168.1.20"), Network: NetworkLocal}
	if _, err := s.StartPairing(ctx, dev, home); err != nil {
		t.Fatalf("the television at home gets no code: %v", err)
	}
}
