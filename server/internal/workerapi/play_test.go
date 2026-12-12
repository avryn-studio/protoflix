package workerapi

import (
	"context"
	"crypto/ed25519"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/sharedfile"
	"protoflix/server/internal/transcoding"
)

// fakeEngine makes a playlist of 2 s segments, one every 20 ms, as FFmpeg
// would: the init segment of its part, segments numbered from the part's
// first, a playlist listing each once written, over after segs of them.
type fakeEngine struct {
	dir  string
	segs int
	hw   transcoding.Hardware
	full atomic.Bool

	mu      sync.Mutex
	runs    map[id.ID]*fakeRun
	starts  []transcoding.Spec
	gen     int
	closed  bool // the test is over
	writing sync.WaitGroup
}

type fakeRun struct {
	spec    transcoding.Spec
	dir     string
	written int
	done    bool
	stop    chan struct{}
	ended   chan struct{} // its writing stopped
}

func newFakeEngine(t *testing.T, segs int) *fakeEngine {
	f := &fakeEngine{dir: t.TempDir(), segs: segs, runs: map[id.ID]*fakeRun{}}
	t.Cleanup(f.close)
	return f
}

// close ends what still writes, before its folder goes: a worker stops a run
// on its next turn, which may come after the test.
func (f *fakeEngine) close() {
	f.mu.Lock()
	f.closed = true
	f.mu.Unlock()
	for _, sid := range f.Active() {
		f.Stop(sid)
	}
	f.writing.Wait() // also one that another Stop is ending
}

func (f *fakeEngine) Start(ctx context.Context, sid id.ID, spec transcoding.Spec) error {
	if f.full.Load() {
		return transcoding.ErrBusy
	}
	f.Stop(sid)
	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		return transcoding.ErrBusy
	}
	f.writing.Add(1)
	defer f.writing.Done()
	f.gen++
	r := &fakeRun{spec: spec, dir: filepath.Join(f.dir, sid.String(), strconv.Itoa(f.gen)), stop: make(chan struct{}), ended: make(chan struct{})}
	f.runs[sid] = r
	f.starts = append(f.starts, spec)
	f.mu.Unlock()
	if err := os.MkdirAll(r.dir, 0o700); err != nil {
		return err
	}
	n, first := 0, 0
	if spec.Part != nil {
		n, first = spec.Part.N, spec.Part.FirstSegment
	}
	init := transcoding.InitPart(n)
	if err := os.WriteFile(filepath.Join(r.dir, init), []byte("init of "+strconv.Itoa(n)), 0o600); err != nil {
		return err
	}
	write := func(k int) {
		name := fmt.Sprintf("seg%d.m4s", first+k)
		_ = os.WriteFile(filepath.Join(r.dir, name), []byte(fmt.Sprintf("part %d segment %d", n, first+k)), 0o600)
		var b strings.Builder
		b.WriteString("#EXTM3U\n#EXT-X-VERSION:7\n#EXT-X-TARGETDURATION:2\n#EXT-X-MEDIA-SEQUENCE:0\n")
		b.WriteString(`#EXT-X-MAP:URI="` + init + `"` + "\n")
		for i := 0; i <= k; i++ {
			fmt.Fprintf(&b, "#EXTINF:2.000000,\nseg%d.m4s\n", first+i)
		}
		f.mu.Lock()
		r.written = k + 1
		if k+1 == f.segs {
			b.WriteString("#EXT-X-ENDLIST\n")
			r.done = true
		}
		f.mu.Unlock()
		_ = writeAtomic(filepath.Join(r.dir, transcoding.PlaylistName), []byte(b.String()))
	}
	write(0)
	f.writing.Add(1)
	go func() {
		defer f.writing.Done()
		defer close(r.ended)
		t := time.NewTicker(20 * time.Millisecond)
		defer t.Stop()
		for k := 1; k < f.segs; k++ {
			select {
			case <-r.stop:
				return
			case <-t.C:
			}
			write(k)
		}
	}()
	return nil
}

func (f *fakeEngine) Stop(sid id.ID) {
	f.mu.Lock()
	r := f.runs[sid]
	delete(f.runs, sid)
	f.mu.Unlock()
	if r != nil {
		close(r.stop)
		<-r.ended
	}
}

func (f *fakeEngine) Info(sid id.ID) (transcoding.Info, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r := f.runs[sid]
	if r == nil {
		return transcoding.Info{}, false
	}
	off := time.Duration(0)
	if r.spec.Part != nil {
		off = r.spec.Part.TimeOffset
	}
	return transcoding.Info{Offset: r.spec.Seek - off, Produced: r.spec.Seek + time.Duration(r.written)*2*time.Second, Speed: 3, Ended: r.done}, true
}

func (f *fakeEngine) File(sid id.ID, name string) (string, bool) {
	f.mu.Lock()
	r := f.runs[sid]
	f.mu.Unlock()
	if r == nil || !served.MatchString(name) {
		return "", false
	}
	p := filepath.Join(r.dir, name)
	if _, err := os.Stat(p); err != nil {
		return "", false
	}
	return p, true
}

func (f *fakeEngine) Report(id.ID, time.Duration, bool) {}
func (f *fakeEngine) Hardware() transcoding.Hardware    { return f.hw }
func (f *fakeEngine) Active() []id.ID {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []id.ID
	for sid := range f.runs {
		out = append(out, sid)
	}
	return out
}
func (f *fakeEngine) CanEncodeVideo() bool { return true }
func (f *fakeEngine) Chains() []transcoding.ChainState {
	return []transcoding.ChainState{{Chain: transcoding.Chain{Hardware: f.hw, Kind: "nvidia", Label: "RTX 3050"}, Enabled: true, Room: 3, MaxRuns: 3}}
}

func (f *fakeEngine) startsMade() []transcoding.Spec {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]transcoding.Spec(nil), f.starts...)
}

// playBench: a coordinator with its hub, this server's own engine, and a
// worker on its own engine, whose clock can be moved on.
type playBench struct {
	hub    *PlayHub
	runner *PlayRunner
	local  *fakeEngine
	remote *fakeEngine
	worker Worker
	skew   atomic.Int64
	stop   context.CancelFunc
	done   chan struct{}
}

func newPlayBench(t *testing.T, segs int) *playBench {
	t.Helper()
	pb := &playBench{local: newFakeEngine(t, segs), remote: newFakeEngine(t, segs)}
	pb.remote.hw = transcoding.Hardware{Name: "nvidia", Encoder: "h264_nvenc", MaxEncodes: 3}
	now := func() time.Time { return time.Now().Add(time.Duration(pb.skew.Load())) }
	hub, err := NewPlayHub(PlayOptions{Dir: filepath.Join(t.TempDir(), "play"), Version: "test", Now: now})
	if err != nil {
		t.Fatal(err)
	}
	pb.hub, pb.runner = hub, hub.Runner(pb.local)
	_, key, _ := ed25519.GenerateKey(nil)
	store := &memStore{}
	srv := NewServer(Options{Store: store, Key: key, Dir: filepath.Join(t.TempDir(), "up"), Play: hub, Now: now})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan struct{})
	go func() { _ = srv.ServeListener(ctx, ln); close(served) }()
	go hub.Run(ctx)
	t.Cleanup(func() { cancel(); <-served })
	w, token, err := Enroll(ctx, store, "portable", Pin(key.Public().(ed25519.PublicKey)), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	pb.worker = w
	c, err := NewClient("https://"+ln.Addr().String(), token, Hello{Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	wctx, wcancel := context.WithCancel(ctx)
	pb.stop, pb.done = wcancel, make(chan struct{})
	pw := NewPlayWorker(c, pb.remote, func(r string) (string, bool) { return r, r == "/films" }, []string{"/films"}, "test", nil)
	go func() { pw.Run(wctx); close(pb.done) }()
	waitFor(t, pb.runner.PlacesAll)
	return pb
}

func (pb *playBench) chain() string { return PlayChainPrefix + pb.worker.ID.String() }

func (pb *playBench) playlist(t *testing.T, sid id.ID) string {
	t.Helper()
	p, ok := pb.runner.File(sid, transcoding.PlaylistName)
	if !ok {
		return ""
	}
	b, err := sharedfile.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func encodeSpec(chain string) transcoding.Spec {
	return transcoding.Spec{Root: "/films", RelPath: "film.mkv", Chain: chain, VideoIndex: 0, AudioIndex: 1,
		Encode: &transcoding.VideoEncode{Width: 1920, Height: 1080, Bitrate: 8_000_000, Hardware: "nvidia"}}
}

// A playback planned on a worker's chain runs there; its segments come to the
// coordinator, which serves them, playlist included.
func TestAPlaybackConvertsOnAWorker(t *testing.T) {
	pb := newPlayBench(t, 6)
	chains := pb.runner.Chains()
	if len(chains) != 2 || chains[1].Hardware.Name != pb.chain() || chains[1].Label != "portable · RTX 3050" || chains[0].Hardware.Name != transcoding.ChainProcessor {
		t.Fatalf("chains: %+v", chains)
	}
	sid := id.New()
	i, err := pb.runner.StartFirst(context.Background(), sid, []transcoding.Spec{encodeSpec(pb.chain()), encodeSpec(transcoding.ChainProcessor)})
	if err != nil || i != 0 {
		t.Fatalf("StartFirst = %d, %v", i, err)
	}
	if got := pb.remote.startsMade(); len(got) != 1 || got[0].Chain != "" || got[0].Root != "/films" {
		t.Fatalf("worker starts: %+v", got)
	}
	if len(pb.local.startsMade()) != 0 {
		t.Fatal("this server converted too")
	}
	waitFor(t, func() bool { return strings.Contains(pb.playlist(t, sid), "#EXT-X-ENDLIST") })
	pl := pb.playlist(t, sid)
	if strings.Count(pl, ".m4s") != 6 || !strings.Contains(pl, `URI="init.mp4"`) {
		t.Fatalf("playlist:\n%s", pl)
	}
	p, ok := pb.runner.File(sid, "seg3.m4s")
	if b, _ := sharedfile.ReadFile(p); !ok || string(b) != "part 0 segment 3" {
		t.Fatalf("seg3: %q %v", b, ok)
	}
	if _, ok := pb.runner.File(sid, "../play"); ok {
		t.Fatal("a name outside the outputs was served")
	}
	waitFor(t, func() bool { in, ok := pb.runner.Info(sid); return ok && in.Ended && !in.Failed })
	pb.runner.Stop(sid)
	waitFor(t, func() bool { return len(pb.remote.Active()) == 0 })
	if _, ok := pb.runner.File(sid, "seg3.m4s"); ok {
		t.Fatal("a stopped session's segment is still served")
	}
}

// A worker gone in the middle: the playlist goes on from the last segment
// held, on this server, numbered after it, its times following; the player
// sees one discontinuity.
func TestAWorkerGoneGoesOnHere(t *testing.T) {
	pb := newPlayBench(t, 400)
	sid := id.New()
	if _, err := pb.runner.StartFirst(context.Background(), sid, []transcoding.Spec{encodeSpec(pb.chain()), encodeSpec(transcoding.ChainProcessor)}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return strings.Count(pb.playlist(t, sid), ".m4s") >= 5 })
	pb.stop() // the worker falls
	<-pb.done
	pb.skew.Store(int64(10 * time.Second))
	waitFor(t, func() bool { return len(pb.local.startsMade()) == 1 })
	waitFor(t, func() bool { return strings.Contains(pb.playlist(t, sid), "#EXT-X-DISCONTINUITY") })
	got := pb.local.startsMade()[0]
	pl := pb.playlist(t, sid)
	before, after, _ := strings.Cut(pl, "#EXT-X-DISCONTINUITY")
	kept := strings.Count(before, ".m4s")
	if got.Part == nil || got.Part.N != 1 || got.Part.FirstSegment != kept || got.Part.TimeOffset != time.Duration(kept)*2*time.Second ||
		got.Seek != got.Part.TimeOffset || got.Chain != "" {
		t.Fatalf("taken over with %+v (part %+v), %d kept", got, got.Part, kept)
	}
	if !strings.Contains(after, `URI="init1.mp4"`) || !strings.Contains(after, fmt.Sprintf("seg%d.m4s", kept)) {
		t.Fatalf("playlist after the joint:\n%s", after)
	}
	p, ok := pb.runner.File(sid, fmt.Sprintf("seg%d.m4s", kept))
	if b, _ := sharedfile.ReadFile(p); !ok || string(b) != fmt.Sprintf("part 1 segment %d", kept) {
		t.Fatalf("first segment after the joint: %q", b)
	}
	if in, ok := pb.runner.Info(sid); !ok || in.Ended || in.Offset != 0 {
		t.Fatalf("info: %+v", in)
	}
	pb.runner.Stop(sid)
	if len(pb.local.Active()) != 0 {
		t.Fatal("this server's run outlived its session")
	}
}

// A worker with no room: the next chain, this server's.
func TestAFullWorkerGivesWay(t *testing.T) {
	pb := newPlayBench(t, 3)
	pb.remote.full.Store(true)
	sid := id.New()
	i, err := pb.runner.StartFirst(context.Background(), sid, []transcoding.Spec{encodeSpec(pb.chain()), encodeSpec(transcoding.ChainProcessor)})
	if err != nil || i != 1 {
		t.Fatalf("StartFirst = %d, %v", i, err)
	}
	if s := pb.local.startsMade(); len(s) != 1 || s[0].Chain != "" {
		t.Fatalf("local starts: %+v", s)
	}
	if _, ok := pb.runner.File(sid, transcoding.PlaylistName); !ok {
		t.Fatal("this server's playlist not served")
	}
}

// A seek on a worker starts a new playlist there; what the worker sends for
// the old one is refused.
func TestASeekOnAWorker(t *testing.T) {
	pb := newPlayBench(t, 400)
	sid := id.New()
	if _, err := pb.runner.StartFirst(context.Background(), sid, []transcoding.Spec{encodeSpec(pb.chain())}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return strings.Count(pb.playlist(t, sid), ".m4s") >= 3 })
	seek := encodeSpec(pb.chain())
	seek.Seek = 20 * time.Minute
	if err := pb.runner.Start(context.Background(), sid, seek); err != nil {
		t.Fatal(err)
	}
	if s := pb.remote.startsMade(); len(s) != 2 || s[1].Seek != 20*time.Minute {
		t.Fatalf("worker starts: %+v", s)
	}
	in, ok := pb.runner.Info(sid)
	if !ok || in.Offset != 20*time.Minute {
		t.Fatalf("info after the seek: %+v", in)
	}
	waitFor(t, func() bool { return strings.Count(pb.playlist(t, sid), ".m4s") >= 2 })
	if p, _ := pb.runner.File(sid, "seg0.m4s"); p == "" {
		t.Fatal("no first segment after the seek")
	} else if b, _ := sharedfile.ReadFile(p); string(b) != "part 0 segment 0" {
		t.Fatalf("seg0 after the seek: %q", b)
	}
	pb.runner.Stop(sid)
}

// A seek planned on a worker gone: the session's next chain, this server's,
// starts afresh there.
func TestASeekWithoutItsWorkerGoesHere(t *testing.T) {
	pb := newPlayBench(t, 400)
	sid := id.New()
	if _, err := pb.runner.StartFirst(context.Background(), sid, []transcoding.Spec{encodeSpec(pb.chain()), encodeSpec(transcoding.ChainProcessor)}); err != nil {
		t.Fatal(err)
	}
	pb.stop()
	<-pb.done
	pb.skew.Store(int64(10 * time.Second))
	seek := encodeSpec(pb.chain())
	seek.Seek = 5 * time.Minute
	if err := pb.runner.Start(context.Background(), sid, seek); err != nil {
		t.Fatal(err)
	}
	starts := pb.local.startsMade()
	last := starts[len(starts)-1]
	if last.Seek != 5*time.Minute || last.Part != nil || last.Chain != "" {
		t.Fatalf("this server's start: %+v", last)
	}
	if _, ok := pb.runner.remote(sid); ok {
		t.Fatal("the session stayed the workers'")
	}
	if in, ok := pb.runner.Info(sid); !ok || in.Offset != 5*time.Minute {
		t.Fatalf("info: %+v %v", in, ok)
	}
	pb.runner.Stop(sid)
}
