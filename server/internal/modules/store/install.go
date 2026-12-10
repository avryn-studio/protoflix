package store

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"protoflix/server/internal/modules"
	"protoflix/server/internal/modules/external"
	"protoflix/server/internal/modules/repo"
	"protoflix/server/internal/storage"
)

const (
	docTimeout     = time.Minute
	archiveTimeout = 30 * time.Minute
	// What keeping a copy of a module's data may cost.
	maxDataCopy      = 8 << 30
	minFreeAfterCopy = 256 << 20
)

// Offer is a module that can be installed, as shown to the administrator.
type Offer struct {
	Source      string `json:"source"`
	SourceName  string `json:"source_name"`
	Official    bool   `json:"official"`
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Category    string `json:"category"`
	Version     string `json:"version"`
	Sequence    uint64 `json:"sequence"`
	Size        int64  `json:"size"`
	Network     []Use  `json:"network"`
	// What a described module does besides the network: it keeps data, it runs
	// by itself every TimerMin minutes at the most often.
	Storage  bool `json:"storage"`
	TimerMin int  `json:"timer_min,omitempty"`
	// Roles are the server's requests a described module answers ("search").
	Roles []string `json:"roles,omitempty"`
	// Surfaces say where the module shows itself and to whom: a form shown to everyone can ask anything,
	// so the administrator sees it before agreeing (audit V1, 5.2).
	Surfaces           []SurfaceUse `json:"surfaces"`
	CapabilitiesDigest string       `json:"capabilities_digest"`
	Added              []string     `json:"added_capabilities"`
	// InstalledVersion is what runs now; Update says this offer is newer.
	InstalledVersion string `json:"installed_version,omitempty"`
	Update           bool   `json:"update"`
	// Token names a file waiting to be installed.
	Token string `json:"token,omitempty"`
}

// SurfaceUse is one place a module takes in the clients.
type SurfaceUse struct {
	Name      string `json:"name"`
	Placement string `json:"placement"`
	Audience  string `json:"audience"`
}

func surfaceUses(d external.Definition) []SurfaceUse {
	out := make([]SurfaceUse, 0, len(d.Surfaces))
	for _, s := range d.Surfaces {
		out = append(out, SurfaceUse{s.Name, s.Placement, s.Audience})
	}
	return out
}

// Use is one thing a module may reach.
type Use struct {
	Host string `json:"host,omitempty"`
	Raw  bool   `json:"raw,omitempty"`
	Why  string `json:"why"`
	// Receives is what may be sent there: "viewing", "secret:<key>".
	Receives []string `json:"receives,omitempty"`
}

type offerItem struct {
	def        external.Definition
	seq        uint64
	size       int64
	sha, tree  string
	releaseDoc []byte
	rootDoc    []byte
}

type offerSet struct {
	items []offerItem
	err   string
}

type sourceInfo struct {
	id, name, url, key string
	anchor             ed25519.PublicKey
}

// SourceView is a source as shown to the administrator.
type SourceView struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	URL       string `json:"url"`
	PublicKey string `json:"public_key,omitempty"`
	Official  bool   `json:"official"`
	Error     string `json:"error,omitempty"`
}

// Overview is the state of the store.
type Overview struct {
	Confinement Confinement  `json:"confinement"`
	Sources     []SourceView `json:"sources"`
	Offers      []Offer      `json:"offers"`
	CheckedAt   *time.Time   `json:"checked_at"`
}

func (s *Store) sources() []sourceInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []sourceInfo
	if len(s.o.OfficialKey) > 0 && s.o.OfficialURL != "" {
		out = append(out, sourceInfo{id: OfficialID, name: "ProtoFlix", url: s.o.OfficialURL, anchor: s.o.OfficialKey})
	}
	for _, src := range s.st.Sources {
		if k, err := repo.ParseKey(src.PublicKey); err == nil {
			out = append(out, sourceInfo{id: src.ID, name: src.Name, url: src.URL, key: src.PublicKey, anchor: k})
		}
	}
	return out
}

// Overview answers from what is already known: it calls no one.
func (s *Store) Overview() Overview {
	srcs := s.sources()
	s.mu.Lock()
	defer s.mu.Unlock()
	o := Overview{Confinement: confinement(), Sources: []SourceView{}, Offers: []Offer{}}
	if !s.checked.IsZero() {
		at := s.checked
		o.CheckedAt = &at
	}
	for _, src := range srcs {
		set := s.offers[src.id]
		o.Sources = append(o.Sources, SourceView{ID: src.id, Name: src.name, URL: src.url, PublicKey: src.key, Official: src.id == OfficialID, Error: set.err})
		for _, it := range set.items {
			o.Offers = append(o.Offers, s.offerOf(src.id, src.name, it))
		}
	}
	return o
}

// offerOf describes a module against what is installed. s.mu is held.
func (s *Store) offerOf(sourceID, sourceName string, it offerItem) Offer {
	d := it.def
	o := Offer{Source: sourceID, SourceName: sourceName, Official: sourceID == OfficialID, ID: d.ID, Name: d.Name, Description: d.Description,
		Category: d.Category, Version: d.Version, Sequence: it.seq, Size: it.size, Network: uses(d), Storage: d.Capabilities.Storage, TimerMin: d.Capabilities.TimerMin, Roles: d.Roles, Surfaces: surfaceUses(d), CapabilitiesDigest: capabilityDigest(d), Added: []string{}}
	if in := s.st.Install[d.ID]; in != nil {
		o.InstalledVersion = in.Current.Text
		o.Update = in.Source == sourceID && it.seq > in.Current.Sequence
		if cur, err := readDefinition(filepath.Join(s.moduleDir(d.ID), in.Current.Dir)); err == nil {
			o.Added = addedCapabilities(cur, d)
		}
	}
	return o
}

func uses(d external.Definition) []Use {
	out := []Use{}
	for _, u := range d.Capabilities.NetworkHosts {
		out = append(out, Use{Host: u.Host, Why: u.Why, Receives: u.Receives})
	}
	if raw := d.Capabilities.NetworkRaw; raw != nil {
		out = append(out, Use{Raw: true, Why: raw.Why})
	}
	if c := d.Capabilities.NetworkConfigured; c != nil {
		out = append(out, Use{Host: external.ConfiguredHost, Why: c.Why, Receives: c.Receives})
	}
	if pub := d.Capabilities.NetworkPublic; pub != nil {
		out = append(out, Use{Host: external.PublicHost, Why: pub.Why, Receives: pub.Receives})
	}
	return out
}

// addedCapabilities names what the new version may do that the current one could
// not.
func addedCapabilities(cur, next external.Definition) []string {
	out := []string{}
	curHosts := make([]string, len(cur.Capabilities.NetworkHosts))
	for i, u := range cur.Capabilities.NetworkHosts {
		curHosts[i] = u.Host
	}
	// Direct sockets reached every host: named hosts, or a suffix, are less.
	for _, u := range next.Capabilities.NetworkHosts {
		if cur.Capabilities.NetworkRaw == nil && !external.Covers(curHosts, u.Host) {
			out = append(out, u.Host)
		}
	}
	if next.Capabilities.NetworkRaw != nil && cur.Capabilities.NetworkRaw == nil {
		out = append(out, "network.raw")
	}
	// A setting of another name would point the new version elsewhere than where
	// the administrator agreed.
	if c := next.Capabilities.NetworkConfigured; c != nil && (cur.Capabilities.NetworkConfigured == nil || cur.Capabilities.NetworkConfigured.Setting != c.Setting) {
		out = append(out, "network.configured")
	}
	// What a host receives, kept data, a timer, or a shorter one: asked again.
	for _, u := range next.Capabilities.NetworkHosts {
		i := slices.IndexFunc(cur.Capabilities.NetworkHosts, func(o modules.Use) bool { return o.Host == u.Host })
		for _, r := range u.Receives {
			if i >= 0 && !slices.Contains(cur.Capabilities.NetworkHosts[i].Receives, r) {
				out = append(out, u.Host+" ← "+r)
			}
		}
	}
	if c, o := next.Capabilities.NetworkConfigured, cur.Capabilities.NetworkConfigured; c != nil && o != nil && o.Setting == c.Setting {
		for _, r := range c.Receives {
			if !slices.Contains(o.Receives, r) {
				out = append(out, "network.configured ← "+r)
			}
		}
	}
	for _, r := range next.Roles {
		if !slices.Contains(cur.Roles, r) {
			out = append(out, "role:"+r)
		}
	}
	if next.Capabilities.NetworkPublic != nil && cur.Capabilities.NetworkPublic == nil {
		out = append(out, "network.public")
	}
	// What the public Internet receives, as for a named host (audit V1, 5.1).
	if n, c := next.Capabilities.NetworkPublic, cur.Capabilities.NetworkPublic; n != nil && c != nil {
		for _, r := range n.Receives {
			if !slices.Contains(c.Receives, r) {
				out = append(out, "network.public ← "+r)
			}
		}
	}
	// A place in the clients is a capability too: a form shown to every account can ask anything of
	// it. A new surface, or one moved or shown to more people, is asked again (audit V1, 5.2).
	for _, s := range next.Surfaces {
		i := slices.IndexFunc(cur.Surfaces, func(o external.SurfaceDef) bool { return o.Name == s.Name })
		switch {
		case i < 0:
			out = append(out, "surface:"+s.Name)
		case cur.Surfaces[i].Placement != s.Placement || cur.Surfaces[i].Audience != s.Audience:
			out = append(out, "surface:"+s.Name+" ← "+s.Placement+"/"+s.Audience)
		}
	}
	if next.Capabilities.Storage && !cur.Capabilities.Storage {
		out = append(out, "storage")
	}
	if t := next.Capabilities.TimerMin; t > 0 && (cur.Capabilities.TimerMin == 0 || t < cur.Capabilities.TimerMin) {
		out = append(out, "timer")
	}
	return out
}

// Check reads every source. This is the only thing that asks a repository what
// exists, and it follows an administrator's request.
func (s *Store) Check(ctx context.Context) (Overview, error) {
	// With every other operation out of the way: what a repository proves only
	// ever moves forward, one reader at a time.
	done, err := s.tryOp()
	if err != nil {
		return Overview{}, err
	}
	defer done()
	for _, src := range s.sources() {
		set, err := s.readSource(ctx, src)
		if err != nil {
			s.o.Log.WarnContext(ctx, "modules: repository", slog.String("source", src.id), slog.Any("error", err))
			set = offerSet{err: err.Error()}
		}
		s.mu.Lock()
		s.offers[src.id] = set
		s.mu.Unlock()
		// Even if the index failed: a root may have revoked a key.
		s.enforceRevocations(ctx, src.id)
	}
	s.mu.Lock()
	s.checked = s.o.Now().UTC()
	s.mu.Unlock()
	o := s.Overview()
	s.logCheck(ctx, o)
	return o, nil
}

// logCheck says each search in one line: where it looked, and the newer versions
// of installed modules it found, or that there is nothing new. A source that
// failed has already said why.
func (s *Store) logCheck(ctx context.Context, o Overview) {
	ids := make([]string, 0, len(o.Sources))
	for _, src := range o.Sources {
		ids = append(ids, src.URL)
	}
	var found []string
	for _, x := range o.Offers {
		if x.Update {
			found = append(found, x.ID+" "+x.InstalledVersion+" → "+x.Version)
		}
	}
	if len(found) == 0 {
		s.o.Log.InfoContext(ctx, "modules: checked, nothing new", slog.Any("sources", ids))
		return
	}
	s.o.Log.InfoContext(ctx, "modules: checked, updates found", slog.Any("sources", ids), slog.Any("updates", found))
}

// enforceRevocations stops what a revoked key signed, at once: a hostile module
// would otherwise run until it crashes, and it need not. It shows as unavailable.
func (s *Store) enforceRevocations(ctx context.Context, source string) {
	type stop struct {
		in *install
		m  modules.Module
	}
	var stops []stop
	s.mu.Lock()
	for _, in := range s.st.Install {
		if in.Source != source || in.Source == UnsignedID {
			continue
		}
		if _, err := s.signedTree(in, in.Current); errors.Is(err, repo.ErrRevoked) {
			if _, running := s.running[in.ID]; !running {
				continue // already stopped
			}
			s.addEvent("module.revoked", in, nil)
			stops = append(stops, stop{in, s.wrap(in, &broken{in: in, why: "la clé qui a signé cette version a été révoquée"})})
		}
	}
	if len(stops) > 0 {
		if err := s.saveState(); err != nil {
			s.o.Log.ErrorContext(ctx, "modules: saving state", slog.Any("error", err))
		}
	}
	s.mu.Unlock()
	for _, st := range stops {
		s.o.Log.WarnContext(ctx, "modules: stopped, its key is revoked", slog.String("module", st.in.ID))
		s.closeRunning(st.in.ID)
		if s.catalog != nil {
			if err := s.catalog.Swap(ctx, st.m); err != nil {
				s.o.Log.DebugContext(ctx, "modules: revoked", slog.String("module", st.in.ID), slog.Any("error", err))
			}
		}
	}
}

// seqFloor is the lowest version still acceptable. s.mu is held.
func (s *Store) seqFloor(source, id string) uint64 {
	k := source + "/" + id
	if !slices.Contains(s.st.Revoked[source], s.st.SeqKey[k]) {
		return s.st.Seqs[k]
	}
	// Set by a key now known as stolen: the floor is what the other keys signed (audit V1,
	// 5.4). Before, it fell to zero, and any old version signed by a trusted key came back.
	var floor uint64
	for key, seq := range s.st.SeqsByKey[k] {
		if seq > floor && !slices.Contains(s.st.Revoked[source], key) {
			floor = seq
		}
	}
	return floor
}

// raiseSeq remembers a version seen. s.mu is held.
func (s *Store) raiseSeq(source, id string, seq uint64, releaseDoc []byte) {
	k := source + "/" + id
	signer := repo.SignerOf(releaseDoc)
	if signer != "" {
		if s.st.SeqsByKey[k] == nil {
			s.st.SeqsByKey[k] = map[string]uint64{}
		}
		if seq > s.st.SeqsByKey[k][signer] {
			s.st.SeqsByKey[k][signer] = seq
		}
	}
	if seq > s.seqFloor(source, id) || s.st.SeqKey[k] == "" {
		s.st.Seqs[k], s.st.SeqKey[k] = seq, signer
	}
}

// rememberRoot takes what a proved root says, and never goes back. s.mu is held.
func (s *Store) rememberRoot(source string, root *repo.Root, doc []byte) {
	if root.Version >= s.st.RootVer[source] {
		s.st.RootVer[source], s.st.Roots[source] = root.Version, doc
	}
	for _, id := range root.RevokedIDs() {
		if !slices.Contains(s.st.Revoked[source], id) {
			s.st.Revoked[source] = append(s.st.Revoked[source], id)
		}
	}
}

// fetch reads a document of a repository, within a limit, or an error.
func (s *Store) fetch(ctx context.Context, url string, limit int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, docTimeout)
	defer cancel()
	body, err := s.open(ctx, url)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	b, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", url, err)
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("%s: too large", url)
	}
	return b, nil
}

func (s *Store) open(ctx context.Context, url string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.client.Do(ctx, req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("%s: status %d", url, resp.StatusCode)
	}
	return resp.Body, nil
}

// readSource reads and proves a repository's root and index, and remembers how
// far it has got, so that it can never be taken back.
func (s *Store) readSource(ctx context.Context, src sourceInfo) (offerSet, error) {
	rootDoc, err := s.fetch(ctx, src.url+"/"+repo.RootFile, repo.MaxRoot)
	if err != nil {
		return offerSet{}, err
	}
	s.mu.Lock()
	minRoot := s.st.RootVer[src.id]
	s.mu.Unlock()
	root, err := repo.OpenRoot(rootDoc, src.anchor, minRoot)
	if err != nil {
		return offerSet{}, err
	}
	// Remembered at once: a revocation counts even if the index below fails.
	s.mu.Lock()
	s.rememberRoot(src.id, root, rootDoc)
	err = s.saveState()
	minIndex := s.st.Indexes[src.id]
	if k := s.st.IndexKey[src.id]; k != "" && !root.SignsIndex(k) {
		minIndex = 0 // set by a key this root no longer trusts
	}
	s.mu.Unlock()
	if err != nil {
		return offerSet{}, err
	}
	ixDoc, err := s.fetch(ctx, src.url+"/"+repo.IndexFile, repo.MaxIndex)
	if err != nil {
		return offerSet{}, err
	}
	ix, err := root.OpenIndex(ixDoc, minIndex, s.o.Now())
	if err != nil {
		return offerSet{}, err
	}
	s.mu.Lock()
	s.st.Indexes[src.id], s.st.IndexKey[src.id] = ix.Version, repo.SignerOf(ixDoc)
	s.mu.Unlock()
	set := offerSet{}
	for _, raw := range ix.Releases {
		it, err := s.offerItem(src, root, rootDoc, raw)
		if err != nil {
			s.o.Log.WarnContext(ctx, "modules: release left out", slog.String("source", src.id), slog.Any("error", err))
			continue
		}
		// One entry for a module, its highest, whatever the index lists.
		if i := slices.IndexFunc(set.items, func(o offerItem) bool { return o.def.ID == it.def.ID }); i >= 0 {
			if it.seq > set.items[i].seq {
				set.items[i] = it
			}
			continue
		}
		set.items = append(set.items, it)
	}
	// Seen counts, installed or not: an index signed later cannot offer less.
	s.mu.Lock()
	for _, it := range set.items {
		s.raiseSeq(src.id, it.def.ID, it.seq, it.releaseDoc)
	}
	err = s.saveState()
	s.mu.Unlock()
	if err != nil {
		return offerSet{}, err
	}
	return set, nil
}

// offerItem proves one release of an index, and refuses what could not be
// installed here. A module with a problem is left out alone.
func (s *Store) offerItem(src sourceInfo, root *repo.Root, rootDoc, raw []byte) (offerItem, error) {
	rel, err := root.OpenRelease(raw)
	if err != nil {
		return offerItem{}, err
	}
	d, err := external.ParseDefinition(bytes.NewReader(rel.Definition))
	if err != nil {
		return offerItem{}, err
	}
	if err := checkRelease(rel, d, src.id); err != nil {
		return offerItem{}, err
	}
	a, ok := rel.Platforms[s.o.Platform]
	if !ok {
		return offerItem{}, fmt.Errorf("%s: %w", rel.ID, ErrNoPlatform)
	}
	s.mu.Lock()
	seen := s.seqFloor(src.id, rel.ID)
	revoked := slices.Contains(s.st.Revoked[src.id], repo.SignerOf(raw))
	s.mu.Unlock()
	if revoked {
		return offerItem{}, fmt.Errorf("%s: %w", rel.ID, repo.ErrRevoked)
	}
	if rel.Sequence < seen {
		return offerItem{}, fmt.Errorf("%s: %w", rel.ID, repo.ErrRollback)
	}
	return offerItem{def: d, seq: rel.Sequence, size: a.Size, sha: a.SHA256, tree: a.Tree, releaseDoc: raw, rootDoc: rootDoc}, nil
}

// checkRelease ties a release to its manifest, and an id to its source.
func checkRelease(rel *repo.Release, d external.Definition, source string) error {
	if rel.ID != d.ID || rel.Version != d.Version {
		return refusedf("the release and its manifest disagree")
	}
	return checkID(d.ID, source)
}

func checkID(id, source string) error {
	if unofficial := strings.HasPrefix(id, UnofficialPrefix); unofficial == (source == OfficialID) {
		return refusedf("only a module from outside the official repository has an id starting with %q", UnofficialPrefix)
	}
	return nil
}

// staged is a module checked and unpacked, waiting for the administrator's yes.
type staged struct {
	dir      string
	def      external.Definition
	source   string
	name     string
	key      string
	seq      uint64
	tree     string
	release  []byte
	root     []byte
	at       time.Time
	rootObj  *repo.Root
	official bool
}

func (s *Store) newStaging() (string, error) {
	if err := os.MkdirAll(s.stagingDir(), 0o700); err != nil {
		return "", err
	}
	return os.MkdirTemp(s.stagingDir(), "module-*")
}

// prepare unpacks an archive already proved, or a file with nothing to prove. The
// caller's limits were applied: this applies what is on the inside.
func (s *Store) prepare(archivePath string, wantTree string, rel *repo.Release) (*staged, error) {
	dir, err := s.newStaging()
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*staged, error) {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	f, err := os.Open(archivePath)
	if err != nil {
		return fail(err)
	}
	err = repo.Unpack(f, dir)
	f.Close()
	if err != nil {
		return fail(refused(err))
	}
	tree, err := repo.TreeDigest(dir)
	if err != nil {
		return fail(refused(err))
	}
	if wantTree != "" && tree != wantTree {
		return fail(refusedf("the files are not those that were signed"))
	}
	d, err := readDefinition(dir)
	if err != nil {
		return fail(refused(err))
	}
	if rel != nil {
		signed, err := external.ParseDefinition(bytes.NewReader(rel.Definition))
		if err != nil || !reflect.DeepEqual(signed, d) {
			return fail(refusedf("the manifest is not the one that was signed"))
		}
	}
	if d.IsDescribed() {
		// What the graph does is what the manifest says, or nothing is installed.
		if err := d.LoadGraph(dir); err != nil {
			return fail(refused(err))
		}
	} else {
		info, err := os.Lstat(filepath.Join(dir, "bin", d.Program))
		if err != nil || !info.Mode().IsRegular() {
			return fail(refusedf("the program %q is missing", d.Program))
		}
	}
	return &staged{dir: dir, def: d, tree: tree, at: s.o.Now()}, nil
}

func refused(err error) error { return refusedf("%v", err) }

// refusedf is a refusal the administrator can read: a module that fails its checks
// says which one.
func refusedf(format string, a ...any) error {
	return apiError(422, ErrRefused.Code, fmt.Sprintf(format, a...))
}

// Install downloads, proves and installs what a source offers. sequence and digest
// repeat what the administrator approved: a version published in the meantime is
// new code nobody saw. acceptRisk answers for a module not official.
func (s *Store) Install(ctx context.Context, sourceID, moduleID string, sequence uint64, digest string, acceptRisk bool) error {
	done, err := s.tryOp()
	if err != nil {
		return err
	}
	defer done()
	srcs := s.sources()
	i := slices.IndexFunc(srcs, func(x sourceInfo) bool { return x.id == sourceID })
	if i < 0 {
		return ErrNotOffered
	}
	src := srcs[i]
	// Read again: what was checked earlier may have expired or been withdrawn.
	set, err := s.readSource(ctx, src)
	if err != nil {
		s.o.Log.WarnContext(ctx, "modules: repository", slog.String("source", src.id), slog.Any("error", err))
		return fmt.Errorf("%w: %v", ErrUnreachable, err)
	}
	s.mu.Lock()
	s.offers[src.id] = set
	s.mu.Unlock()
	j := slices.IndexFunc(set.items, func(it offerItem) bool { return it.def.ID == moduleID })
	if j < 0 {
		return ErrNotOffered
	}
	it := set.items[j]
	if it.seq != sequence || capabilityDigest(it.def) != digest {
		return ErrCapabilities
	}
	if src.id != OfficialID && !acceptRisk {
		return ErrRisk
	}
	if err := s.checkInstallable(it.def.ID, src.id, it.seq); err != nil {
		return err
	}
	archive, err := s.download(ctx, src.url+"/"+repo.ArchivePath(it.def.ID, it.seq, s.o.Platform), it.size, it.sha)
	if err != nil {
		return err
	}
	defer os.Remove(archive)
	root, err := repo.OpenRoot(it.rootDoc, src.anchor, 0)
	if err != nil {
		return refused(err)
	}
	rel, err := root.OpenRelease(it.releaseDoc)
	if err != nil {
		return refused(err)
	}
	st, err := s.prepare(archive, it.tree, rel)
	if err != nil {
		return err
	}
	st.source, st.name, st.key, st.seq, st.release, st.root, st.official = src.id, src.name, src.key, it.seq, it.releaseDoc, it.rootDoc, src.id == OfficialID
	err = s.apply(ctx, st)
	s.enforceRevocations(ctx, src.id)
	return err
}

// download writes an archive to a temporary file, and proves it before anything
// reads what is inside.
func (s *Store) download(ctx context.Context, url string, size int64, sha string) (string, error) {
	if err := os.MkdirAll(s.stagingDir(), 0o700); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, archiveTimeout)
	defer cancel()
	body, err := s.open(ctx, url)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrUnreachable, err)
	}
	defer body.Close()
	f, err := os.CreateTemp(s.stagingDir(), "download-*")
	if err != nil {
		return "", err
	}
	n, err := io.Copy(f, io.LimitReader(body, size+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	fail := func(err error) (string, error) {
		_ = os.Remove(f.Name())
		return "", err
	}
	if err != nil {
		return fail(fmt.Errorf("%w: %v", ErrUnreachable, err))
	}
	if n != size {
		return fail(refusedf("the archive does not have the announced size"))
	}
	got, _, err := repo.FileDigest(f.Name())
	if err != nil {
		return fail(err)
	}
	if got != sha {
		return fail(refusedf("the archive is not the one that was signed"))
	}
	return f.Name(), nil
}

// StageFile checks a file given by the administrator and keeps it, ready to
// install on a yes. It tells what it found. The reader is bounded by the caller.
func (s *Store) StageFile(r io.Reader) (Offer, error) {
	if err := os.MkdirAll(s.stagingDir(), 0o700); err != nil {
		return Offer{}, err
	}
	f, err := os.CreateTemp(s.stagingDir(), "upload-*")
	if err != nil {
		return Offer{}, err
	}
	defer os.Remove(f.Name())
	n, err := io.Copy(f, io.LimitReader(r, repo.MaxArchive+repo.MaxRoot+repo.MaxRelease+64<<10))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return Offer{}, err
	}
	if n == 0 {
		return Offer{}, refusedf("empty file")
	}
	// A slow upload holds nothing: only the checks count as an operation.
	done, err := s.tryOp()
	if err != nil {
		return Offer{}, err
	}
	defer done()
	st, err := s.stagePath(f.Name())
	if err != nil {
		return Offer{}, err
	}
	token := randomName()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepStaged()
	s.staged[token] = st
	it := offerItem{def: st.def, seq: st.seq, size: n}
	o := s.offerOf(st.source, st.name, it)
	o.Token = token
	return o, nil
}

// stagePath proves a file: signed by a key this server trusts, or with no
// signature at all. A signature from an unknown key is refused, not ignored.
func (s *Store) stagePath(path string) (*staged, error) {
	b, err := repo.ReadBundle(path, s.stagingDir())
	if err != nil {
		return nil, refused(err)
	}
	defer os.Remove(b.ArchivePath)
	if b.Unsigned {
		st, err := s.prepare(b.ArchivePath, "", nil)
		if err != nil {
			return nil, err
		}
		if err := checkID(st.def.ID, UnsignedID); err != nil {
			_ = os.RemoveAll(st.dir)
			return nil, err
		}
		st.source, st.name = UnsignedID, "Fichier sans signature"
		return st, nil
	}
	srcs := s.sources()
	if len(s.o.OfficialKey) > 0 && !slices.ContainsFunc(srcs, func(x sourceInfo) bool { return x.id == OfficialID }) {
		// A file works without a repository to read.
		srcs = append(srcs, sourceInfo{id: OfficialID, name: "ProtoFlix", anchor: s.o.OfficialKey})
	}
	for _, src := range srcs {
		s.mu.Lock()
		minRoot := s.st.RootVer[src.id]
		s.mu.Unlock()
		root, err := repo.OpenRoot(b.Root, src.anchor, minRoot)
		if errors.Is(err, repo.ErrSignature) {
			continue
		}
		if err != nil {
			return nil, refused(err)
		}
		return s.stageSigned(b, src, root)
	}
	return nil, ErrUnknownKey
}

func (s *Store) stageSigned(b *repo.Bundle, src sourceInfo, root *repo.Root) (*staged, error) {
	rel, err := root.OpenRelease(b.Release)
	if err != nil {
		return nil, refused(err)
	}
	s.mu.Lock()
	revoked := slices.Contains(s.st.Revoked[src.id], repo.SignerOf(b.Release))
	s.mu.Unlock()
	if revoked {
		return nil, refused(repo.ErrRevoked)
	}
	d, err := external.ParseDefinition(bytes.NewReader(rel.Definition))
	if err != nil {
		return nil, refused(err)
	}
	if err := checkRelease(rel, d, src.id); err != nil {
		return nil, refused(err)
	}
	a, ok := rel.Platforms[s.o.Platform]
	if !ok {
		return nil, ErrNoPlatform
	}
	sha, size, err := repo.FileDigest(b.ArchivePath)
	if err != nil {
		return nil, err
	}
	if sha != a.SHA256 || size != a.Size {
		return nil, refusedf("the archive is not the one that was signed")
	}
	st, err := s.prepare(b.ArchivePath, a.Tree, rel)
	if err != nil {
		return nil, err
	}
	st.source, st.name, st.key, st.seq, st.release, st.root, st.official = src.id, src.name, src.key, rel.Sequence, b.Release, b.Root, src.id == OfficialID
	st.rootObj = root
	return st, nil
}

// sweepStaged drops what waited too long, and the oldest beyond the limit: each
// one holds a whole module on disk. s.mu is held.
func (s *Store) sweepStaged() {
	for t, st := range s.staged {
		if s.o.Now().Sub(st.at) > stagedLife {
			_ = os.RemoveAll(st.dir)
			delete(s.staged, t)
		}
	}
	for len(s.staged) >= maxStaged {
		oldest := ""
		for t, st := range s.staged {
			if oldest == "" || st.at.Before(s.staged[oldest].at) {
				oldest = t
			}
		}
		_ = os.RemoveAll(s.staged[oldest].dir)
		delete(s.staged, oldest)
	}
}

// InstallFile installs a file waiting under this token.
func (s *Store) InstallFile(ctx context.Context, token, digest string, acceptRisk bool) (string, error) {
	done, err := s.tryOp()
	if err != nil {
		return "", err
	}
	defer done()
	s.mu.Lock()
	st := s.staged[token]
	s.mu.Unlock()
	if st == nil {
		return "", ErrStaleFile
	}
	if capabilityDigest(st.def) != digest {
		return "", ErrCapabilities
	}
	if !st.official && !acceptRisk {
		return "", ErrRisk
	}
	if err := s.checkInstallable(st.def.ID, st.source, st.seq); err != nil {
		return "", err
	}
	s.mu.Lock()
	delete(s.staged, token)
	s.mu.Unlock()
	err = s.apply(ctx, st)
	if st.rootObj != nil {
		s.enforceRevocations(ctx, st.source)
	}
	return st.def.ID, err
}

// checkInstallable says whether a module may come in from a source.
func (s *Store) checkInstallable(id, source string, seq uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.st.Install[id]
	if cur == nil && s.catalog != nil && s.catalog.Has(id) {
		return ErrIDTaken
	}
	if cur != nil && cur.Source != source {
		return ErrOtherSource
	}
	if cur != nil && s.catalog == nil {
		return ErrUseAdmin // with the server stopped, nothing could check the update
	}
	if seq < s.seqFloor(source, id) {
		return ErrDowngrade
	}
	return nil
}

// apply puts a proved module in place. For an update, the current data are kept
// first; if the new version does not pass its check, the data and the version
// come back on their own.
func (s *Store) apply(ctx context.Context, st *staged) (err error) {
	id := st.def.ID
	defer func() {
		_ = os.RemoveAll(st.dir)
	}()
	if err := os.MkdirAll(filepath.Join(s.moduleDir(id), "versions"), 0o755); err != nil {
		return err
	}
	rel := filepath.Join("versions", fmt.Sprintf("%d-%s", st.seq, randomName()))
	target := filepath.Join(s.moduleDir(id), rel)
	if err := os.Rename(st.dir, target); err != nil {
		return err
	}
	v := Version{Dir: rel, Text: st.def.Version, Sequence: st.seq, Tree: st.tree, Release: st.release, Root: st.root}

	s.mu.Lock()
	cur := s.st.Install[id]
	s.mu.Unlock()
	if cur == nil {
		return s.applyFirst(ctx, st, v)
	}
	return s.applyUpdate(ctx, st, cur, v)
}

func (s *Store) remember(st *staged) {
	if st.seq > 0 {
		s.raiseSeq(st.source, st.def.ID, st.seq, st.release)
	}
	if st.rootObj != nil {
		s.rememberRoot(st.source, st.rootObj, st.root)
	}
}

func (s *Store) applyFirst(ctx context.Context, st *staged, v Version) error {
	// Nothing comes from an earlier module with this id, whichever way it went: not
	// its data, not its switch, not its secrets.
	id := st.def.ID
	for _, d := range []string{s.dataDir(id), s.dataDir(id) + ".update", s.dataDir(id) + ".previous"} {
		if err := external.RemoveData(d); err != nil {
			_ = os.RemoveAll(filepath.Join(s.moduleDir(id), v.Dir))
			return err
		}
	}
	if s.catalog != nil {
		if err := s.catalog.ClearSettings(ctx, id); err != nil {
			_ = os.RemoveAll(filepath.Join(s.moduleDir(id), v.Dir))
			return err
		}
	}
	s.mu.Lock()
	in := &install{ID: id, Source: st.source, SourceName: st.name, Key: st.key, Current: v, Fresh: s.catalog == nil}
	s.st.Install[in.ID] = in
	s.remember(st)
	if s.catalog == nil {
		s.addEvent("module.installed", in, map[string]any{"from_file": true, "server_stopped": true})
	}
	err := s.saveState()
	var m modules.Module
	if err == nil {
		m = s.wrap(in, s.build(in, v))
	} else {
		delete(s.st.Install, in.ID)
	}
	s.mu.Unlock()
	if err != nil {
		_ = os.RemoveAll(filepath.Join(s.moduleDir(in.ID), v.Dir))
		return err
	}
	if s.catalog != nil {
		// A new module is disabled: nothing runs before the administrator says so.
		return s.catalog.Swap(ctx, m)
	}
	return nil
}

func (s *Store) closeRunning(id string) {
	s.mu.Lock()
	r := s.running[id]
	delete(s.running, id)
	s.mu.Unlock()
	if r != nil {
		r.Close()
	}
}

// startVersion runs one version in the catalogue.
func (s *Store) startVersion(ctx context.Context, in *install, v Version) error {
	s.mu.Lock()
	m := s.wrap(in, s.build(in, v))
	s.mu.Unlock()
	if s.catalog == nil {
		return nil
	}
	return s.catalog.Swap(ctx, m)
}

func (s *Store) applyUpdate(ctx context.Context, st *staged, in *install, v Version) error {
	id := in.ID
	target := filepath.Join(s.moduleDir(id), v.Dir)
	s.closeRunning(id)
	data, saved := s.dataDir(id), s.dataDir(id)+".update"
	// Copied, not moved: the new version starts from the data it replaces. Whole
	// and on disk before anything depends on it.
	if err := s.saveData(data, saved); err != nil {
		_ = os.RemoveAll(target)
		_ = external.RemoveData(saved)
		_ = external.RemoveData(saved + ".tmp")
		if rerr := s.startVersion(ctx, in, in.Current); rerr != nil {
			s.o.Log.WarnContext(ctx, "modules: restart", slog.String("module", id), slog.Any("error", rerr))
		}
		var coded *modules.Error
		if errors.As(err, &coded) {
			return err
		}
		return fmt.Errorf("copying the module's data: %w", err)
	}
	s.mu.Lock()
	in.Pending = &v
	err := s.saveState()
	if err != nil {
		in.Pending = nil
	}
	s.mu.Unlock()
	if err != nil {
		_ = os.RemoveAll(target)
		_ = os.RemoveAll(saved)
		if rerr := s.startVersion(ctx, in, in.Current); rerr != nil {
			s.o.Log.WarnContext(ctx, "modules: restart", slog.String("module", id), slog.Any("error", rerr))
		}
		return err
	}

	err = s.startVersion(ctx, in, v)
	var setup modules.SetupNeeded
	if err != nil && !errors.As(err, &setup) {
		return s.backOut(ctx, in, v, err)
	}

	// It works: the version it replaces and its data become the way back.
	s.mu.Lock()
	old := in.Previous
	current := in.Current
	in.Previous, in.Current, in.Pending = &current, v, nil
	s.remember(st)
	serr := s.saveState()
	if serr != nil {
		// On disk it is still pending: go back now, as the next start would.
		in.Previous, in.Current, in.Pending = old, current, &v
	}
	s.mu.Unlock()
	if serr != nil {
		return s.backOut(ctx, in, v, serr)
	}
	if old != nil {
		_ = os.RemoveAll(filepath.Join(s.moduleDir(id), old.Dir))
	}
	if err := replaceDir(data+".previous", saved); err != nil {
		s.o.Log.WarnContext(ctx, "modules: keeping the previous data", slog.String("module", id), slog.Any("error", err))
	}
	return nil
}

// backOut returns to the current version and its data after a failed check.
func (s *Store) backOut(ctx context.Context, in *install, v Version, cause error) error {
	id := in.ID
	s.o.Log.WarnContext(ctx, "modules: update failed its check, going back", slog.String("module", id), slog.Any("error", cause))
	s.closeRunning(id)
	if err := replaceDir(s.dataDir(id), s.dataDir(id)+".update"); err != nil {
		// Still pending: the next start tries again. The old program must not run
		// on the new data, so nothing runs.
		s.o.Log.ErrorContext(ctx, "modules: restoring data", slog.String("module", id), slog.Any("error", err))
		s.mu.Lock()
		m := s.wrap(in, &broken{in: in, why: "les données de la version précédente n'ont pas pu être remises en place : voir le journal du serveur"})
		s.mu.Unlock()
		if s.catalog != nil {
			_ = s.catalog.Swap(ctx, m)
		}
		return fmt.Errorf("restoring the module's data: %w", err)
	}
	s.mu.Lock()
	in.Pending = nil
	if err := s.saveState(); err != nil {
		s.o.Log.ErrorContext(ctx, "modules: saving state", slog.Any("error", err))
	}
	s.mu.Unlock()
	_ = os.RemoveAll(filepath.Join(s.moduleDir(id), v.Dir))
	if err := s.startVersion(ctx, in, in.Current); err != nil {
		s.o.Log.WarnContext(ctx, "modules: the previous version reports a problem too", slog.String("module", id), slog.Any("error", err))
	}
	return &RolledBack{Version: v.Text, Reason: cause.Error()}
}

// Rollback goes back to the previous version and the data it left, on the
// administrator's request. The version it leaves is dropped; it can be installed
// again, as what it had seen stays seen.
func (s *Store) Rollback(ctx context.Context, id string) error {
	done, err := s.tryOp()
	if err != nil {
		return err
	}
	defer done()
	s.mu.Lock()
	in := s.st.Install[id]
	s.mu.Unlock()
	if in == nil {
		return ErrNotInstalled
	}
	// Without its data, the old program would run on data it never knew.
	if in.Previous == nil {
		return ErrNoPrevious
	}
	if _, err := os.Stat(s.dataDir(id) + ".previous"); err != nil {
		return ErrNoPrevious
	}
	s.closeRunning(id)
	s.mu.Lock()
	in.RollingBack = true
	// The administrator left this version: an automatic update must not bring it back.
	if s.st.AutoFailed == nil {
		s.st.AutoFailed = map[string]uint64{}
	}
	s.st.AutoFailed[id] = in.Current.Sequence
	if err = s.saveState(); err == nil {
		err = s.finishRollback(in)
	} else {
		in.RollingBack = false
	}
	s.mu.Unlock()
	if err != nil {
		if rerr := s.startVersion(ctx, in, in.Current); rerr != nil {
			s.o.Log.WarnContext(ctx, "modules: restart", slog.String("module", id), slog.Any("error", rerr))
		}
		return fmt.Errorf("going back: %w", err)
	}
	var setup modules.SetupNeeded
	if err := s.startVersion(ctx, in, in.Current); err != nil && !errors.As(err, &setup) {
		s.o.Log.WarnContext(ctx, "modules: the version gone back to reports a problem", slog.String("module", id), slog.Any("error", err))
	}
	return nil
}

// replaceDir puts src in place of dst, which goes. Interrupted, it can run again:
// src stays whole until the last step.
func replaceDir(dst, src string) error {
	if err := external.RemoveData(dst); err != nil {
		return err
	}
	if err := os.Rename(src, dst); err != nil {
		return err
	}
	syncDir(filepath.Dir(dst))
	return nil
}

// syncDir makes a rename survive a power cut, where the system can do that.
func syncDir(path string) {
	if d, err := os.Open(path); err == nil {
		_ = d.Sync()
		d.Close()
	}
}

// saveData copies a module's data aside before an update, if they fit: a module
// can make a file look huge at no cost to itself, and the copy would then fill the
// disk that holds the database. Too large, the update is refused, and the
// administrator can purge the module.
func (s *Store) saveData(data, saved string) error {
	size := dataSize(data)
	if size > maxDataCopy {
		return ErrDataTooLarge
	}
	if free, ok := storage.FreeBytes(s.dir); ok && size+minFreeAfterCopy > free {
		return ErrDataTooLarge
	}
	tmp := saved + ".tmp"
	if err := copyData(data, tmp); err != nil {
		return err
	}
	if err := external.RemoveData(saved); err != nil {
		return err
	}
	if err := os.Rename(tmp, saved); err != nil {
		return err
	}
	syncDir(filepath.Dir(saved))
	return nil
}

// dataSize adds up what a copy would write. What cannot be read is not copied.
func dataSize(dir string) int64 {
	var total int64
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}

// copyData copies a module's data. The data were written by the module, which may
// be hostile: only plain files and folders are copied, and nothing is followed, so
// a link in its folder cannot bring it a file from elsewhere. What it made
// unreadable is left out, or it could refuse every fix to itself. The module has
// stopped.
func copyData(src, dst string) error {
	if err := external.RemoveData(dst); err != nil {
		return err
	}
	if err := os.MkdirAll(dst, 0o700); err != nil {
		return err
	}
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && p != src && errors.Is(err, fs.ErrPermission) {
				if d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil || rel == "." {
			return err
		}
		target := filepath.Join(dst, rel)
		switch {
		case d.IsDir():
			return os.MkdirAll(target, 0o700)
		case d.Type().IsRegular():
			return copyFile(p, target)
		}
		return nil // a link, a socket: not data the next version can count on
	})
	if errors.Is(err, os.ErrNotExist) {
		return nil // no data yet
	}
	return err
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if errors.Is(err, fs.ErrPermission) {
		return nil
	}
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
