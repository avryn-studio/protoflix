package store

import (
	"slices"
	"testing"

	"protoflix/server/internal/modules"
	"protoflix/server/internal/modules/external"
)

// An update that sends more somewhere, keeps data or runs more often asks again.
func TestUpdatesThatAskAgain(t *testing.T) {
	cur := external.Definition{Capabilities: external.Capabilities{
		NetworkHosts:      []modules.Use{{Host: "api.example"}},
		NetworkConfigured: &external.ConfiguredUse{Setting: "url"},
		TimerMin:          3600,
	}}
	next := cur
	next.Capabilities = external.Capabilities{
		NetworkHosts:      []modules.Use{{Host: "api.example", Receives: []string{"viewing"}}},
		NetworkConfigured: &external.ConfiguredUse{Setting: "url", Receives: []string{"secret:key"}},
		Storage:           true,
		TimerMin:          60,
	}
	next.Roles = []string{"search"}
	got := addedCapabilities(cur, next)
	for _, want := range []string{"api.example ← viewing", "network.configured ← secret:key", "storage", "timer", "role:search"} {
		if !slices.Contains(got, want) {
			t.Errorf("%q not asked again: %v", want, got)
		}
	}
	if got := addedCapabilities(next, cur); len(got) != 0 {
		t.Errorf("less asks again: %v", got)
	}
	if capabilityDigest(cur) == capabilityDigest(next) {
		t.Error("the digest does not cover what hosts receive")
	}
}

// A suffix is asked for like a host; what it already covers, or direct
// sockets before it, is not asked again.
func TestSuffixesInUpdates(t *testing.T) {
	hosts := func(hs ...string) external.Definition {
		var d external.Definition
		for _, h := range hs {
			d.Capabilities.NetworkHosts = append(d.Capabilities.NetworkHosts, modules.Use{Host: h})
		}
		return d
	}
	raw := hosts()
	raw.Capabilities.NetworkRaw = &external.RawUse{Why: "x"}
	for _, c := range []struct {
		cur, next external.Definition
		want      []string
	}{
		{hosts("a.example.com"), hosts("*.example.com"), []string{"*.example.com"}},
		{hosts("*.example.com"), hosts("a.example.com", "*.b.example.com"), nil},
		{hosts("*.example.com"), hosts("example.com"), []string{"example.com"}},
		{hosts("*.b.example.com"), hosts("*.example.com"), []string{"*.example.com"}},
		{hosts("*.example.com"), hosts("a.example.com.evil.org"), []string{"a.example.com.evil.org"}},
		{raw, hosts("www.youtube.com", "*.googlevideo.com"), nil},
	} {
		got := addedCapabilities(c.cur, c.next)
		if !slices.Equal(got, c.want) && !(len(got) == 0 && len(c.want) == 0) {
			t.Errorf("%v then %v: asked %v, want %v", c.cur.Capabilities.NetworkHosts, c.next.Capabilities.NetworkHosts, got, c.want)
		}
	}
}
