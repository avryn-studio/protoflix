package club

import (
	"crypto/sha256"
	"encoding/hex"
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
		{"GET", "/stable/1.0.0/protoflix_1.0.0_amd64.deb", 200, "Wget/1.21.4", "deb/1.0.0 amd64"},
		// no user agent: a script, not counted (every browser, wget, apt sends one)
		{"GET", "/stable/1.0.0/protoflix_1.0.0_amd64.deb", 200, "", ""},
		// a ProtoFlix server fetching a package updates itself: an update, not a download
		{"GET", "/stable/1.2.0/protoflix_1.2.0_amd64.deb", 200, "ProtoFlix/1.1.1", "update/1.2.0 amd64"},
		{"GET", "/stable/1.2.0/protoflix-1.2.0-linux-arm64.tar.gz", 200, "ProtoFlix/1.1.1", "update/1.2.0 arm64"},
		// a development build is one of the project's servers: nothing counted
		{"GET", "/stable/1.2.0/protoflix_1.2.0_amd64.deb", 200, "ProtoFlix/1.2.0-dev", ""},
		{"GET", "/stable/1.2.0/protoflix_1.2.0_amd64.deb", 200, "ProtoFlix/1.2.0-dev.143", ""},
		{"GET", "/stable/latest.json", 200, "ProtoFlix/1.2.0-dev", ""},
		{"GET", "/stable/latest.json", 200, "ProtoFlix/1.2.0-dev.204", ""},
		{"GET", "/stable/latest.json", 200, "ProtoFlix/1.2.0-dirty", ""},
		{"GET", "/stable/latest.json", 200, "ProtoFlix/1.2.0-rc.1", "install-check/1.2.0-rc.1"},
		{"GET", "/stable/1.0.0/protoflix_1.0.0_arm64.deb?x=1", 200, "Wget/1.21", "deb/1.0.0 arm64"},
		{"GET", "/stable/1.0.0/protoflix_1.0.0_arm64.deb", 206, "", ""},
		{"GET", "/stable/1.0.0/protoflix_1.0.0_arm64.deb", 200, "Mozilla/5.0 (compatible; protoflix-site-check)", ""},
		{"GET", "/stable/1.0.0/protoflix_1.0.0_arm64.deb", 200, "protoflix-release-check/1", ""},
		// robots fetch every link they find: not downloads
		{"GET", "/stable/1.1.0/protoflix_1.1.0_arm64.deb", 200, "Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; ClaudeBot/1.0; +claudebot@anthropic.com)", ""},
		{"GET", "/stable/1.1.0/protoflix_1.1.0_arm64.deb", 200, "Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)", ""},
		{"GET", "/stable/1.1.0/protoflix_1.1.0_arm64.deb", 200, "Mozilla/5.0 (Linux; Android 6.0.1; Nexus 5X Build/MMB29P) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.8127.107 Mobile Safari/537.36 (compatible; GoogleOther)", ""},
		{"GET", "/stable/1.1.0/protoflix_1.1.0_arm64.deb", 200, "PuppisMonitor/1.0 (+https://puppis.app/robot)", ""},
		{"GET", "/stable/1.0.0/protoflix_1.0.0_amd64.deb", 200, "curl/8.21.0", ""},
		{"GET", "/stable/1.1.0/protoflix_1.1.0_arm64.deb", 200, "Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0", "deb/1.1.0 arm64"},
		{"HEAD", "/stable/1.0.0/protoflix_1.0.0_amd64.deb", 200, "", ""},
		{"GET", "/stable/1.0.0/protoflix_1.0.0_amd64.deb", 404, "", ""},
		{"GET", "/stable/1.0.0/protoflix-1.0.0-linux-arm64.tar.gz", 200, "Wget/1.21.4", "archive/1.0.0 arm64"},
		{"GET", "/stable/1.0.0/protoflix-1.0.0-ffmpeg-sources.tar", 200, "", ""},
		// the image: only the index fetched by digest, by a container client
		{"GET", "/v2/protoflix/manifests/sha256:" + strings.Repeat("a", 64), 200, "docker/27.3.1 go/go1.22.7 git-commit/41ca978 kernel/6.1.0 os/linux arch/amd64", "docker/sha256:" + strings.Repeat("a", 64)},
		{"GET", "/v2/protoflix/manifests/sha256:" + strings.Repeat("a", 64), 200, "containerd/v1.7.22", "docker/sha256:" + strings.Repeat("a", 64)},
		// the tag read by HEAD then GET on every pull and every check: not a download
		{"GET", "/v2/protoflix/manifests/latest", 200, "docker/27.3.1", ""},
		{"HEAD", "/v2/protoflix/manifests/1.0.0", 200, "containerd/v1.7.22", ""},
		{"HEAD", "/v2/protoflix/manifests/sha256:" + strings.Repeat("a", 64), 200, "docker/27.3.1", ""},
		// a manifest read by hand or by a check is not a pull
		{"GET", "/v2/protoflix/manifests/1.1.0", 200, "curl/8.21.0", ""},
		{"GET", "/v2/protoflix/manifests/sha256:" + strings.Repeat("a", 64), 200, "curl/8.21.0", ""},
		{"GET", "/v2/protoflix/manifests/sha256:" + strings.Repeat("a", 64), 200, "", ""},
		{"GET", "/v2/protoflix/manifests/sha256:abc", 200, "docker/27.3.1", ""},
		{"GET", "/v2/protoflix/manifests/sha256_" + strings.Repeat("a", 64), 200, "docker/27.3.1", ""},
		{"GET", "/v2/protoflix/manifests/nope", 404, "", ""},
		// a layer, for the first installations: whole (200), by a container client
		{"GET", "/v2/protoflix/blobs/sha256:" + strings.Repeat("b", 64), 200, "docker/27.3.1", "docker-new/sha256:" + strings.Repeat("b", 64)},
		{"GET", "/v2/protoflix/blobs/sha256:" + strings.Repeat("b", 64), 206, "docker/27.3.1", ""},
		{"HEAD", "/v2/protoflix/blobs/sha256:" + strings.Repeat("b", 64), 200, "docker/27.3.1", ""},
		{"GET", "/v2/protoflix/blobs/sha256:" + strings.Repeat("b", 64), 200, "", ""},
		{"GET", "/v2/", 200, "", ""},
		{"GET", "/fichiers/applications/ProtoFlix-tv-0.2.15.apk", 200, "Mozilla/5.0 (Linux; Android 14; Pixel 9 Pro) AppleWebKit/537.36 Chrome/131.0 Mobile Safari/537.36", "apk/tv 0.2.15"},
		{"GET", "/fichiers/applications/ProtoFlix-tv-0.2.15.apk", 200, "", ""},
		{"GET", "/fichiers/applications/ProtoFlix-mobile-0.3.13.apk", 200, "Wget/1.21.4", "apk/mobile 0.3.13"},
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
	deb := accessLog(day1, "GET", "/stable/1.0.0/protoflix_1.0.0_amd64.deb", 200, "Wget/1.21.4")
	appendFile(t, p, check+deb+accessLog(day1, "HEAD", "/stable/1.0.0/protoflix_1.0.0_amd64.deb", 200, "")+
		accessLog(day1, "GET", "/stable/1.0.0/protoflix_1.0.0_amd64.deb", 404, ""))
	// A last line half written is left for the next reading.
	half := len(check) / 2
	appendFile(t, p, check[:half])
	read()
	if got := counted(t, s); got != "2026-11-09 client deb wget=1; 2026-11-09 deb 1.0.0 amd64=1; 2026-11-09 install-check 1.0.0=1" {
		t.Fatalf("first reading: %s", got)
	}
	read() // nothing new: nothing counted twice
	appendFile(t, p, check[half:])
	read()
	if got := counted(t, s); got != "2026-11-09 client deb wget=1; 2026-11-09 deb 1.0.0 amd64=1; 2026-11-09 install-check 1.0.0=2" {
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
	reg := newRegistry(t)
	s.o.CountsImage = reg.dir
	index := "/v2/protoflix/manifests/" + reg.put("latest", "1", "amd64")
	appendFile(t, p, accessLog(day2, "GET", index, 200, "docker/27.3.1")+accessLog(day2, "GET", "/stable/latest.json", 200, "ProtoFlix/1.0.1"))
	read()
	want := "2026-11-09 client deb wget=2; 2026-11-09 deb 1.0.0 amd64=2; 2026-11-09 install-check 1.0.0=2; 2026-11-10 client docker Docker · Linux=1; 2026-11-10 docker latest amd64=1; 2026-11-10 install-check 1.0.1=1"
	if got := counted(t, s); got != want {
		t.Fatalf("after the roll: %s", got)
	}

	// Rolled again, the old file gone (roll_keep): only the new one is read.
	appendFile(t, p, deb) // lost with the old file
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	os.Remove(rolled)
	appendFile(t, p, accessLog(day2, "GET", "/fichiers/applications/ProtoFlix-tv-0.2.15.apk", 200, "Wget/1.21.4"))
	read()
	if got := counted(t, s); got != strings.Replace(want, "2026-11-10 client", "2026-11-10 apk tv 0.2.15=1; 2026-11-10 client apk wget=1; 2026-11-10 client", 1) {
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
	lines += accessLog(day1.AddDate(0, 0, -20), "GET", "/stable/1.0.0/protoflix_1.0.0_amd64.deb", 200, "Wget/1.21.4")
	lines += accessLog(day1.Add(time.Hour), "GET", "/fichiers/applications/ProtoFlix-tv-0.2.15.apk", 200, "Wget/1.21.4")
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
	if got, want := counted(t, w.s), "2026-11-09 client deb wget=2; 2026-11-09 deb 1.1.0 amd64=1; 2026-11-09 deb 1.1.0 arm64=1"; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

// registry is a folder laid out as the registry's: one index per tag in
// index/, each machine's manifest in image/sha256_<hex>.
type registry struct {
	t   *testing.T
	dir string // the index folder
}

func newRegistry(t *testing.T) registry {
	root := t.TempDir()
	for _, d := range []string{"index", "image"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return registry{t, filepath.Join(root, "index")}
}

func digestOf(b []byte) string {
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// put writes the tag's index with one manifest per architecture, as the
// image is built: the Debian base "base-<arch>", the system packages
// "sys-<arch>" (both shared by the versions), then a layer of the version's
// own; it gives the first architecture's manifest address ("sha256:…").
func (r registry) put(tag, version string, archs ...string) string {
	return r.putSys(tag, version, "sys", archs...)
}

// putSys is put with another system layer, "<sys>-<arch>".
func (r registry) putSys(tag, version, sys string, archs ...string) string {
	var ms []map[string]any
	var first string
	for _, a := range archs {
		img, _ := json.Marshal(map[string]any{"layers": []map[string]any{
			{"digest": digestOf([]byte("base-" + a)), "size": 1000},
			{"digest": digestOf([]byte(sys + "-" + a)), "size": 800},
			{"digest": digestOf([]byte(version + a)), "size": 50},
		}})
		d := digestOf(img)
		if err := os.WriteFile(filepath.Join(r.dir, "..", "image", "sha256_"+strings.TrimPrefix(d, "sha256:")), img, 0o644); err != nil {
			r.t.Fatal(err)
		}
		ms = append(ms, map[string]any{"digest": d, "platform": map[string]string{"architecture": a, "os": "linux"}})
		if first == "" {
			first = d
		}
	}
	idx, _ := json.Marshal(map[string]any{"manifests": ms})
	for _, n := range []string{tag, "sha256_" + strings.TrimPrefix(digestOf(idx), "sha256:")} {
		if err := os.WriteFile(filepath.Join(r.dir, n), idx, 0o644); err != nil {
			r.t.Fatal(err)
		}
	}
	return first
}

func TestCountsImage(t *testing.T) {
	w := newWorld(t)
	reg := newRegistry(t)
	w.s.o.CountsImage = reg.dir
	v110 := reg.put("1.1.0", "1.1.0", "amd64", "arm64")
	v111 := reg.put("1.1.1", "1.1.1", "arm64", "amd64")
	reg.put("latest", "1.1.1", "arm64", "amd64")
	m := "/v2/protoflix/manifests/"
	blob := func(b string) string { return "/v2/protoflix/blobs/" + digestOf([]byte(b)) }
	mac := "docker/29.8.2 go/go1.26.8 git-commit/8af9fe3 kernel/7.2.12-orbstack-00394 os/linux arch/arm64"
	wsl := "docker/29.10.1 go/go1.27.4 kernel/6.18.58.1-microsoft-standard-WSL2 os/linux arch/amd64"
	sized := func(at time.Time, uri string, size int, ua string) string {
		var l map[string]any
		_ = json.Unmarshal([]byte(accessLog(at, "GET", uri, 200, ua)), &l)
		l["size"] = size
		b, _ := json.Marshal(l)
		return string(b) + "\n"
	}
	day2 := day1.Add(time.Minute)

	// What the log held on 2026-12-08 and 10: two first installations of
	// 1.1.0 (a Mac, a PC under WSL), then the Mac updating to 1.1.1: it does
	// not fetch the shared layers again, and checks the tag four more times.
	var lines string
	pull := func(at time.Time, manifest, arch, version, ua string, first bool) {
		lines += accessLog(at, "HEAD", m+"latest", 200, ua) + accessLog(at, "GET", m+"latest", 200, ua)
		lines += accessLog(at, "GET", m+digestOf([]byte("an index")), 200, ua) // the index: not counted
		lines += accessLog(at, "GET", m+manifest, 200, ua)
		if first {
			lines += sized(at, blob("base-"+arch), 1000, ua)
			lines += sized(at, blob("sys-"+arch), 800, ua)
		}
		lines += sized(at, blob(version+arch), 50, ua)
	}
	pull(day1, v110, "amd64", "1.1.0", wsl, true)
	_ = v110
	var mac110 string
	{
		// the Mac's arm64 manifest of 1.1.0
		b, _ := os.ReadFile(filepath.Join(reg.dir, "1.1.0"))
		var idx struct{ Manifests []struct{ Digest string } }
		_ = json.Unmarshal(b, &idx)
		mac110 = idx.Manifests[1].Digest
	}
	pull(day1, mac110, "arm64", "1.1.0", mac, true)
	pull(day2, v111, "arm64", "1.1.1", mac, false)
	for range 4 {
		lines += accessLog(day2, "HEAD", m+"latest", 200, mac) + accessLog(day2, "GET", m+"latest", 200, mac)
	}
	lines += sized(day2, blob("sys-amd64"), 400, wsl)   // a marker stopped on the way: not counted
	lines += sized(day2, blob("base-amd64"), 1000, wsl) // the Debian base alone: never a marker
	p := filepath.Join(t.TempDir(), "updates.log")
	appendFile(t, p, lines)
	w.s.o.CountsLogs = []string{p}
	if err := w.s.ReadCounts(t.Context()); err != nil {
		t.Fatal(err)
	}
	want := "2026-11-09 client docker Docker · Windows (WSL)=1; 2026-11-09 client docker Docker · macOS (OrbStack)=1; " +
		"2026-11-09 docker 1.1.0 amd64=1; 2026-11-09 docker 1.1.0 arm64=1; 2026-11-09 docker-new amd64=1; 2026-11-09 docker-new arm64=1; " +
		"2026-11-10 client docker Docker · macOS (OrbStack)=1; 2026-11-10 docker 1.1.1 arm64=1"
	if got := counted(t, w.s); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}

	// A version published after the files were read is found by reading again.
	v112 := reg.put("1.1.2", "1.1.2", "amd64")
	appendFile(t, p, accessLog(day2, "GET", m+v112, 200, wsl))
	if err := w.s.ReadCounts(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := counted(t, w.s); !strings.Contains(got, "docker 1.1.2 amd64=1") {
		t.Fatalf("a new version: %s", got)
	}

	// Without the folder, no image is counted.
	w.s.o.CountsImage = ""
	appendFile(t, p, accessLog(day2, "GET", m+v112, 200, wsl))
	if err := w.s.ReadCounts(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := counted(t, w.s); strings.Contains(got, "docker 1.1.2 amd64=2") {
		t.Fatalf("without the folder: %s", got)
	}
}

func TestClientFamily(t *testing.T) {
	for _, c := range []struct{ kind, ua, want string }{
		{KindDeb, "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/131.0", "Navigateur · Windows"},
		{KindDeb, "Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0", "Navigateur · Linux"},
		{KindAPK, "Mozilla/5.0 (Linux; Android 15; Pixel 9 Pro) AppleWebKit/537.36", "Navigateur · Android"},
		{KindArchive, "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)", "Navigateur · macOS"},
		{KindArchive, "Wget/1.21.4", "wget"},
		{KindDeb, "", "Sans agent"},
		{KindDocker, "docker/27.3.1 go/go1.22.7 kernel/6.10.14-linuxkit os/linux", "Docker Desktop"},
		{KindDocker, "docker/27.3.1 kernel/6.1.0-28-amd64 os/linux", "Docker · Linux"},
		{KindDocker, "containers/5.32.2 (github.com/containers/image)", "Podman et autres"},
		{KindDockerNew, "docker/27.3.1", ""},
		{KindInstall, "ProtoFlix/1.1.1", ""},
	} {
		if got := clientFamily(c.kind, c.ua); got != c.want {
			t.Errorf("%s %q: %q, want %q", c.kind, c.ua, got, c.want)
		}
	}
}

func TestImageMarkers(t *testing.T) {
	w := newWorld(t)
	reg := newRegistry(t)
	w.s.o.CountsImage = reg.dir
	reg.put("0.9.0", "0.9.0", "amd64")
	reg.put("1.10.0", "1.10.0", "amd64")
	reg.put("1.9.0", "1.9.0", "amd64")
	reg.putSys("2.0.0", "2.0.0", "sys2", "amd64") // new system packages: nothing shared but the base
	reg.putSys("2.0.1", "2.0.1", "sys2", "amd64")
	m := w.s.imageMap("")
	if got := strings.Join(m.undetermined, ","); got != "2.0.0 amd64" {
		t.Fatalf("undetermined: %q", got)
	}
	if b, ok := m.markers[digestOf([]byte("sys-amd64"))]; !ok || b.arch != "amd64" || b.size != 800 {
		t.Fatalf("the shared system layer: %+v %v", b, ok)
	}
	if _, ok := m.markers[digestOf([]byte("sys2-amd64"))]; !ok {
		t.Fatal("2.0.1 shares its system layer with 2.0.0: it is its marker")
	}
	if _, ok := m.markers[digestOf([]byte("base-amd64"))]; ok {
		t.Fatal("the Debian base as a marker")
	}
	for _, c := range [][2]string{{"1.9.0", "1.10.0"}, {"0.9.0", "1.0.0"}, {"1.2.0-rc1", "1.2.0"}, {"1.2.0", "1.2.1"}} {
		if !versionLess(c[0], c[1]) || versionLess(c[1], c[0]) {
			t.Errorf("%s before %s", c[0], c[1])
		}
	}
}
