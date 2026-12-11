package ffmpeg

import (
	"bufio"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"protoflix/server/internal/transcoding"
)

// A reserve is an FFmpeg started before it is needed, with its card already
// open (patch 0102, -pf_reserve): opening CUDA takes about 250 ms of a seek's
// 510-640 on a laptop's RTX 3050, NVENC 50 more (engine/ffmpeg/README.md,
// 2026-12-11). A conversion on the card takes it and sends it its command;
// another is then started for the next seek. It lives as long as a conversion
// runs on the card, or from a title's page opened (Engine.Wake), and
// reserveLinger after the last one or the page: it keeps the card awake and
// holds reserveMemory of it, made only where the card's budget has room for it
// (SetReserveGate).

// reserveDevice: the one device a reserve opens. Nvidia's chains either name
// it so (subtitles drawn on the card, hybrid) or let the decoder find it by its
// type (-hwaccel cuda alone).
const reserveDevice = "cuda=cu"

// reserveMemory: what a reserve holds of the card, its CUDA context (46 MiB,
// RTX 3050, 2026-12-11). Taken, it is the conversion's own context: only one
// waiting costs more than the conversions on the card.
const reserveMemory = 46 << 20

// reserveGate says whether a card has room for that much more beside its
// conversions (Manager.CardRoom). Unset: no limit (tests, the bench).
var reserveGate atomic.Pointer[func(chain string, bytes int64) bool]

// SetReserveGate has reserves made only where gate says the card has room.
func SetReserveGate(gate func(chain string, bytes int64) bool) { reserveGate.Store(&gate) }

func reserveRoom() bool {
	g := reserveGate.Load()
	return g == nil || (*g)(hardwareNVIDIA, reserveMemory)
}

var (
	reserveLinger = 60 * time.Second
	// reserveReady bounds the wait for "pf_ready": a card that does not open
	// within it is no faster to reach through a reserve.
	reserveReady = 10 * time.Second
	// reserveRefill: the next reserve opens its card this long after a
	// conversion took one, not during its start: opening a CUDA context while
	// that conversion opens its decoder and encoder would compete for the card.
	reserveRefill = 3 * time.Second
)

type reserve struct {
	cmd    *exec.Cmd
	out    *bufio.Reader // its standard output, "pf_ready" read
	stderr *switchWriter
	ctl    reserveControl
	cancel context.CancelFunc
	dir    string // its own folder: the run's once taken, on Unix
	cd     string // the run's folder, once taken
	ready  chan struct{}
	ok     bool // set before ready closes: "pf_ready" came
	// run: the conversion that took it, for its stop (cmd.Cancel).
	mu  sync.Mutex
	run *run
}

// reserves: one per FFmpeg binary, shared by the Engine values.
type reserves struct {
	mu      sync.Mutex
	spare   *reserve
	active  int // conversions on the card under way
	idle    *time.Timer
	refused bool // the binary has no -pf_reserve: never again
}

var reservesByPath sync.Map // path → *reserves

func reservesFor(path string) *reserves {
	r, _ := reservesByPath.LoadOrStore(path, &reserves{})
	return r.(*reserves)
}

// reservable: a conversion a reserve can run. A file of the library on the
// Nvidia card, its device the reserve's or found by type.
func reservable(spec transcoding.Spec, before []string) bool {
	if spec.Encode == nil || spec.Encode.Hardware != hardwareNVIDIA || spec.Follow != nil || spec.Remote != nil {
		return false
	}
	for i := 0; i < len(before)-1; i++ {
		if before[i] == "-init_hw_device" && before[i+1] != reserveDevice {
			return false
		}
	}
	return true
}

// take hands the ready reserve to a conversion in dir, nil when there is none.
// The reserve is in dir afterwards (moveInto). In any case a reserve is made
// ready for the next one, under root.
func (rs *reserves) take(path, dir, root string) *reserve {
	if root == "" {
		root = filepath.Dir(filepath.Dir(dir)) // the manager's: its root/session/run
	}
	rs.mu.Lock()
	if rs.refused {
		rs.mu.Unlock()
		return nil
	}
	r := rs.spare
	rs.spare = nil
	rs.mu.Unlock()
	if r != nil {
		select {
		case <-r.ready:
		default:
			// Still opening its card: no faster than a new process, and the
			// next one would wait for it as well.
			go r.discard()
			r = nil
		}
	}
	if r != nil && (!r.ok || r.moveInto(dir) != nil) {
		go r.discard() // its end would delay this seek
		r = nil
	}
	time.AfterFunc(reserveRefill, func() { rs.refill(path, root) })
	return r
}

// started and ended count the conversions on the card: the reserve goes
// reserveLinger after the last one.
func (rs *reserves) started() {
	rs.mu.Lock()
	rs.active++
	if rs.idle != nil {
		rs.idle.Stop()
		rs.idle = nil
	}
	rs.mu.Unlock()
}

func (rs *reserves) ended() {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if rs.active--; rs.active > 0 {
		return
	}
	rs.lingerLocked()
}

// lingerLocked gives the waiting reserve back reserveLinger from now if no
// conversion is on the card by then. rs.mu is held.
func (rs *reserves) lingerLocked() {
	if rs.idle != nil {
		rs.idle.Stop()
	}
	rs.idle = time.AfterFunc(reserveLinger, func() {
		rs.mu.Lock()
		r := rs.spare
		if rs.active == 0 {
			rs.spare = nil
		} else {
			r = nil
		}
		rs.mu.Unlock()
		if r != nil {
			r.discard()
		}
	})
}

func (rs *reserves) refill(path, root string) {
	if !reserveRoom() {
		return // the card full: a conversion more is worth more than a faster seek
	}
	rs.mu.Lock()
	if rs.spare != nil || rs.refused {
		rs.mu.Unlock()
		return
	}
	r, err := startReserve(path, root)
	if err != nil {
		rs.mu.Unlock()
		return
	}
	rs.spare = r
	rs.mu.Unlock()
	go func() {
		<-r.ready
		if r.ok {
			return
		}
		rs.mu.Lock()
		if rs.spare == r {
			rs.spare = nil
		}
		// No "pf_ready": a binary without the patch, or a card that does not
		// open. Either way, no more reserves from it.
		rs.refused = true
		rs.mu.Unlock()
		r.discard()
	}()
}

func startReserve(path, root string) (*reserve, error) {
	dir, err := os.MkdirTemp(root, ".reserve-")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, path, "-pf_reserve", "-loglevel", "error", "-init_hw_device", reserveDevice)
	cmd.Dir = dir
	cmd.Env = environment()
	if env := seedCUDACache(dir); len(env) > 0 {
		// Relative to its working folder, which the cache moves with when the
		// folder becomes a run's (moveInto): an absolute path would lead to
		// nothing, and every filter's kernels be compiled again (600 ms a
		// seek on the laptop's RTX).
		cmd.Env = append(cmd.Env, "CUDA_CACHE_PATH="+cudaCacheDir)
	}
	cmd.WaitDelay = stopGrace
	r := &reserve{cmd: cmd, cancel: cancel, dir: dir, ready: make(chan struct{}), stderr: &switchWriter{}}
	cmd.Cancel = func() error {
		r.mu.Lock()
		run := r.run
		r.mu.Unlock()
		if run == nil || run.replaced.Load() {
			return cmd.Process.Kill()
		}
		return terminate(cmd)
	}
	cmd.Stderr = r.stderr
	ctl, err := newReserveControl(cmd)
	if err != nil {
		cancel()
		_ = os.RemoveAll(dir)
		return nil, err
	}
	r.ctl = ctl
	setProcessOptions(cmd)
	stdout, err := cmd.StdoutPipe()
	if err == nil {
		err = cmd.Start()
	}
	ctl.started()
	if err != nil {
		ctl.close()
		cancel()
		_ = os.RemoveAll(dir)
		return nil, err
	}
	r.out = bufio.NewReader(stdout)
	go func() {
		line := make(chan string, 1)
		go func() {
			s, _ := r.out.ReadString('\n')
			line <- s
		}()
		select {
		case s := <-line:
			r.ok = strings.TrimSpace(s) == "pf_ready"
		case <-time.After(reserveReady):
		}
		close(r.ready)
	}()
	return r, nil
}

// discard ends a reserve nobody took, and its folder.
func (r *reserve) discard() {
	r.ctl.close()
	r.cancel()
	_ = r.cmd.Wait()
	_ = os.RemoveAll(r.dir)
}

// send gives the reserve its command: before and after around the input,
// extra environment, and on Unix the file to read. It returns the descriptor
// to follow for the read-ahead (nil: none).
func (r *reserve) send(spec transcoding.Spec, path string, before, after, env []string) (*os.File, error) {
	input, f, err := reserveInput(path, spec)
	if err != nil {
		return nil, err
	}
	toks := slices.Clone(env)
	if r.ctl.needsFolder() {
		toks = append(toks, "@cd="+r.cd)
	}
	toks = append(toks, "--")
	toks = append(toks, before...)
	toks = append(toks, input...)
	toks = append(toks, after...)
	var b strings.Builder
	for _, t := range toks {
		b.WriteString(t)
		b.WriteByte(0)
	}
	if err := r.ctl.send([]byte(b.String()), f); err != nil {
		if f != nil {
			f.Close()
		}
		return nil, err
	}
	return f, nil
}

// startReserved runs a conversion on a reserve: what start does after
// command, with the reserve's process.
func (e Engine) startReserved(ctx context.Context, res *reserve, rs *reserves, spec transcoding.Spec, before, after, env []string, start time.Duration, dir string) (transcoding.Run, error) {
	f, err := res.send(spec, e.Path, before, after, env)
	if err != nil {
		res.discard()
		return nil, err
	}
	stopReadAhead := func() {}
	if f != nil {
		stopReadAhead = e.ReadAhead.Follow(spec.Root, f)
		// The reserve has its own descriptor: the read-ahead's copy shares its
		// position, as command's does.
		defer f.Close()
	}
	r := &run{cancel: res.cancel, done: make(chan struct{}), start: start, cmd: res.cmd}
	if resizesInRun(spec) {
		r.reinit = filepath.Join(dir, reinitFile)
	}
	res.mu.Lock()
	res.run = r
	res.mu.Unlock()
	res.stderr.set(&r.stderr)
	// A reserve's processors were not chosen for it: it only counts.
	_, release := claimCPUs(spec)
	r.release = release
	rs.started()
	go func() {
		select {
		case <-ctx.Done():
			res.cancel()
		case <-r.done:
		}
	}()
	go func() {
		r.readProgress(res.out)
		err := res.cmd.Wait()
		stopReadAhead()
		release()
		if res.dir != res.cd {
			_ = os.RemoveAll(res.dir)
		}
		rs.ended()
		r.finish(err)
	}()
	return r, nil
}

// switchWriter sends a reserve's error output to its run's once taken.
type switchWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (s *switchWriter) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.w == nil {
		return len(p), nil
	}
	return s.w.Write(p)
}

func (s *switchWriter) set(w io.Writer) {
	s.mu.Lock()
	s.w = w
	s.mu.Unlock()
}

// wake makes a reserve ready ahead of a playback likely to come (a title's
// page opened), under root, and waits until it is or ctx ends. With none
// coming in reserveLinger, it is given back. It reports whether there is one.
func (rs *reserves) wake(ctx context.Context, path, root string) bool {
	rs.refill(path, root)
	rs.mu.Lock()
	r := rs.spare
	if r != nil && rs.active == 0 {
		rs.lingerLocked()
	}
	rs.mu.Unlock()
	if r == nil {
		return false
	}
	select {
	case <-r.ready:
		return r.ok
	case <-ctx.Done():
		return true
	}
}
