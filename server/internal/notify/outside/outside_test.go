package outside_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/notify/outside"
	"protoflix/server/internal/notify/sqlstore"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/outbound"
	"protoflix/server/internal/platform/secretbox"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

var (
	admin = identity.Principal{Role: identity.RoleAdmin}
	kinds = []string{"download.done", "guardian.alert", "job.failed"}
)

const (
	discordURL = "https://discord.com/api/webhooks/123456/abcDEF-secret_token"
	tgToken    = "123456:AAabcdefghijklmnopqrstuvwxyz012345"
)

func ptr[T any](v T) *T { return &v }

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

type bench struct {
	*outside.Service
	store *sqlstore.Destinations
	db    *sqlitedb.DB
	log   *syncBuffer
	aside chan outside.Destination
}

func newBench(t *testing.T, tune func(*outside.Options)) *bench {
	t.Helper()
	ctx, stop := context.WithCancel(context.Background())
	path := filepath.Join(t.TempDir(), "n.db")
	m, err := sqlitedb.NewMigrator(path, migrations.FS, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatal(err)
	}
	m.Close()
	db, err := sqlitedb.Open(ctx, path, sqlitedb.Options{})
	if err != nil {
		t.Fatal(err)
	}
	box, _ := secretbox.New(bytes.Repeat([]byte{5}, 32))
	b := &bench{store: sqlstore.NewDestinations(db, box), db: db, log: &syncBuffer{}, aside: make(chan outside.Destination, 8)}
	o := outside.Options{Store: b.store, Events: kinds, Locale: func(context.Context) string { return "fr" },
		Retries: []time.Duration{5 * time.Millisecond, 5 * time.Millisecond}, Pause: time.Millisecond, Timeout: 2 * time.Second,
		Logger:     slog.New(slog.NewTextHandler(b.log, nil)),
		OnSetAside: func(_ context.Context, d outside.Destination) { b.aside <- d }}
	if tune != nil {
		tune(&o)
	}
	b.Service = outside.New(o)
	done := make(chan struct{})
	go func() { b.Run(ctx); close(done) }()
	t.Cleanup(func() { stop(); <-done; db.Close() })
	return b
}

func (b *bench) add(t *testing.T, in outside.Input) (outside.View, string) {
	t.Helper()
	if in.Name == nil {
		in.Name = ptr("Salon")
	}
	if in.Events == nil {
		in.Events = &kinds
	}
	v, secret, err := b.Create(context.Background(), admin, in)
	if err != nil {
		t.Fatal(err)
	}
	return v, secret
}

func (b *bench) state(t *testing.T, dest string) outside.View {
	t.Helper()
	all, err := b.List(context.Background(), admin)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range all {
		if v.ID == dest {
			return v
		}
	}
	t.Fatalf("%s is gone", dest)
	return outside.View{}
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("%s: never", what)
}

type received struct {
	Path   string
	Header http.Header
	Body   []byte
	JSON   map[string]any
}

// fake is a service on this machine; answer may be nil (204).
func fake(t *testing.T, answer http.HandlerFunc) (*httptest.Server, chan received) {
	t.Helper()
	got := make(chan received, 200)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		rec := received{Path: r.URL.Path, Header: r.Header.Clone(), Body: body}
		_ = json.Unmarshal(body, &rec.JSON)
		got <- rec
		if answer != nil {
			answer(w, r)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(srv.Close)
	return srv, got
}

// toFake carries every request to a local server, whatever its host: no test reaches Discord or Telegram.
type toFake struct{ to string }

func (f toFake) RoundTrip(r *http.Request) (*http.Response, error) {
	u, _ := url.Parse(f.to)
	r = r.Clone(r.Context())
	r.Header.Set("X-Real-Host", r.URL.Host)
	r.URL.Scheme, r.URL.Host = u.Scheme, u.Host
	return http.DefaultTransport.RoundTrip(r)
}

func next(t *testing.T, c chan received) received {
	t.Helper()
	select {
	case r := <-c:
		return r
	case <-time.After(10 * time.Second):
		t.Fatal("nothing received")
		return received{}
	}
}

func none(t *testing.T, c chan received) {
	t.Helper()
	select {
	case r := <-c:
		t.Fatalf("received %s", r.Body)
	case <-time.After(150 * time.Millisecond):
	}
}

func event(kind string, params map[string]string) outside.Event {
	return outside.Event{ID: "ntf_1", Kind: kind, Params: params, At: time.Unix(1_700_000_000, 0)}
}

const nasty = "Film **gras** @everyone <b>x</b> [a](https://piege.test) & `code`\n\u202egpj.exe"

func TestDiscordTakesPlainText(t *testing.T) {
	t.Parallel()
	srv, got := fake(t, nil)
	b := newBench(t, func(o *outside.Options) { o.RoundTripper = toFake{srv.URL} })
	v, secret := b.add(t, outside.Input{Kind: outside.Discord, URL: ptr(discordURL)})
	if secret != "" {
		t.Fatal("Discord has no signing secret")
	}
	b.Tell(event("download.done", map[string]string{"name": nasty}))
	r := next(t, got)
	if r.Header.Get("X-Real-Host") != "discord.com" || r.Path != "/api/webhooks/123456/abcDEF-secret_token" {
		t.Fatalf("sent to %s%s", r.Header.Get("X-Real-Host"), r.Path)
	}
	want := "**Téléchargement terminé**\n" + `Film \*\*gras\*\* \@everyone \<b\>x\<\/b\> \[a\]\(https\:\/\/piege\.test\) \& \` + "`code" + `\` + "` gpj\\.exe"
	if r.JSON["content"] != want {
		t.Fatalf("content\n%q, want\n%q", r.JSON["content"], want)
	}
	if m, _ := r.JSON["allowed_mentions"].(map[string]any); m == nil || len(m["parse"].([]any)) != 0 {
		t.Fatalf("mentions allowed: %v", r.JSON)
	}
	waitFor(t, "sending time", func() bool { return b.state(t, v.ID).LastSentAt != nil })
}

func TestTelegramEscapesHTML(t *testing.T) {
	t.Parallel()
	srv, got := fake(t, func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, `{"ok":true}`) })
	b := newBench(t, func(o *outside.Options) { o.RoundTripper = toFake{srv.URL} })
	b.add(t, outside.Input{Kind: outside.Telegram, Token: ptr(tgToken), Chat: ptr("-100123")})
	b.Tell(event("download.done", map[string]string{"name": nasty}))
	r := next(t, got)
	if r.Header.Get("X-Real-Host") != "api.telegram.org" || r.Path != "/bot"+tgToken+"/sendMessage" || r.JSON["chat_id"] != "-100123" || r.JSON["parse_mode"] != "HTML" {
		t.Fatalf("%s %v", r.Path, r.JSON)
	}
	text := r.JSON["text"].(string)
	if !strings.HasPrefix(text, "<b>Téléchargement terminé</b>\n") || !strings.Contains(text, "&lt;b&gt;x&lt;/b&gt;") || !strings.Contains(text, " &amp; ") ||
		strings.Contains(text, "@everyone") || strings.ContainsRune(text, '\u202e') {
		t.Fatalf("text %q", text)
	}
}

func TestNtfyAtHomeWithItsToken(t *testing.T) {
	t.Parallel()
	srv, got := fake(t, nil)
	b := newBench(t, nil)
	v, _ := b.add(t, outside.Input{Kind: outside.Ntfy, URL: ptr(srv.URL + "/maison"), Token: ptr("tk_secret"), LocalNetwork: ptr(true)})
	if !v.HasToken {
		t.Fatal("token not kept")
	}
	b.Tell(event("guardian.alert", map[string]string{"kind": "disk_absent", "severity": "critical"}))
	r := next(t, got)
	if r.Path != "/" || r.Header.Get("Authorization") != "Bearer tk_secret" || r.JSON["topic"] != "maison" ||
		r.JSON["title"] != "Alerte grave sur le serveur" || r.JSON["message"] != "Un disque a disparu." || r.JSON["priority"] != 5.0 {
		t.Fatalf("%s %v %v", r.Path, r.Header, r.JSON)
	}
}

func TestWebhookIsSigned(t *testing.T) {
	t.Parallel()
	srv, got := fake(t, nil)
	b := newBench(t, nil)
	v, secret := b.add(t, outside.Input{Kind: outside.Webhook, URL: ptr(srv.URL + "/api/webhook/x?a=1"), LocalNetwork: ptr(true)})
	if !strings.HasPrefix(secret, "pfwh_") || len(secret) < 40 {
		t.Fatal("no signing secret")
	}
	b.Tell(event("job.failed", map[string]string{"type": "library.scan"}))
	r := next(t, got)
	stamp := r.Header.Get(outside.TimestampHeader)
	if stamp == "" || r.Header.Get(outside.SignatureHeader) != outside.Sign(secret, stamp, r.Body) || r.Header.Get(outside.DeliveryHeader) != "ntf_1" {
		t.Fatalf("headers %v", r.Header)
	}
	if r.JSON["kind"] != "job.failed" || r.JSON["message"] != "Scan d’une bibliothèque" || r.JSON["at"] != "2023-11-14T22:13:20Z" {
		t.Fatalf("body %s", r.Body)
	}
	// A new secret, given once; the old one no longer signs.
	_, renewed, err := b.Update(context.Background(), admin, v.ID, outside.Input{RenewSecret: true})
	if err != nil || renewed == "" || renewed == secret {
		t.Fatalf("renewed: %v", err)
	}
	if reason, err := b.Test(context.Background(), admin, v.ID); err != nil || reason != "" {
		t.Fatalf("trial: %q, %v", reason, err)
	}
	r = next(t, got)
	if r.Header.Get(outside.SignatureHeader) != outside.Sign(renewed, r.Header.Get(outside.TimestampHeader), r.Body) || r.JSON["kind"] != "test" {
		t.Fatalf("trial %s", r.Body)
	}
}

// The signature a receiver has to find, computed apart (Python's hmac).
func TestSignatureVector(t *testing.T) {
	if got := outside.Sign("pfwh_exemple", "1700000000", []byte(`{"kind":"test"}`)); got != "sha256=cccdb6d6cd8afde5147513b8514be060441c759fa541206a6a76fd5752b30bdb" {
		t.Fatal(got)
	}
}

// Each destination hears only what was chosen for it, and nothing when off.
func TestOnlyWhatWasChosen(t *testing.T) {
	t.Parallel()
	srv, got := fake(t, nil)
	b := newBench(t, nil)
	b.add(t, outside.Input{Kind: outside.Webhook, URL: ptr(srv.URL + "/a"), LocalNetwork: ptr(true), Events: &[]string{"job.failed"}})
	b.add(t, outside.Input{Kind: outside.Webhook, URL: ptr(srv.URL + "/off"), LocalNetwork: ptr(true), Enabled: ptr(false)})
	b.Tell(event("download.done", map[string]string{"name": "x"}))
	b.Tell(event("job.failed", map[string]string{"type": "library.scan"}))
	if r := next(t, got); r.Path != "/a" || r.JSON["kind"] != "job.failed" {
		t.Fatalf("%s %s", r.Path, r.Body)
	}
	none(t, got)
}

func TestAProtectedAccountsTitleStaysHere(t *testing.T) {
	t.Parallel()
	srv, got := fake(t, nil)
	child, adult := id.New(), id.New()
	b := newBench(t, func(o *outside.Options) {
		o.Protected = func(_ context.Context, a id.ID) (bool, error) { return a == child, nil }
	})
	b.add(t, outside.Input{Kind: outside.Webhook, URL: ptr(srv.URL), LocalNetwork: ptr(true)})
	e := event("download.done", map[string]string{"name": "Le Titre"})
	e.Account = &child
	b.Tell(e)
	if r := next(t, got); bytes.Contains(r.Body, []byte("Le Titre")) || r.JSON["message"] != "Un titre est arrivé." {
		t.Fatalf("a protected account's title left: %s", r.Body)
	}
	e.Account = &adult
	b.Tell(e)
	if r := next(t, got); r.JSON["message"] != "Le Titre" {
		t.Fatalf("%s", r.Body)
	}
}

// A refusal sets the destination aside at once, tells it once, and nothing more
// goes there until a trial arrives.
func TestARefusalSetsAside(t *testing.T) {
	t.Parallel()
	var ok atomic.Bool
	srv, got := fake(t, func(w http.ResponseWriter, _ *http.Request) {
		if !ok.Load() {
			w.WriteHeader(http.StatusUnauthorized)
		}
	})
	b := newBench(t, func(o *outside.Options) { o.RoundTripper = toFake{srv.URL} })
	v, _ := b.add(t, outside.Input{Kind: outside.Discord, URL: ptr(discordURL)})
	b.Tell(event("download.done", nil))
	next(t, got)
	if d := <-b.aside; d.ErrorCode != "unauthorized" {
		t.Fatalf("set aside for %q", d.ErrorCode)
	}
	if s := b.state(t, v.ID); s.State != "set_aside" || s.Error != "unauthorized" || s.ErrorAt == nil {
		t.Fatalf("%+v", s)
	}
	b.Tell(event("download.done", nil))
	none(t, got)

	if reason, err := b.Test(context.Background(), admin, v.ID); err != nil || reason != "unauthorized" {
		t.Fatalf("trial: %q, %v", reason, err)
	}
	next(t, got)
	ok.Store(true)
	if reason, err := b.Test(context.Background(), admin, v.ID); err != nil || reason != "" {
		t.Fatalf("trial: %q, %v", reason, err)
	}
	next(t, got)
	if s := b.state(t, v.ID); s.State != "ok" || s.LastSentAt == nil {
		t.Fatalf("%+v", s)
	}
	b.Tell(event("download.done", nil))
	next(t, got)
}

// A service in trouble is tried again, a bounded number of times.
func TestTriesAreBounded(t *testing.T) {
	t.Parallel()
	var n atomic.Int32
	srv, got := fake(t, func(w http.ResponseWriter, _ *http.Request) {
		if n.Add(1) == 2 {
			return // the second try passes
		}
		w.WriteHeader(http.StatusBadGateway)
	})
	b := newBench(t, nil)
	v, _ := b.add(t, outside.Input{Kind: outside.Webhook, URL: ptr(srv.URL), LocalNetwork: ptr(true)})
	b.Tell(event("download.done", nil))
	next(t, got)
	next(t, got)
	waitFor(t, "second try", func() bool { return b.state(t, v.ID).LastSentAt != nil })
	b.Tell(event("download.done", nil))
	if d := <-b.aside; d.ErrorCode != "service_error" {
		t.Fatalf("set aside for %q", d.ErrorCode)
	}
	if n.Load() != 2+3 {
		t.Fatalf("%d requests, want the first two and three tries", n.Load())
	}
}

// A slow destination delays neither who tells nor the other destinations.
func TestASlowServiceSlowsNothing(t *testing.T) {
	t.Parallel()
	hold := make(chan struct{})
	slow, _ := fake(t, func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-hold:
		case <-r.Context().Done():
		}
	})
	defer close(hold)
	quick, got := fake(t, nil)
	b := newBench(t, func(o *outside.Options) { o.Timeout = 400 * time.Millisecond })
	v, _ := b.add(t, outside.Input{Kind: outside.Webhook, URL: ptr(slow.URL), LocalNetwork: ptr(true)})
	b.add(t, outside.Input{Kind: outside.Webhook, URL: ptr(quick.URL), LocalNetwork: ptr(true)})
	start := time.Now()
	for range 1000 {
		b.Tell(event("download.done", nil))
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("telling took %v", d)
	}
	for range 10 {
		next(t, got)
	}
	if s := b.state(t, v.ID); s.State != "ok" || s.LastSentAt != nil {
		t.Fatalf("the slow one should still be tried: %+v", s)
	}
	if d := <-b.aside; d.ErrorCode != "timeout" {
		t.Fatalf("set aside for %q", d.ErrorCode)
	}
}

// Redirects are not followed: neither to the cloud's metadata nor to anywhere else.
func TestARedirectIsNotFollowed(t *testing.T) {
	t.Parallel()
	other, reached := fake(t, nil)
	for _, to := range []string{"http://169.254.169.254/latest/meta-data", other.URL} {
		srv, got := fake(t, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, to, http.StatusTemporaryRedirect) })
		b := newBench(t, nil)
		b.add(t, outside.Input{Kind: outside.Ntfy, URL: ptr(srv.URL + "/t"), Token: ptr("tk_secret"), LocalNetwork: ptr(true)})
		b.Tell(event("download.done", nil))
		next(t, got)
		if d := <-b.aside; d.ErrorCode != "redirected" {
			t.Fatalf("%s: set aside for %q", to, d.ErrorCode)
		}
	}
	none(t, reached)
}

// The home's network is reached only when the administrator said so, and then
// nothing else is; never this server itself, nor link-local addresses.
func TestTheHomeNetworkIsAChoice(t *testing.T) {
	t.Parallel()
	srv, got := fake(t, nil)
	mine := httptest.NewServer(http.NotFoundHandler())
	defer mine.Close()
	outbound.AddOwnPort(mine.Listener.Addr())
	b := newBench(t, nil)
	for _, c := range []struct {
		url    string
		local  bool
		reason string
	}{
		{strings.Replace(srv.URL, "http://", "https://", 1), false, "private_address"},
		{"https://192.168.1.10/hook", false, "private_address"},
		{"http://169.254.169.254/hook", true, "private_address"},
		{mine.URL, true, "private_address"},
		{"http://192.0.2.1/hook", true, "public_address"},
		{srv.URL, true, ""},
	} {
		v, _ := b.add(t, outside.Input{Kind: outside.Webhook, URL: &c.url, LocalNetwork: &c.local})
		if reason, err := b.Test(context.Background(), admin, v.ID); err != nil || reason != c.reason {
			t.Errorf("%s (home: %v): %q, %v; want %q", c.url, c.local, reason, err, c.reason)
		}
	}
	next(t, got)
	none(t, got)
}

func TestWhatIsRefused(t *testing.T) {
	t.Parallel()
	b := newBench(t, nil)
	name := ptr("x")
	for _, c := range []struct {
		in   outside.Input
		code string
	}{
		{outside.Input{Kind: "slack", Name: name, Events: &kinds}, "destination_kind_invalid"},
		{outside.Input{Kind: outside.Discord, Events: &kinds, URL: ptr(discordURL)}, "destination_name_invalid"},
		{outside.Input{Kind: outside.Discord, Name: name, Events: &[]string{"nope"}, URL: ptr(discordURL)}, "destination_events_invalid"},
		{outside.Input{Kind: outside.Discord, Name: name, Events: &kinds, URL: ptr("https://discord.com.piege.test/api/webhooks/1/a")}, "destination_url_invalid"},
		{outside.Input{Kind: outside.Discord, Name: name, Events: &kinds, URL: ptr("https://discord.com/channels/1/2")}, "destination_url_invalid"},
		{outside.Input{Kind: outside.Discord, Name: name, Events: &kinds, URL: ptr(discordURL), LocalNetwork: ptr(true)}, "destination_local_refused"},
		{outside.Input{Kind: outside.Telegram, Name: name, Events: &kinds, Token: ptr("x/../y"), Chat: ptr("1")}, "destination_token_invalid"},
		{outside.Input{Kind: outside.Telegram, Name: name, Events: &kinds, Token: ptr(tgToken), Chat: ptr("moi")}, "destination_chat_invalid"},
		{outside.Input{Kind: outside.Ntfy, Name: name, Events: &kinds, URL: ptr("https://ntfy.sh")}, "destination_url_invalid"},
		{outside.Input{Kind: outside.Ntfy, Name: name, Events: &kinds, URL: ptr("http://ntfy.sh/x")}, "destination_url_needs_https"},
		{outside.Input{Kind: outside.Webhook, Name: name, Events: &kinds, URL: ptr("https://u:p@x.test/")}, "destination_url_invalid"},
		{outside.Input{Kind: outside.Webhook, Name: name, Events: &kinds, URL: ptr("file:///etc/passwd")}, "destination_url_invalid"},
	} {
		_, _, err := b.Create(context.Background(), admin, c.in)
		if e, ok := err.(*outside.Error); !ok || e.Code != c.code {
			t.Errorf("%+v: %v, want %s", c.in, err, c.code)
		}
	}
	quick := identity.Principal{Role: identity.RoleAdmin, QuickUnlocked: true}
	if _, err := b.List(context.Background(), quick); err == nil {
		t.Error("an administrator by quick code reads the destinations")
	}
	if _, _, err := b.Create(context.Background(), identity.Principal{Role: identity.RoleAdult}, outside.Input{Kind: outside.Discord, URL: ptr(discordURL)}); err == nil {
		t.Error("an adult adds a destination")
	}
}

// Neither the API's answers, the logs nor the database show an address or a token.
func TestSecretsStaySealed(t *testing.T) {
	t.Parallel()
	b := newBench(t, func(o *outside.Options) { o.RoundTripper = toFake{"http://127.0.0.1:1"} }) // nobody there
	b.add(t, outside.Input{Kind: outside.Discord, URL: ptr(discordURL)})
	b.add(t, outside.Input{Kind: outside.Telegram, Token: ptr(tgToken), Chat: ptr("424242")})
	b.Tell(event("download.done", nil))
	<-b.aside
	<-b.aside
	all, err := b.List(context.Background(), admin)
	if err != nil {
		t.Fatal(err)
	}
	seen, _ := json.Marshal(all)
	var raw string
	if err := b.db.Reader().QueryRow(`SELECT group_concat(quote(config_sealed) || CAST(config_sealed AS TEXT) || name || events || error_code) FROM notify_destinations`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.log.String(), "unreachable") {
		t.Fatalf("the failure is not logged: %s", b.log)
	}
	for where, text := range map[string]string{"API": string(seen), "log": b.log.String(), "database": raw} {
		for _, s := range []string{"abcDEF", "webhooks/", tgToken[7:], "424242", "discord.com"} {
			if strings.Contains(text, s) {
				t.Errorf("%s shows %q", where, s)
			}
		}
	}
}

// A token never follows the address to another server by itself.
func TestATokenStaysWithItsServer(t *testing.T) {
	t.Parallel()
	b := newBench(t, nil)
	ctx := context.Background()
	v, _ := b.add(t, outside.Input{Kind: outside.Ntfy, URL: ptr("https://ntfy.sh/a"), Token: ptr("tk_1")})
	if v, _, err := b.Update(ctx, admin, v.ID, outside.Input{URL: ptr("https://ntfy.sh/b")}); err != nil || !v.HasToken {
		t.Fatalf("same server: %+v, %v", v, err)
	}
	if v, _, err := b.Update(ctx, admin, v.ID, outside.Input{URL: ptr("https://autre.test/b")}); err != nil || v.HasToken {
		t.Fatalf("another server: %+v, %v", v, err)
	}
	if err := b.Delete(ctx, admin, v.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Test(ctx, admin, v.ID); err != outside.ErrNotFound {
		t.Fatalf("removed: %v", err)
	}
}

// A correction made while a message waits to be tried again is taken at once.
func TestACorrectionIsTakenAtOnce(t *testing.T) {
	t.Parallel()
	bad, first := fake(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) })
	good, got := fake(t, nil)
	b := newBench(t, func(o *outside.Options) { o.Retries = []time.Duration{time.Hour} })
	v, _ := b.add(t, outside.Input{Kind: outside.Webhook, URL: ptr(bad.URL), LocalNetwork: ptr(true)})
	b.Tell(event("download.done", nil))
	next(t, first)
	time.Sleep(50 * time.Millisecond) // into its pause
	if _, _, err := b.Update(context.Background(), admin, v.ID, outside.Input{URL: ptr(good.URL)}); err != nil {
		t.Fatal(err)
	}
	next(t, got)
}

func TestWordsForEveryKind(t *testing.T) {
	t.Parallel()
	srv, got := fake(t, nil)
	for _, l := range []string{"fr", "en-GB"} {
		b := newBench(t, func(o *outside.Options) {
			o.Locale = func(context.Context) string { return l }
			o.Events = []string{"guardian.alert", "job.failed", "errors.repeated", "update.available", "download.done", "download.failed", "request.new"}
		})
		b.add(t, outside.Input{Kind: outside.Webhook, URL: ptr(srv.URL), LocalNetwork: ptr(true), Events: ptr(b.Events())})
		var titles []string
		for _, k := range b.Events() {
			b.Tell(event(k, map[string]string{"version": "1.5.0", "message": "boom", "count": "12"}))
			r := next(t, got)
			title, text := r.JSON["title"].(string), r.JSON["message"].(string)
			if title == "" || text == "" || strings.ContainsAny(text, "{}") || slices.Contains(titles, title) {
				t.Errorf("%s %s: %q, %q", l, k, title, text)
			}
			titles = append(titles, title)
		}
	}
}
