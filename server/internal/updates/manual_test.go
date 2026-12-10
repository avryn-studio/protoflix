package updates

import (
	"context"
	"crypto/ed25519"
	"errors"
	"testing"
)

// Installed by hand (PROTOFLIX_SELF_UPDATE=check): it looks and announces, and never installs.
func TestManualLooksAndNeverInstalls(t *testing.T) {
	src := newSource(t, "1.1.0", []byte("paquet"))
	src.tarArtifact = true
	svc := New(Options{Dir: t.TempDir(), Version: "1.0.0", Keys: []ed25519.PublicKey{src.pub}, Layout: LayoutManual, AllowLocal: true})
	svc.Configure(Settings{Enabled: true, URL: src.srv.URL + "/latest.json", Policy: PolicyAuto, WindowStart: 0, WindowEnd: 0})
	ctx := context.Background()
	svc.tick(ctx)
	st := svc.Status()
	if !st.Managed || !st.ManualInstall || st.State != StateAvailable || st.Latest == nil || st.Latest.Version != "1.1.0" {
		t.Fatalf("announced: %+v", st)
	}
	if _, err := svc.Apply(false); !errors.Is(err, ErrManual) {
		t.Fatalf("a click must say it is by hand: %v", err)
	}
	svc.tick(ctx)
	if n := src.files.Load(); n != 0 {
		t.Fatalf("%d downloads where nothing installs", n)
	}
}
