package club

import (
	"bufio"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

/*
 * Compteurs anonymes de téléchargements et d'installations. Caddy écrit, pour
 * updates.protoflix.club et /fichiers/applications/, un journal JSON dont il a
 * retiré l'adresse, le port et les en-têtes (docs/operations/club.md). Le
 * service le lit chaque minute, depuis l'endroit où il s'était arrêté, et ne
 * garde qu'un nombre par jour (UTC), par sorte et par fichier ou version : ni
 * adresse, ni identifiant, ni agent utilisateur au-delà de la version de
 * ProtoFlix et d'une famille de client en grandes classes (clientFamily), ni
 * heure. Les lignes lues ne sont gardées nulle part. Une première installation
 * Docker se reconnaît à ce qu'elle demande (la couche de base de l'image, qu'une
 * machine qui avait déjà une version ne redemande pas), jamais en reconnaissant
 * la machine.
 */

// PermStats shows the counters.
const PermStats = "stats.view"

// The kinds counted.
const (
	KindDeb       = "deb"           // a .deb package, item "<version> <arch>"
	KindArchive   = "archive"       // a .tar.gz archive, item "<version> <arch>"
	KindDocker    = "docker"        // a pull of the image, item "<version> <arch>"
	KindDockerNew = "docker-new"    // a pull that fetched the base layer: a first installation, item: the arch
	KindAPK       = "apk"           // an Android application, item "<app> <version>"
	KindInstall   = "install-check" // a server asking for stable/latest.json, item: its version
	KindUpdate    = "update"        // a .deb or .tar.gz fetched by a ProtoFlix server updating itself, item "<version> <arch>"
	KindClient    = "client"        // the family of the client behind a download, item "<kind> <family>"
)

// CountKinds are the kinds, in the order of the page.
var CountKinds = []string{KindDeb, KindArchive, KindDocker, KindAPK, KindUpdate, KindInstall, KindDockerNew, KindClient}

const (
	countsEvery   = time.Minute
	countsMaxLine = 64 << 10 // a longer line is skipped: no request of ours makes one
	countsMaxDays = 365
)

type countsState struct {
	mu  sync.Mutex
	at  time.Time // the last reading without error
	err string    // the last error, "" when the last reading went well
}

// RunCounts reads the counting logs every minute until ctx ends. Without logs
// it does nothing: the counters are off.
func (s *Service) RunCounts(ctx context.Context) {
	if len(s.o.CountsLogs) == 0 {
		return
	}
	t := time.NewTicker(countsEvery)
	defer t.Stop()
	for {
		if err := s.ReadCounts(ctx); err != nil && ctx.Err() == nil {
			s.o.Log.WarnContext(ctx, "club: counts", slog.Any("error", err))
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// ReadCounts counts what the logs gained since the last reading.
func (s *Service) ReadCounts(ctx context.Context) error {
	var errs []error
	for _, p := range s.o.CountsLogs {
		if err := s.readCountsLog(ctx, p); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", p, err))
		}
	}
	err := errors.Join(errs...)
	s.counts.mu.Lock()
	defer s.counts.mu.Unlock()
	if err != nil {
		s.counts.err = err.Error()
	} else {
		s.counts.at, s.counts.err = s.o.Now(), ""
	}
	return err
}

type countKey struct{ day, kind, item string }

// readCountsLog reads one log from where it stopped. The file is known by a
// digest of its first line: when Caddy rolls it, the new file starts with
// another line, and the rest of the old one is read first if it is still
// beside it (roll_uncompressed). A last line not yet ended waits for the next
// reading.
func (s *Service) readCountsLog(ctx context.Context, p string) error {
	var head string
	var off int64
	err := s.db.Reader().QueryRowContext(ctx, `SELECT head, offset FROM counts_cursor WHERE path = ?`, p).Scan(&head, &off)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	f, err := os.Open(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil // nothing written yet
	}
	if err != nil {
		return err
	}
	defer f.Close()
	cur, err := firstLineDigest(f)
	if err != nil || cur == "" {
		return err
	}
	tally := map[countKey]int{}
	if head != "" && head != cur {
		if old := rotatedLog(p, head); old != "" {
			if err := countFile(old, off, tally, s.keepCount); err != nil {
				return err
			}
		}
		off = 0
	}
	if st, err := f.Stat(); err != nil {
		return err
	} else if st.Size() < off {
		off = 0 // truncated
	}
	n, err := countFrom(f, off, tally, s.keepCount)
	if err != nil {
		return err
	}
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		for k, c := range tally {
			if _, err := tx.ExecContext(ctx, `INSERT INTO download_daily (day, kind, item, count) VALUES (?, ?, ?, ?)
				ON CONFLICT (day, kind, item) DO UPDATE SET count = count + excluded.count`, k.day, k.kind, k.item, c); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO counts_cursor (path, head, offset, read_at) VALUES (?, ?, ?, ?)
			ON CONFLICT (path) DO UPDATE SET head = excluded.head, offset = excluded.offset, read_at = excluded.read_at`,
			p, cur, off+n, ms(s.o.Now()))
		return err
	})
}

// firstLineDigest is the digest of the file's first line, "" while it has none.
func firstLineDigest(f io.ReaderAt) (string, error) {
	r := bufio.NewReaderSize(io.NewSectionReader(f, 0, countsMaxLine), countsMaxLine)
	line, err := r.ReadSlice('\n')
	if err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, bufio.ErrBufferFull) {
			return "", nil
		}
		return "", err
	}
	sum := sha256.Sum256(line)
	return hex.EncodeToString(sum[:16]), nil
}

// rotatedLog finds the file Caddy rolled p into ("<name>-<time><ext>") whose
// first line has the digest head; "" if it is gone.
func rotatedLog(p, head string) string {
	ext := filepath.Ext(p)
	matches, _ := filepath.Glob(strings.TrimSuffix(p, ext) + "-*" + ext)
	for _, m := range matches {
		f, err := os.Open(m)
		if err != nil {
			continue
		}
		d, _ := firstLineDigest(f)
		f.Close()
		if d == head {
			return m
		}
	}
	return ""
}

func countFile(p string, off int64, tally map[countKey]int, keep func(*countKey, string, int64) bool) error {
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	if st, err := f.Stat(); err == nil && st.Size() < off {
		off = 0
	}
	_, err = countFrom(f, off, tally, keep)
	return err
}

// countFrom counts the ended lines from off, and says how many bytes it read.
// keep has the last word on a line classify counted (Service.keepCount).
func countFrom(f io.ReadSeeker, off int64, tally map[countKey]int, keep func(*countKey, string, int64) bool) (int64, error) {
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return 0, err
	}
	r := bufio.NewReaderSize(f, 64<<10)
	var n int64
	for {
		line, err := r.ReadBytes('\n')
		if errors.Is(err, io.EOF) {
			return n, nil // a line not ended yet is read next time
		}
		if err != nil {
			return n, err
		}
		n += int64(len(line))
		if len(line) > countsMaxLine {
			continue
		}
		if k, file, size, ua, ok := classifyLine(line); ok && keep(&k, file, size) {
			tally[k]++
			if f := clientFamily(k.kind, ua); f != "" {
				tally[countKey{k.day, KindClient, k.kind + " " + f}]++
			}
		}
	}
}

// accessLine is what the counters read from a line of Caddy's JSON access log.
type accessLine struct {
	TS     float64 `json:"ts"`
	Status int     `json:"status"`
	Size   int64   `json:"size"` // the bytes sent
	// UA: added by « log_append ua {http.request.header.User-Agent} », the
	// headers themselves being deleted.
	UA      string `json:"ua"`
	Request struct {
		Method  string              `json:"method"`
		URI     string              `json:"uri"`
		Headers map[string][]string `json:"headers"`
	} `json:"request"`
}

var (
	debName     = regexp.MustCompile(`^protoflix_([0-9][0-9A-Za-z.+~-]{0,40})_([a-z0-9]{1,16})\.deb$`)
	archiveName = regexp.MustCompile(`^protoflix-([0-9][0-9A-Za-z.+~-]{0,40})-linux-([a-z0-9]{1,16})\.tar\.gz$`)
	apkName     = regexp.MustCompile(`^ProtoFlix-([a-z]{1,16})-([0-9][0-9A-Za-z.+-]{0,40})\.apk$`)
	dockerTag   = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,63}$`)
	sha256Hex   = regexp.MustCompile(`^[0-9a-f]{64}$`)
	pfVersion   = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.+~-]{0,31}$`)
)

// classify says what a line counts for, if anything: a successful download of
// one of our files, a pull of the image by its tag, or a server's daily check.
func classify(b []byte) (countKey, bool) {
	k, _, _, _, ok := classifyLine(b)
	return k, ok
}

// classifyLine is classify, and for a file download its address and the
// bytes sent, for the check that the whole file left (wholeFile), and the
// user agent, read for its family only (clientFamily) and not kept.
func classifyLine(b []byte) (k countKey, file string, size int64, ua string, ok bool) {
	var l accessLine
	if json.Unmarshal(b, &l) != nil || l.TS <= 0 {
		return countKey{}, "", 0, "", false
	}
	sec, frac := int64(l.TS), l.TS-float64(int64(l.TS))
	day := time.Unix(sec, int64(frac*1e9)).UTC().Format(time.DateOnly)
	p, _, _ := strings.Cut(l.Request.URI, "?")
	if u, err := url.PathUnescape(p); err == nil {
		p = u
	}
	if strings.Contains(p, "..") {
		return countKey{}, "", 0, "", false
	}
	ok2xx := l.Status >= 200 && l.Status < 300
	get := l.Request.Method == http.MethodGet
	ua = l.UA
	if ua == "" && len(l.Request.Headers["User-Agent"]) > 0 {
		ua = l.Request.Headers["User-Agent"][0]
	}
	key := func(kind, item string) (countKey, string, int64, string, bool) {
		return countKey{day, kind, item}, "", 0, ua, true
	}
	fileKey := func(kind, item string) (countKey, string, int64, string, bool) {
		return countKey{day, kind, item}, p, l.Size, ua, true
	}
	// A server with updates on asks for the manifest once a day
	// (internal/updates), as « ProtoFlix/<version> ». Anyone else reading it,
	// curl during a release, a browser, a robot, is not a server: not counted.
	if p == "/stable/latest.json" {
		if !get || !(ok2xx || l.Status == http.StatusNotModified) {
			return countKey{}, "", 0, "", false
		}
		v, found := serverVersion(ua)
		if !found || devBuild(v) {
			return countKey{}, "", 0, "", false
		}
		return key(KindInstall, v)
	}
	// The image: Docker reads the tag by HEAD then GET on every pull, and on
	// every « compose pull » or « up » that only checks it (18 such reads from
	// two machines made 3 downloads, 2026-12-10): the tag is not counted. A
	// pull that downloads reads, by digest, the index then its machine's
	// manifest: that manifest is the download, counted under its version and
	// architecture (imageMap). Then the layers it does not have yet: the base
	// layer, shared by the versions, only on a first installation. Only a
	// container client pulls: curl reading a manifest is a check.
	if ref, found := strings.CutPrefix(p, "/v2/protoflix/manifests/"); found {
		d, isDigest := strings.CutPrefix(ref, "sha256:")
		if !get || !ok2xx || !isDigest || !sha256Hex.MatchString(d) || !containerClient(ua) {
			return countKey{}, "", 0, "", false
		}
		return key(KindDocker, ref)
	}
	if ref, found := strings.CutPrefix(p, "/v2/protoflix/blobs/"); found {
		d, isDigest := strings.CutPrefix(ref, "sha256:")
		if !get || l.Status != http.StatusOK || !isDigest || !sha256Hex.MatchString(d) || !containerClient(ua) {
			return countKey{}, "", 0, "", false
		}
		return countKey{day, KindDockerNew, ref}, "", l.Size, ua, true
	}
	// Files: a whole GET (200), once per request. HEAD is not a download, and a
	// 206 is a piece of one (a resumed or parallel download, a reader's probe):
	// counting pieces counted one download several times, or a 100-byte probe
	// as a download. The project's own checks say who they are and are left out,
	// and so are the robots that say so (a crawler fetches every link it finds).
	// A request without a user agent is a script: every browser, wget, apt
	// and ProtoFlix itself send one (until 2026-12-07 the site's log did not
	// keep it, and the APKs counted then were our checks and ClaudeBot).
	if !get || l.Status != http.StatusOK || ua == "" || ownCheck(ua) || robot(ua) {
		return countKey{}, "", 0, "", false
	}
	// A ProtoFlix server fetching a package is updating itself: an update, not
	// a person downloading. A development build (« 1.2.0-dev.143 ») is one of
	// the project's own servers: on 2026-12-10 its tests of the self-update
	// made all 7 « downloads » of the 1.2.0 .deb.
	deb, archive := KindDeb, KindArchive
	if v, found := serverVersion(ua); found {
		if devBuild(v) {
			return countKey{}, "", 0, "", false
		}
		deb, archive = KindUpdate, KindUpdate
	}
	base := path.Base(p)
	switch {
	case strings.HasPrefix(p, "/stable/"):
		if m := debName.FindStringSubmatch(base); m != nil {
			return fileKey(deb, m[1]+" "+m[2])
		}
		if m := archiveName.FindStringSubmatch(base); m != nil {
			return fileKey(archive, m[1]+" "+m[2])
		}
	case strings.HasPrefix(p, "/fichiers/applications/"):
		if m := apkName.FindStringSubmatch(base); m != nil {
			return fileKey(KindAPK, m[1]+" "+m[2])
		}
	}
	return countKey{}, "", 0, "", false
}

// serverVersion is the version a ProtoFlix server gives in its user agent
// (« ProtoFlix/1.2.0 »), and whether it is one.
func serverVersion(ua string) (string, bool) {
	v, found := strings.CutPrefix(ua, "ProtoFlix/")
	v, _, _ = strings.Cut(v, " ")
	return v, found && pfVersion.MatchString(v)
}

// devBuild says whether a version is a build from the repository and not a
// release: the benches and the team's servers (deploy/bench: « 1.2.0-dev »,
// « 1.2.0-dev.143 »), and a build from changed sources (« -dirty »). Nobody
// else runs one; a release never carries them.
func devBuild(v string) bool {
	v = strings.ToLower(v)
	return strings.Contains(v, "-dev") || strings.Contains(v, "dirty")
}

// containerClient says whether a user agent is one of the clients that pull
// images: Docker and Moby, containerd (and nerdctl), BuildKit, and Podman,
// Skopeo or CRI-O through containers/image.
func containerClient(ua string) bool {
	ua = strings.ToLower(ua)
	for _, p := range []string{"docker/", "moby/", "containerd/", "buildkit/", "containers/", "podman/", "skopeo/", "cri-o/"} {
		if strings.HasPrefix(ua, p) {
			return true
		}
	}
	return false
}

// robot says whether a user agent says it is a robot: crawlers (ClaudeBot, GoogleOther,
// Googlebot, bingbot…), link and uptime monitors, preview fetchers, and curl:
// every check of a release by the project uses it (a person installing reads
// the guide in a browser, or uses wget).
func robot(ua string) bool {
	ua = strings.ToLower(ua)
	for _, w := range []string{"bot", "crawl", "spider", "slurp", "monitor", "preview", "headless", "facebookexternalhit", "googleother", "google-extended", "apis-google", "mediapartners-google", "feedfetcher", "meta-externalagent", "chatgpt-user", "perplexity-user", "python-requests", "go-http-client", "scrapy", "curl/"} {
		if strings.Contains(ua, w) {
			return true
		}
	}
	return false
}

// keepCount has the last word on a counted line: a file download counts when
// the whole file left (wholeFile); an image manifest when it is one of our
// versions' (« 1.1.1 arm64 »), a layer when it is a version's marker sent
// whole (its architecture), from the registry's files (imageMap).
func (s *Service) keepCount(k *countKey, file string, size int64) bool {
	switch k.kind {
	case KindDocker:
		m := s.imageMap(k.item)
		item, ok := m.manifests[k.item]
		k.item = item
		return ok
	case KindDockerNew:
		m := s.imageMap(k.item)
		b, ok := m.markers[k.item]
		k.item = b.arch
		return ok && size >= b.size
	}
	return file == "" || s.wholeFile(file, size)
}

// images is what the registry's files say: each machine's manifest by its
// digest ("sha256:…" → "<version> <arch>"), the marker layer of each version
// and architecture, and the ones that have none (Undetermined).
type images struct {
	manifests    map[string]string
	markers      map[string]marker
	undetermined []string // "<version> <arch>"
}

type marker struct {
	arch string
	size int64
}

// imageMap reads the registry's folder of index manifests (CountsImage), one
// file per tag, and the machines' manifests beside it (../image/sha256_<hex>).
// A version's tag wins over « latest ». It is read again when a digest is not
// known (a version published since). Without the folder, nothing is known: no
// image is counted.
//
// A first installation is told from an update by what it downloads. A machine
// updating from an earlier version already has the layers the versions share,
// and does not fetch them again; a first installation fetches them all. The
// marker of a version is, among its layers, the one it shares with the most
// earlier versions, never the first (the Debian base, that a machine may hold
// from another image: a first installation would not fetch it). The first
// version's marker is its second layer. A version that shares no layer but the
// base with the ones before it has no marker: its first installations and its
// updates download the same, and are not told apart (undetermined).
func (s *Service) imageMap(digest string) images {
	s.images.mu.Lock()
	defer s.images.mu.Unlock()
	if s.o.CountsImage == "" {
		return images{}
	}
	if _, ok := s.images.m.manifests[digest]; ok {
		return s.images.m
	}
	if _, ok := s.images.m.markers[digest]; ok {
		return s.images.m
	}
	es, err := os.ReadDir(s.o.CountsImage)
	if err != nil {
		return s.images.m
	}
	type layer struct {
		Digest string `json:"digest"`
		Size   int64  `json:"size"`
	}
	type build struct {
		version, arch string
		layers        []layer
	}
	m := images{manifests: map[string]string{}, markers: map[string]marker{}}
	var builds []build
	imageDir := filepath.Join(filepath.Dir(s.o.CountsImage), "image")
	for _, latest := range []bool{true, false} { // « latest » first, the versions over it
		for _, e := range es {
			n := e.Name()
			if !e.Type().IsRegular() || strings.HasPrefix(n, "sha256") || !dockerTag.MatchString(n) || (n == "latest") != latest {
				continue
			}
			var index struct {
				Manifests []struct {
					Digest   string `json:"digest"`
					Platform struct {
						Architecture string `json:"architecture"`
						Variant      string `json:"variant"`
					} `json:"platform"`
				} `json:"manifests"`
			}
			b, err := os.ReadFile(filepath.Join(s.o.CountsImage, n))
			if err != nil || json.Unmarshal(b, &index) != nil {
				continue
			}
			for _, pm := range index.Manifests {
				d, ok := strings.CutPrefix(pm.Digest, "sha256:")
				arch := pm.Platform.Architecture + pm.Platform.Variant
				if !ok || !sha256Hex.MatchString(d) || !dockerTag.MatchString(arch) {
					continue
				}
				m.manifests[pm.Digest] = n + " " + arch
				var image struct {
					Layers []layer `json:"layers"`
				}
				if !latest {
					if b, err := os.ReadFile(filepath.Join(imageDir, "sha256_"+d)); err == nil && json.Unmarshal(b, &image) == nil {
						builds = append(builds, build{n, arch, image.Layers})
					}
				}
			}
		}
	}
	sort.SliceStable(builds, func(i, j int) bool { return versionLess(builds[i].version, builds[j].version) })
	for i, b := range builds {
		if len(b.layers) < 2 {
			continue
		}
		best, shared := b.layers[1], -1
		earlier := 0
		for _, e := range builds[:i] {
			if e.arch == b.arch {
				earlier++
			}
		}
		if earlier > 0 {
			for _, l := range b.layers[1:] {
				n := 0
				for _, e := range builds[:i] {
					if e.arch != b.arch {
						continue
					}
					for _, el := range e.layers {
						if el.Digest == l.Digest {
							n++
							break
						}
					}
				}
				if n > shared {
					best, shared = l, n
				}
			}
			if shared == 0 {
				m.undetermined = append(m.undetermined, b.version+" "+b.arch)
				continue
			}
		}
		m.markers[best.Digest] = marker{b.arch, best.Size}
	}
	s.images.m = m
	return m
}

// versionLess orders versions by their numbers (« 1.10.0 » after « 1.9.2 »),
// a pre-release before its release.
func versionLess(a, b string) bool {
	pa, pb := strings.FieldsFunc(a, func(r rune) bool { return r == '.' || r == '-' || r == '+' }), strings.FieldsFunc(b, func(r rune) bool { return r == '.' || r == '-' || r == '+' })
	for i := 0; i < len(pa) && i < len(pb); i++ {
		na, ea := strconv.Atoi(pa[i])
		nb, eb := strconv.Atoi(pb[i])
		switch {
		case ea == nil && eb == nil && na != nb:
			return na < nb
		case ea == nil && eb != nil:
			return false
		case ea != nil && eb == nil:
			return true
		case ea != nil && eb != nil && pa[i] != pb[i]:
			return pa[i] < pb[i]
		}
	}
	if strings.Contains(a, "-") != strings.Contains(b, "-") {
		return strings.Contains(a, "-")
	}
	return len(pa) < len(pb)
}

// clientFamily names, in broad classes, the client behind a download: never
// the user agent itself, only what tells the team where ProtoFlix goes
// (« Navigateur · Windows », « Docker · macOS (OrbStack) », « wget »). The
// checks and the first-installation layers have none.
func clientFamily(kind, ua string) string {
	l := strings.ToLower(ua)
	switch kind {
	case KindDocker:
		switch {
		case strings.HasPrefix(l, "docker/"), strings.HasPrefix(l, "moby/"):
			switch {
			case strings.Contains(l, "orbstack"):
				return "Docker · macOS (OrbStack)"
			case strings.Contains(l, "linuxkit"):
				return "Docker Desktop"
			case strings.Contains(l, "microsoft"), strings.Contains(l, "wsl"):
				return "Docker · Windows (WSL)"
			}
			return "Docker · Linux"
		case strings.HasPrefix(l, "containers/"), strings.HasPrefix(l, "podman/"), strings.HasPrefix(l, "skopeo/"), strings.HasPrefix(l, "cri-o/"):
			return "Podman et autres"
		case strings.HasPrefix(l, "containerd/"):
			return "containerd"
		case strings.HasPrefix(l, "buildkit/"):
			return "BuildKit"
		}
		return "Autre client"
	case KindDeb, KindArchive, KindAPK:
		switch {
		case l == "":
			return "Sans agent"
		case strings.HasPrefix(l, "wget/"):
			return "wget"
		case strings.HasPrefix(l, "debian apt-http"), strings.HasPrefix(l, "apt"):
			return "apt"
		case strings.HasPrefix(l, "mozilla/"):
			for _, o := range []struct{ in, name string }{
				{"android", "Android"}, {"iphone", "iOS"}, {"ipad", "iOS"}, {"windows", "Windows"},
				{"mac os x", "macOS"}, {"cros", "ChromeOS"}, {"linux", "Linux"},
			} {
				if strings.Contains(l, o.in) {
					return "Navigateur · " + o.name
				}
			}
			return "Navigateur · autre système"
		}
		return "Autre client"
	}
	return ""
}

// wholeFile says whether a download sent the whole file: its bytes sent are
// the file's size on disk. A download stopped on the way (a robot that reads
// the first megabyte, a person who gave up) does not count. Without the
// folders (CountsFiles), or for a file no longer there, the download counts.
func (s *Service) wholeFile(at string, sent int64) bool {
	for prefix, dir := range s.o.CountsFiles {
		rest, ok := strings.CutPrefix(at, prefix)
		if !ok || rest == "" || strings.Contains(rest, "..") {
			continue
		}
		st, err := os.Stat(filepath.Join(dir, filepath.FromSlash(rest)))
		if err != nil || !st.Mode().IsRegular() {
			return true
		}
		return sent >= st.Size()
	}
	return true
}

// ownCheck says whether a request comes from one of the project's own checks
// (the site's link check, a release check): they name themselves
// « protoflix-…-check » in their user agent.
func ownCheck(ua string) bool {
	ua = strings.ToLower(ua)
	return strings.Contains(ua, "protoflix-") && strings.Contains(ua, "-check")
}

// ----- what the team sees -----

// StatItem is a count of one kind and item.
type StatItem struct {
	Kind  string `json:"kind"`
	Item  string `json:"item"`
	Count int    `json:"count"`
}

// KindTotals are a kind's counts over the last 7, 30 and 90 days.
type KindTotals struct {
	Kind string `json:"kind"`
	D7   int    `json:"d7"`
	D30  int    `json:"d30"`
	D90  int    `json:"d90"`
}

// DownloadStats is the page of the counters.
type DownloadStats struct {
	// Enabled: the service reads counting logs (PFCLUB_COUNTS_LOG).
	Enabled bool `json:"enabled"`
	// ReadAt: the last reading without error; Problem: the last error.
	ReadAt  *time.Time `json:"read_at"`
	Problem string     `json:"problem,omitempty"`
	// Since: the first day counted, "" before any.
	Since string `json:"since"`
	// Days, ending today (UTC), and each kind's count per day.
	Days   []string         `json:"days"`
	Series map[string][]int `json:"series"`
	// Items: each kind and item over those days, the most counted first.
	Items []StatItem `json:"items"`
	// DockerUndetermined: the image versions (« 1.2.0 amd64 ») whose first
	// installations and updates cannot be told apart (imageMap).
	DockerUndetermined []string     `json:"docker_undetermined"`
	Kinds              []KindTotals `json:"kinds"`
	// Installs: the servers that checked for an update on the last full day.
	Installs struct {
		Day       string     `json:"day"`
		Total     int        `json:"total"`
		ByVersion []StatItem `json:"by_version"`
	} `json:"installs"`
}

// DownloadStats gives the counters of the last days (1 to 365).
func (s *Service) DownloadStats(ctx context.Context, days int) (*DownloadStats, error) {
	if days < 1 || days > countsMaxDays {
		return nil, Refuse(400, "bad_request", "La période va de 1 à %d jours.", countsMaxDays)
	}
	today := s.o.Now().UTC()
	dayOf := func(back int) string { return today.AddDate(0, 0, -back).Format(time.DateOnly) }
	out := &DownloadStats{Enabled: len(s.o.CountsLogs) > 0, Series: map[string][]int{}, Items: []StatItem{}, Kinds: []KindTotals{}}
	out.DockerUndetermined = append([]string{}, s.imageMap("").undetermined...)
	s.counts.mu.Lock()
	if !s.counts.at.IsZero() {
		at := s.counts.at
		out.ReadAt = &at
	}
	out.Problem = s.counts.err
	s.counts.mu.Unlock()

	var since sql.NullString
	if err := s.db.Reader().QueryRowContext(ctx, `SELECT min(day) FROM download_daily`).Scan(&since); err != nil {
		return nil, err
	}
	out.Since = since.String

	from := dayOf(days - 1)
	index := map[string]int{}
	for i := days - 1; i >= 0; i-- {
		index[dayOf(i)] = len(out.Days)
		out.Days = append(out.Days, dayOf(i))
	}
	for _, k := range CountKinds {
		out.Series[k] = make([]int, days)
	}
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT day, kind, sum(count) FROM download_daily WHERE day >= ? GROUP BY day, kind`, from)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var day, kind string
		var n int
		if err := rows.Scan(&day, &kind, &n); err != nil {
			rows.Close()
			return nil, err
		}
		if i, ok := index[day]; ok && out.Series[kind] != nil {
			out.Series[kind][i] = n
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if out.Items, err = s.statItems(ctx, `SELECT kind, item, sum(count) FROM download_daily WHERE day >= ?
		GROUP BY kind, item ORDER BY sum(count) DESC, kind, item`, from); err != nil {
		return nil, err
	}

	for _, k := range CountKinds {
		t := KindTotals{Kind: k}
		if err := s.db.Reader().QueryRowContext(ctx, `SELECT
			coalesce(sum(CASE WHEN day >= ? THEN count END), 0),
			coalesce(sum(CASE WHEN day >= ? THEN count END), 0),
			coalesce(sum(count), 0)
			FROM download_daily WHERE kind = ? AND day >= ?`, dayOf(6), dayOf(29), k, dayOf(89)).Scan(&t.D7, &t.D30, &t.D90); err != nil {
			return nil, err
		}
		out.Kinds = append(out.Kinds, t)
	}

	out.Installs.Day = dayOf(1)
	if out.Installs.ByVersion, err = s.statItems(ctx, `SELECT kind, item, count FROM download_daily WHERE kind = ? AND day = ?
		ORDER BY count DESC, item`, KindInstall, out.Installs.Day); err != nil {
		return nil, err
	}
	for _, v := range out.Installs.ByVersion {
		out.Installs.Total += v.Count
	}
	return out, nil
}

func (s *Service) statItems(ctx context.Context, q string, args ...any) ([]StatItem, error) {
	rows, err := s.db.Reader().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StatItem{}
	for rows.Next() {
		var it StatItem
		if err := rows.Scan(&it.Kind, &it.Item, &it.Count); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func (h *Handler) downloadStats(w http.ResponseWriter, r *http.Request, who *Who) {
	days := 30
	if v := r.URL.Query().Get("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			h.Fail(w, Refuse(400, "bad_request", "La période est un nombre de jours."))
			return
		}
		days = n
	}
	st, err := h.S.DownloadStats(r.Context(), days)
	if err != nil {
		h.Fail(w, err)
		return
	}
	JSON(w, http.StatusOK, st)
}
