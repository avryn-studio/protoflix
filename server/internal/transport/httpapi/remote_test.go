package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"protoflix/server/internal/events"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/identity/sqlstore"
	"protoflix/server/internal/platform/buildinfo"
	"protoflix/server/internal/remote"
	remotestore "protoflix/server/internal/remote/sqlstore"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

func TestRemoteRelay(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "r.db")
	mg, err := sqlitedb.NewMigrator(path, migrations.FS, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mg.Up(ctx); err != nil {
		t.Fatal(err)
	}
	mg.Close()
	db, err := sqlitedb.Open(ctx, path, sqlitedb.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ident, err := identity.NewService(sqlstore.New(db), identity.Options{
		Hasher: identity.NewHasher(identity.Argon2Params{MemoryKiB: 64, Iterations: 1, Parallelism: 1}, 2),
	})
	if err != nil {
		t.Fatal(err)
	}
	bus := events.NewBus(64)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	e := &idEnv{t: t, h: NewHandler(Options{
		Logger:        log,
		Build:         buildinfo.Info{Version: "test"},
		Identity:      ident,
		Events:        bus,
		Remote:        remote.New(remotestore.New(db), bus, log),
		LocalNetworks: []netip.Prefix{netip.MustParsePrefix("192.168.0.0/16")},
	})}

	token := func(w *httptest.ResponseRecorder) map[string]string {
		t.Helper()
		var g struct {
			Token string `json:"token"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &g)
		if g.Token == "" {
			t.Fatalf("no token: %s", w.Body)
		}
		return map[string]string{"Authorization": "Bearer " + g.Token}
	}
	w := e.do(req{method: "POST", path: "/api/v1/setup", origin: self, body: `{"email":"admin@example.test","password":"correct horse battery",` +
		`"display_name":"Admin","session_mode":"token","device":{"name":"Salon","client":"android-tv"}}`})
	expect(t, w, http.StatusCreated, "")
	tv := token(w)
	w = e.do(req{method: "POST", path: "/api/v1/auth/login", origin: self, body: `{"email":"admin@example.test","password":"correct horse battery",` +
		`"session_mode":"token","device":{"name":"Pixel 9 Pro","client":"android-mobile"}}`})
	expect(t, w, http.StatusCreated, "")
	phone := token(w)

	// The TV listens to its stream while the phone drives it.
	stream := func(auth map[string]string, out *string, wg *sync.WaitGroup) {
		defer wg.Done()
		c, cancel := context.WithTimeout(ctx, 600*time.Millisecond)
		defer cancel()
		r := httptest.NewRequest("GET", "http://"+serverHost+"/api/v1/events?topics=remote", nil).WithContext(c)
		r.RemoteAddr = homeAddr
		for k, v := range auth {
			r.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, r)
		*out = rec.Body.String()
	}
	var tvStream, phoneStream string
	var wg sync.WaitGroup
	wg.Add(2)
	go stream(tv, &tvStream, &wg)
	go stream(phone, &phoneStream, &wg)
	time.Sleep(150 * time.Millisecond)

	expect(t, e.do(req{method: "PUT", path: "/api/v1/remote/devices/current", header: tv,
		body: `{"can_launch":true,"state":{"screen":"home"}}`}), http.StatusNoContent, "")
	w = e.do(req{method: "GET", path: "/api/v1/remote/devices", header: phone})
	expect(t, w, http.StatusOK, "")
	var targets []remote.Target
	_ = json.Unmarshal(w.Body.Bytes(), &targets)
	if len(targets) != 1 || targets[0].Name != "Salon" || !targets[0].Allowed || !targets[0].CanLaunch {
		t.Fatalf("targets: %s", w.Body)
	}
	dev := targets[0].DeviceID
	expect(t, e.do(req{method: "POST", path: "/api/v1/remote/devices/" + dev + "/commands", header: phone,
		body: `{"type":"key","key":"power"}`}), http.StatusUnprocessableEntity, "validation_failed")
	w = e.do(req{method: "POST", path: "/api/v1/remote/devices/" + dev + "/commands", header: phone, body: `{"type":"seek","delta_ms":10000}`})
	expect(t, w, http.StatusAccepted, "")
	if !strings.Contains(w.Body.String(), `"status":"sent"`) {
		t.Fatalf("send: %s", w.Body)
	}
	wg.Wait()

	if !strings.Contains(tvStream, "event: remote.command") || !strings.Contains(tvStream, `"delta_ms":10000`) ||
		!strings.Contains(tvStream, `"device_name":"Pixel 9 Pro"`) {
		t.Fatalf("TV stream: %s", tvStream)
	}
	if strings.Contains(phoneStream, "remote.command") || !strings.Contains(phoneStream, "event: remote.state") {
		t.Fatalf("phone stream: %s", phoneStream)
	}

	// A stream cut before its first event says where it stood: the command sent
	// while it was down is in the next one.
	var cut, again string
	wg.Add(1)
	go stream(tv, &cut, &wg)
	wg.Wait()
	at := regexp.MustCompile(`(?m)^id: (\d+)$`).FindStringSubmatch(cut)
	if at == nil || strings.Contains(cut, "event: remote.command") {
		t.Fatalf("no place in the stream: %s", cut)
	}
	expect(t, e.do(req{method: "POST", path: "/api/v1/remote/devices/" + dev + "/commands", header: phone, body: `{"type":"pause"}`}),
		http.StatusAccepted, "")
	wg.Add(1)
	go stream(map[string]string{"Authorization": tv["Authorization"], "Last-Event-ID": at[1]}, &again, &wg)
	wg.Wait()
	if strings.Count(again, "event: remote.command") != 1 || !strings.Contains(again, `"type":"pause"`) {
		t.Fatalf("missed command not replayed: %s", again)
	}

	expect(t, e.do(req{method: "DELETE", path: "/api/v1/remote/devices/current", header: tv}), http.StatusNoContent, "")
	expect(t, e.do(req{method: "POST", path: "/api/v1/remote/devices/" + dev + "/commands", header: phone, body: `{"type":"pause"}`}),
		http.StatusNotFound, "device_unreachable")
	w = e.do(req{method: "GET", path: "/api/v1/remote/devices/current/grants", header: tv})
	expect(t, w, http.StatusOK, "")
	if strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatalf("grants: %s", w.Body)
	}
}
