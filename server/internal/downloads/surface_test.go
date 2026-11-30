package downloads

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/surfaces"
)

func TestQueueSurface(t *testing.T) {
	e := newEnv(t)
	now := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
	e.s.now = func() time.Time { return now }
	total := int64(10 << 30)
	ago := func(d time.Duration) *time.Time { t := now.Add(-d); return &t }
	add := func(owner id.ID, name string, st State, done int64, rate int64, finished *time.Time, msg string) id.ID {
		d := Download{ID: id.New(), Owner: owner, Library: e.lib.ID, Name: name, State: st, BytesTotal: &total, BytesDone: done,
			RateBps: rate, FinishedAt: finished, ErrMsg: msg, CreatedAt: now.Add(-time.Hour)}
		e.store.rows[d.ID] = d
		return d.ID
	}
	film := add(e.adult.AccountID, "Mon.Film.2160p.mkv", Downloading, total*42/100, 20<<20, nil, "")
	add(e.adult.AccountID, "Ma.Serie.S01", Queued, 0, 0, nil, "")
	add(e.adult.AccountID, "Ancien.Film.mkv", Completed, total, 0, ago(48*time.Hour), "")
	add(e.adult.AccountID, "Tres.Ancien.mkv", Completed, total, 0, ago(40*24*time.Hour), "")
	failed := add(e.adult.AccountID, "Archive.zip", Failed, 0, 0, ago(time.Hour), "Ce n'est pas une vidéo")
	add(e.admin.AccountID, "Film.Admin.mkv", Downloading, total/2, 10<<20, nil, "")

	q := &QueueSurface{S: e.s, Accounts: func(context.Context, identity.Principal) map[id.ID]string {
		return map[id.ID]string{e.adult.AccountID: "Valentin", e.admin.AccountID: "Admin"}
	}}
	render := func(p identity.Principal, scope string, version int, client string) (surfaces.Page, string) {
		t.Helper()
		raw, err := q.RenderFor(e.ctx, p, surfaces.Request{Surface: "queue", Params: map[string]string{"scope": scope}, Locale: "fr-FR"})
		if err != nil {
			t.Fatal(err)
		}
		pg, err := surfaces.Validate(raw)
		if err != nil {
			t.Fatalf("out of contract: %v\n%s", err, raw)
		}
		pg = pg.For(client, version)
		out, _ := json.Marshal(pg)
		return pg, string(out)
	}

	// An account sees its own, never another's; the history stops at 30 days.
	pg, mine := render(e.adult, "all", 2, "tv") // all means nothing to a member
	for _, want := range []string{"Mon.Film.2160p.mkv", "Ma.Serie.S01", "Ancien.Film.mkv", "Archive.zip", "Échec", "Ce n'est pas une vidéo",
		"Films", `"progress":0.42`, `"progress_label":"42 % · 4 min"`, "20 Mo/s", `"type":"header"`, `"action":"pause"`, `"action":"retry"`,
		`"action":"cancel"`, `"destructive":true`, "Tout mettre en pause", `"live":true`} {
		if !strings.Contains(mine, want) {
			t.Errorf("member page lacks %q:\n%s", want, mine)
		}
	}
	for _, never := range []string{"Film.Admin.mkv", "Tres.Ancien.mkv", `"type":"tabs"`, "Valentin"} {
		if strings.Contains(mine, never) {
			t.Errorf("member page shows %q", never)
		}
	}
	if pg.LiveS != 2 {
		t.Errorf("live_s %d", pg.LiveS)
	}
	// An administrator sees theirs, or every account's, with names.
	_, adminMine := render(e.admin, "", 2, "web")
	if strings.Contains(adminMine, "Mon.Film") || !strings.Contains(adminMine, "Film.Admin.mkv") || !strings.Contains(adminMine, `"type":"tabs"`) {
		t.Errorf("admin, own: %s", adminMine)
	}
	_, all := render(e.admin, "all", 2, "web")
	if !strings.Contains(all, "Mon.Film") || !strings.Contains(all, "Valentin") || !strings.Contains(all, `"selected":"all"`) {
		t.Errorf("admin, all: %s", all)
	}
	// A client of version 1 still reads the figures and the rows, without
	// what it cannot draw.
	v1, old := render(e.adult, "", 1, "tv")
	for _, never := range []string{`"header"`, `"tabs"`, `"actions"`, `"meta"`, `"live"`, "progress_label", "live_s"} {
		if strings.Contains(old, never) {
			t.Errorf("version 1 gets %s: %s", never, old)
		}
	}
	if v1.Blocks[0].(map[string]any)["type"] != "stats" || !strings.Contains(old, "Mon.Film.2160p.mkv") {
		t.Errorf("version 1: %s", old)
	}

	// The actions, with the account's own rights.
	act := func(p identity.Principal, action, target string) (string, error) {
		raw, err := q.ActionFor(e.ctx, p, surfaces.Request{Surface: "queue", Params: map[string]string{"id": target}, Locale: "fr"}, action, nil)
		return string(raw), err
	}
	filmID := id.Encode(id.Download, film)
	if out, err := act(e.adult, "pause", filmID); err != nil || !strings.Contains(out, "Mis en pause") || e.store.rows[film].State != Paused {
		t.Fatalf("pause: %v %s %s", err, out, e.store.rows[film].State)
	}
	if _, err := act(e.adult, "resume", filmID); err != nil || e.store.rows[film].State != Queued {
		t.Fatalf("resume: %v %s", err, e.store.rows[film].State)
	}
	if _, err := act(e.adult, "retry", id.Encode(id.Download, failed)); err != nil || e.store.rows[failed].State != Queued {
		t.Fatalf("retry: %v %s", err, e.store.rows[failed].State)
	}
	if _, err := act(e.adult, "pause_all", ""); err != nil || e.store.rows[film].State != Paused {
		t.Fatalf("pause all: %v", err)
	}
	if _, err := act(e.adult, "resume_all", ""); err != nil || e.store.rows[film].State != Queued {
		t.Fatalf("resume all: %v", err)
	}
	// Someone else's download: as if it did not exist.
	stranger := identity.Principal{AccountID: id.New(), Role: identity.RoleAdult, Policy: identity.Policy{DownloadsAllowed: true}}
	if _, err := act(stranger, "cancel", filmID); err == nil {
		t.Fatal("a stranger cancelled a download")
	}
	if _, err := act(e.adult, "cancel", filmID); err != nil || e.store.rows[film].ID == film {
		t.Fatalf("cancel: %v", err)
	}
	if _, err := act(e.adult, "explode", filmID); err == nil {
		t.Fatal("an unknown action ran")
	}
	if _, err := act(e.adult, "pause", "../x"); err == nil {
		t.Fatal("a bad id was taken")
	}

	// English, and an empty page.
	e.store.rows = map[id.ID]Download{}
	raw, _ := q.RenderFor(e.ctx, e.adult, surfaces.Request{Surface: "queue", Locale: "en-US"})
	if !strings.Contains(string(raw), "No download in progress") {
		t.Errorf("empty, English: %s", raw)
	}
	if _, err := surfaces.Validate(raw); err != nil {
		t.Fatal(err)
	}
	// Someone not allowed to download gets nothing.
	if _, err := q.RenderFor(e.ctx, identity.Principal{AccountID: id.New(), Role: identity.RoleAdult}, surfaces.Request{Surface: "queue"}); err == nil {
		t.Error("a member without the right got the page")
	}
}

func TestSizes(t *testing.T) {
	for _, c := range []struct {
		b      int64
		locale string
		want   string
	}{{22_500 << 20, "fr", "22 Go"}, {int64(22.5 * (1 << 30)), "fr", "22,5 Go"}, {740 << 20, "fr", "740 Mo"}, {1536, "en", "1.5 KB"}, {5 << 40, "en", "5 TB"}} {
		if got := size(c.b, c.locale); got != c.want {
			t.Errorf("size(%d, %s) = %q, want %q", c.b, c.locale, got, c.want)
		}
	}
}
