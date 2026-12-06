package updates

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// testExpiry: the manifests of the tests are fresh.
var testExpiry = time.Now().Add(ManifestLife)

// A newer version is believed only from a manifest still within its signed date: an old one,
// replayed by whoever holds the update site, is refused (audit V1, 8.1).
func TestManifestExpiry(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		exp time.Time
		ok  bool
	}{
		"fresh":   {now.Add(time.Hour), true},
		"expired": {now.Add(-time.Second), false},
		"no date": {time.Time{}, false},
	} {
		err := Manifest{Version: "1.0.1", Expires: c.exp}.Fresh(now)
		if (err == nil) != c.ok || (err != nil && !errors.Is(err, ErrStale)) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestStaleManifestOffersNothing(t *testing.T) {
	old := testExpiry
	testExpiry = time.Now().Add(-time.Hour)
	defer func() { testExpiry = old }()
	src := newSource(t, "1.1.0", []byte("paquet"))
	svc := src.service(t)
	if _, err := svc.Check(t.Context()); err == nil {
		t.Fatal("a newer version was offered by an expired manifest")
	}
	if st := svc.Status(); st.Latest != nil || !strings.Contains(st.LastError, "out of date") {
		t.Fatalf("status: %+v", st)
	}
}
