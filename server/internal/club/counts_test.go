package club

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// accessLog writes a line as Caddy's filtered access log does: no address, no
// port, no headers, the user agent appended as "ua".
func accessLog(at time.Time, method, uri string, status int, ua string) string {
	l := map[string]any{
		"level": "info", "ts": float64(at.UnixNano()) / 1e9, "logger": "http.log.access.counts", "msg": "handled request",
		"request":    map[string]any{"proto": "HTTP/2.0", "method": method, "host": "updates.protoflix.club", "uri": uri},
		"bytes_read": 0, "duration": 0.002, "size": 1234, "status": status,
	}
	if ua != "" {
		l["ua"] = ua
	}
	b, _ := json.Marshal(l)
	return string(b) + "\n"
}

var day1 = time.Date(2026, 11, 9, 23, 59, 30, 0, time.UTC)

func TestClassify(t *testing.T) {
	for _, c := range []struct {
		method, uri string
		status      int
		ua          string
		want        string // "kind/item", "" for nothing
	}{
		{"GET", "/stable/latest.json", 200, "ProtoFlix/1.0.0", "install-check/1.0.0"},
		{"GET", "/stable/latest.json", 304, "ProtoFlix/1.0.1", "install-check/1.0.1"},
		{"GET", "/stable/latest.json", 200, "ProtoFlix/1.1.0 (linux; amd64)", "install-check/1.1.0"},
		// not a server: a release check, a browser, a robot
		{"GET", "/stable/latest.json", 200, "curl/8.5.0", ""},
		{"GET", "/stable/latest.json", 200, "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)", ""},
		{"GET", "/stable/latest.json", 200, "", ""},
		{"GET", "/stable/latest.json", 200, "ProtoFlix/<script>", ""},
		{"HEAD", "/stable/latest.json", 200, "ProtoFlix/1.0.0", ""},
		{"GET", "/stable/latest.json", 404, "ProtoFlix/1.0.0", ""},
		{"GET", "/stable/latest.json.sig", 200, "ProtoFlix/1.0.0", ""},
		{"GET", "/stable/keys.json", 200, "ProtoFlix/1.0.0", ""},
		{"GET", "/stable/1.0.0/protoflix_1.0.0_amd64.deb", 200, "", "deb/1.0.0 amd64"},
		{"GET", "/stable/1.0.0/protoflix_1.0.0_arm64.deb?x=1", 200, "Wget/1.21", "deb/1.0.0 arm64"},
		{"GET", "/stable/1.0.0/protoflix_1.0.0_arm64.deb", 206, "", ""},
		{"GET", "/stable/1.0.0/protoflix_1.0.0_arm64.deb", 200, "Mozilla/5.0 (compatible; protoflix-site-check)", ""},
		{"GET", "/stable/1.0.0/protoflix_1.0.0_arm64.deb", 200, "protoflix-release-check/1", ""},
		// robots fetch every link they find: not downloads
		{"GET", "/stable/1.1.0/protoflix_1.1.0_arm64.deb", 200, "Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; ClaudeBot/1.0; +claudebot@anthropic.com)", ""},
		{"GET", "/stable/1.1.0/protoflix_1.1.0_arm64.deb", 200, "Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)", ""},
		{"GET", "/stable/1.1.0/protoflix_1.1.0_arm64.deb", 200, "PuppisMonitor/1.0 (+https://puppis.app/robot)", ""},
		{"GET", "/stable/1.0.0/protoflix_1.0.0_amd64.deb", 200, "curl/8.21.0", ""},
		{"GET", "/stable/1.1.0/protoflix_1.1.0_arm64.deb", 200, "Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0", "deb/1.1.0 arm64"},
		{"HEAD", "/stable/1.0.0/protoflix_1.0.0_amd64.deb", 200, "", ""},
		{"GET", "/stable/1.0.0/protoflix_1.0.0_amd64.deb", 404, "", ""},
		{"GET", "/stable/1.0.0/protoflix-1.0.0-linux-arm64.tar.gz", 200, "", "archive/1.0.0 arm64"},
		{"GET", "/stable/1.0.0/protoflix-1.0.0-ffmpeg-sources.tar", 200, "", ""},
		{"GET", "/v2/protoflix/manifests/latest", 200, "docker/27.3.1 go/go1.22.7 git-commit/41ca978 kernel/6.1.0 os/linux arch/amd64 UpstreamClient(Docker-Client/27.3.1 \\(linux\\))", "docker/latest"},
		{"HEAD", "/v2/protoflix/manifests/1.0.0", 200, "containerd/v1.7.22", "docker/1.0.0"},
		{"HEAD", "/v2/protoflix/manifests/1.1.0", 200, "containers/5.32.2 (github.com/containers/image)", "docker/1.1.0"},
		// a manifest read by hand or by a check is not a pull
		{"GET", "/v2/protoflix/manifests/1.1.0", 200, "curl/8.21.0", ""},
		{"HEAD", "/v2/protoflix/manifests/1.1.0", 200, "", ""},
		{"GET", "/v2/protoflix/manifests/sha256:" + strings.Repeat("a", 64), 200, "", ""},
		{"GET", "/v2/protoflix/manifests/sha256_" + strings.Repeat("a", 64), 200, "", ""},
		{"GET", "/v2/protoflix/manifests/nope", 404, "", ""},
		{"GET", "/v2/protoflix/blobs/sha256:" + strings.Repeat("b", 64), 200, "", ""},
		{"GET", "/v2/", 200, "", ""},
		{"GET", "/fichiers/applications/ProtoFlix-tv-0.2.15.apk", 200, "", "apk/tv 0.2.15"},
		{"GET", "/fichiers/applications/ProtoFlix-mobile-0.3.13.apk", 200, "", "apk/mobile 0.3.13"},
		{"GET", "/fichiers/applications/ProtoFlix-mobile-0.3.0.apk", 206, "", ""},
		{"HEAD", "/fichiers/applications/ProtoFlix-tv-0.2.15.apk", 200, "", ""},
		{"GET", "/fichiers/applications/ffmpeg-licence.txt", 200, "", ""},
		{"GET", "/fichiers/applications/../applications/ProtoFlix-tv-0.2.15.apk", 200, "", ""},
		{"GET", "/telecharger/", 200, "", ""},
	} {
		k, ok := classify([]byte(accessLog(day1, c.method, c.uri, c.status, c.ua)))
		got := ""
		if ok {
			got = k.kind + "/" + k.item
			if k.day != "2026-11-09" {
				t.Errorf("%s %s: day %s", c.method, c.uri, k.day)
			}
		}
		if got != c.want {
			t.Errorf("%s %s %d %q: %q, want %q", c.method, c.uri, c.status, c.ua, got, c.want)
		}
	}
	// Not a line of Caddy's: nothing.
	for _, b := range []string{"", "{", "not json\n", `{"status":200,"request":{"method":"GET","uri":"/stable/latest.json"}}`} {
		if _, ok := classify([]byte(b)); ok {
			t.Errorf("%q counted", b)
		}
	}
	// The user agent read from the headers when the log keeps them.
	k, ok := classify([]byte(`{"ts":1762732800.5,"status":200,"request":{"method":"GET","uri":"/stable/latest.json","headers":{"User-Agent":["ProtoFlix/0.9.3"]}}}`))
	if !ok || k.item != "0.9.3" || k.day != "2025-11-10" {
		t.Fatalf("headers: %+v %v", k, ok)
	}
}

func appendFile(t *testing.T, p, s string) {
	t.Helper()
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(s); err != nil {
		t.Fatal(err)
	}
	f.Close()
}

// counted gives the table as "day kind item=count" lines.
func counted(t *testing.T, s *Service) string {
	t.Helper()
	rows, err := s.db.Reader().Query(`SELECT day, kind, item, count FROM download_daily ORDER BY day, kind, item`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var day, kind, item string
		var n int
		if err := rows.Scan(&day, &kind, &item, &n); err != nil {
			t.Fatal(err)
		}
		out = append(out, fmt.Sprintf("%s %s %s=%d", day, kind, item, n))
	}
	return strings.Join(out, "; ")
}

func TestCountsReadIncrementally(t *testing.T) {
	s, _, _ := newService(t)
	dir := t.TempDir()
	p := filepath.Join(dir, "updates.log")
	s.o.CountsLogs = []string{p}
	read := func() {
		t.Helper()
		if err := s.ReadCounts(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	read() // no file yet: nothing, no error

	check := accessLog(day1, "GET", "/stable/latest.json", 200, "ProtoFlix/1.0.0")
	deb := accessLog(day1, "GET", "/stable/1.0.0/protoflix_1.0.0_amd64.deb", 200, "")
	appendFile(t, p, check+deb+accessLog(day1, "HEAD", "/stable/1.0.0/protoflix_1.0.0_amd64.deb", 200, "")+
		accessLog(day1, "GET", "/stable/1.0.0/protoflix_1.0.0_amd64.deb", 404, ""))
	// A last line half written is left for the next reading.
	half := len(check) / 2
	appendFile(t, p, check[:half])
	read()
	if got := counted(t, s); got != "2026-11-09 deb 1.0.0 amd64=1; 2026-11-09 install-check 1.0.0=1" {
		t.Fatalf("first reading: %s", got)
	}
	read() // nothing new: nothing counted twice
	appendFile(t, p, check[half:])
	read()
	if got := counted(t, s); got != "2026-11-09 deb 1.0.0 amd64=1; 2026-11-09 install-check 1.0.0=2" {
		t.Fatalf("line ended: %s", got)
	}

	// Caddy rolls the log: lines written to the old file since the last reading
	// are read from it, then the new one from its start.
	appendFile(t, p, deb)
	rolled := filepath.Join(dir, "updates-2026-11-10T00-00-00.000.log")
	if err := os.Rename(p, rolled); err != nil {
		t.Fatal(err)
	}
	day2 := day1.Add(time.Minute)
	appendFile(t, p, accessLog(day2, "GET", "/v2/protoflix/manifests/latest", 200, "docker/27.3.1")+accessLog(day2, "GET", "/stable/latest.json", 200, "ProtoFlix/1.0.1"))
	read()
	want := "2026-11-09 deb 1.0.0 amd64=2; 2026-11-09 install-check 1.0.0=2; 2026-11-10 docker latest=1; 2026-11-10 install-check 1.0.1=1"
	if got := counted(t, s); got != want {
		t.Fatalf("after the roll: %s", got)
	}

	// Rolled again, the old file gone (roll_keep): only the new one is read.
	appendFile(t, p, deb) // lost with the old file
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	os.Remove(rolled)
	appendFile(t, p, accessLog(day2, "GET", "/fichiers/applications/ProtoFlix-tv-0.2.15.apk", 200, ""))
	read()
	if got := counted(t, s); got != strings.Replace(want, "2026-11-10 docker", "2026-11-10 apk tv 0.2.15=1; 2026-11-10 docker", 1) {
		t.Fatalf("old file gone: %s", got)
	}

	// Nothing of a request is kept but the counts.
	var cursor string
	if err := s.db.Reader().QueryRow(`SELECT head || ' ' || offset FROM counts_cursor`).Scan(&cursor); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(cursor, "ProtoFlix") || strings.Contains(cursor, "stable") {
		t.Fatalf("cursor keeps a line: %s", cursor)
	}
}

func TestDownloadStatsAPI(t *testing.T) {
	w := newWorld(t) // the clock is at 2026-11-10 12:00 UTC
	owner, _, _ := w.staff("owner@example.org", OwnerRole)
	var st DownloadStats
	owner.okay("GET", "/api/admin/stats/downloads?days=7", nil, &st)
	if st.Enabled || st.Since != "" || len(st.Days) != 7 || st.Days[6] != "2026-11-10" || st.Installs.Day != "2026-11-09" || st.Installs.Total != 0 {
		t.Fatalf("off: %+v", st)
	}

	p := filepath.Join(t.TempDir(), "counts.log")
	w.s.o.CountsLogs = []string{p}
	var lines string
	for i := range 3 {
		lines += accessLog(day1, "GET", "/stable/latest.json", 200, "ProtoFlix/1.0.0")
		if i < 2 {
			lines += accessLog(day1, "GET", "/stable/latest.json", 200, "ProtoFlix/0.9.3")
		}
	}
	lines += accessLog(day1.AddDate(0, 0, -20), "GET", "/stable/1.0.0/protoflix_1.0.0_amd64.deb", 200, "")
	lines += accessLog(day1.Add(time.Hour), "GET", "/fichiers/applications/ProtoFlix-tv-0.2.15.apk", 200, "")
	appendFile(t, p, lines)
	if err := w.s.ReadCounts(t.Context()); err != nil {
		t.Fatal(err)
	}
	owner.okay("GET", "/api/admin/stats/downloads?days=7", nil, &st)
	if !st.Enabled || st.ReadAt == nil || st.Problem != "" || st.Since != "2026-10-20" {
		t.Fatalf("on: %+v", st)
	}
	if st.Installs.Total != 5 || len(st.Installs.ByVersion) != 2 || st.Installs.ByVersion[0].Item != "1.0.0" || st.Installs.ByVersion[0].Count != 3 {
		t.Fatalf("installs: %+v", st.Installs)
	}
	if st.Series[KindInstall][5] != 5 || st.Series[KindAPK][6] != 1 || st.Series[KindDeb][5] != 0 {
		t.Fatalf("series: %+v", st.Series)
	}
	for _, it := range st.Items {
		if it.Kind == KindDeb {
			t.Fatalf("a download of 20 days ago in the last 7: %+v", st.Items)
		}
	}
	deb := st.Kinds[0]
	if deb.Kind != KindDeb || deb.D7 != 0 || deb.D30 != 1 || deb.D90 != 1 {
		t.Fatalf("kinds: %+v", st.Kinds)
	}
	owner.fail("GET", "/api/admin/stats/downloads?days=0", nil, 400, "bad_request")
	owner.fail("GET", "/api/admin/stats/downloads?days=x", nil, 400, "bad_request")

	// A file the service cannot read is said on the page.
	w.s.o.CountsLogs = []string{t.TempDir()}
	if err := w.s.ReadCounts(t.Context()); err == nil {
		t.Fatal("a folder read as a log")
	}
	owner.okay("GET", "/api/admin/stats/downloads", nil, &st)
	if st.Problem == "" || len(st.Days) != 30 {
		t.Fatalf("problem: %+v", st)
	}

	// A member, or the team without the permission, sees nothing.
	member, _ := w.member("lea@example.org", "Léa")
	member.fail("GET", "/api/admin/stats/downloads", nil, 403, "permission")
	reviewer, _, _ := w.staff("relecteur@example.org", "reviewer")
	reviewer.fail("GET", "/api/admin/stats/downloads", nil, 403, "permission")
}

// A download counts only when every byte of the file left.
func TestCountsWholeFile(t *testing.T) {
	w := newWorld(t)
	files := t.TempDir()
	if err := os.MkdirAll(filepath.Join(files, "1.1.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(files, "1.1.0", "protoflix_1.1.0_amd64.deb"), make([]byte, 1000), 0o644); err != nil {
		t.Fatal(err)
	}
	w.s.o.CountsFiles = map[string]string{"/stable/": files}
	line := func(size int, uri string) string {
		var l map[string]any
		_ = json.Unmarshal([]byte(accessLog(day1, "GET", uri, 200, "Wget/1.21")), &l)
		l["size"] = size
		b, _ := json.Marshal(l)
		return string(b) + "\n"
	}
	p := filepath.Join(t.TempDir(), "updates.log")
	appendFile(t, p, line(1000, "/stable/1.1.0/protoflix_1.1.0_amd64.deb")+ // whole
		line(400, "/stable/1.1.0/protoflix_1.1.0_amd64.deb")+ // stopped on the way
		line(10, "/stable/1.1.0/protoflix_1.1.0_arm64.deb")) // not on disk any more: counted
	w.s.o.CountsLogs = []string{p}
	if err := w.s.ReadCounts(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got, want := counted(t, w.s), "2026-11-09 deb 1.1.0 amd64=1; 2026-11-09 deb 1.1.0 arm64=1"; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}
