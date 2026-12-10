package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"protoflix/server/internal/federation"
	"protoflix/server/internal/platform/secretbox"
	"testing"
	"time"

	"protoflix/server/internal/sqlitedb"
)

// A link made before links v2 has no seed: its meeting tokens come from what
// its requests carry in clear (review of links v2, B3). The next sync agrees
// one, the same on both sides, over the link's signed requests.
func TestOldLinkAgreesASeed(t *testing.T) {
	if testing.Short() {
		t.Skip("two whole servers")
	}
	a, b := startLinkedServer(t, "alice"), startLinkedServer(t, "bruno")
	var inv struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(a.do("POST", "/api/v1/federation/invites", map[string]any{"label": "Bruno"}, 201), &inv)
	open := func(s *e2eServer) *sql.DB {
		db, err := sql.Open(sqlitedb.DriverName, sqlitedb.DSN(filepath.Join(s.dir, "protoflix.db"), false, 5*time.Second))
		if err != nil {
			t.Fatal(err)
		}
		return db
	}
	// B4: the invitation's secret is sealed, nothing of it clear; accepted all the same.
	adb := open(a)
	var sealedSecret []byte
	var clearHash []byte
	if err := adb.QueryRow(`SELECT secret_sealed, secret_sha256 FROM federation_invites`).Scan(&sealedSecret, &clearHash); err != nil || len(sealedSecret) == 0 {
		t.Fatalf("the invitation's secret is not sealed: %v", err)
	}
	if c, _ := federation.ParseCode(inv.Code); bytes.Equal(clearHash, sha256Of(c.Secret)) {
		t.Fatal("the hash of the secret is still clear")
	}
	adb.Close()
	b.do("POST", "/api/v1/federation/links", map[string]any{"code": inv.Code}, 201)

	// The seed is sealed with each server's own key: opened here to compare.
	seed := func(s *e2eServer, set bool) []byte {
		db := open(s)
		defer db.Close()
		if set {
			if _, err := db.ExecContext(context.Background(), `UPDATE federation_links SET meet_seed = NULL, meet_seed_sealed = NULL`); err != nil {
				t.Fatal(err)
			}
			return nil
		}
		var lid, clearSeed, sealed []byte
		if err := db.QueryRowContext(context.Background(), `SELECT id, meet_seed, meet_seed_sealed FROM federation_links`).Scan(&lid, &clearSeed, &sealed); err != nil {
			t.Fatal(err)
		}
		if clearSeed != nil {
			t.Fatal("a seed kept clear")
		}
		if sealed == nil {
			return nil
		}
		key, err := secretbox.LoadOrCreateKey(s.dir)
		if err != nil {
			t.Fatal(err)
		}
		box, _ := secretbox.New(key)
		v, err := box.Open(sealed, secretbox.AD("federation_links", "meet_seed_sealed", lid))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	first := seed(a, false)
	if len(first) != 32 || !bytes.Equal(first, seed(b, false)) {
		t.Fatal("a link v2 is made with the same seed on both sides")
	}
	seed(a, true)
	seed(b, true)

	for _, s := range []*e2eServer{a, b} {
		var links []struct {
			ID string `json:"id"`
		}
		s.get("/api/v1/federation/links", &links)
		s.do("POST", "/api/v1/federation/links/"+links[0].ID+"/sync", nil, 200)
	}
	waitFor(t, "a seed agreed", 20*time.Second, func() bool {
		x, y := seed(a, false), seed(b, false)
		return len(x) == 32 && bytes.Equal(x, y)
	})
	if bytes.Equal(seed(a, false), first) {
		t.Fatal("the seed agreed later is a new one")
	}
}

func sha256Of(b []byte) []byte { h := sha256.Sum256(b); return h[:] }
