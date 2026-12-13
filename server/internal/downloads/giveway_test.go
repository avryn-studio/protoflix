package downloads

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"protoflix/server/internal/downloads/torrentwire"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/modules/protocol"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/yield"
)

// ADR 0068: a download goes slower while someone watches from outside, says so,
// and goes on at full speed when they stop; nothing fails, over one connection
// or several. The film watched as it arrives is not slowed.
func TestADownloadGivesWayToWhatIsWatched(t *testing.T) {
	body := make([]byte, 2*parallelBlock+4096)
	copy(body, []byte{0x1A, 0x45, 0xDF, 0xA3})
	for name, ranges := range map[string]bool{"several connections": true, "one connection": false} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			pace := yield.New(yield.Options{})
			e.s.o.Pace = pace
			base := serve(t, func(rw http.ResponseWriter, r *http.Request) {
				rw.Header().Set("Content-Type", "video/x-matroska")
				if ranges {
					http.ServeContent(rw, r, "Film.mkv", time.Time{}, bytes.NewReader(body))
					return
				}
				rw.Header().Set("Content-Length", strconv.Itoa(len(body)))
				_, _ = rw.Write(body)
			})
			d, err := e.s.Add(e.ctx, e.adult, Request{Kind: "url", Source: base + "/Film.mkv", Library: e.lib.ID})
			if err != nil {
				t.Fatal(err)
			}
			film := id.New()
			pace.Begin(yield.Watch{ID: film, Remote: true})
			go func() {
				time.Sleep(1500 * time.Millisecond)
				pace.End(film)
			}()
			slowed, at := false, time.Now()
			stop := make(chan struct{})
			go func() {
				defer close(stop)
				for time.Since(at) < 1400*time.Millisecond {
					if v := e.s.View(Download{ID: d.ID, State: Downloading, SourceKind: d.SourceKind}); v.Slowed {
						slowed = true
					}
					time.Sleep(20 * time.Millisecond)
				}
			}()
			pl, _ := json.Marshal(fetchPayload{DownloadID: id.Encode(id.Download, d.ID)})
			_, herr := e.s.handleFetch(e.ctx, jobs.Lease{Payload: pl, Attempt: 1, MaxAttempts: 8}, func(float64) {})
			took := time.Since(at)
			<-stop
			got := e.store.rows[d.ID]
			if herr != nil || got.State != Completed {
				t.Fatalf("%+v %v", got, herr)
			}
			if b, err := os.ReadFile(filepath.Join(e.root, filepath.FromSlash(got.ImportedAs))); err != nil || !bytes.Equal(b, body) {
				t.Fatalf("the file differs (%d bytes, %v)", len(b), err)
			}
			// 32 MiB at the 1 MiB/s of a start would take half a minute.
			if took < 1400*time.Millisecond || took > 12*time.Second || !slowed {
				t.Errorf("took %s, slowed %v", took, slowed)
			}
			if e.s.View(got).Slowed {
				t.Error("still said to be slowed once done")
			}
		})
	}
}

func TestTheFilmWatchedAsItArrivesIsNotSlowed(t *testing.T) {
	e := newEnv(t)
	pace := yield.New(yield.Options{})
	e.s.o.Pace = pace
	mine, other := id.New(), id.New()
	pace.Begin(yield.Watch{ID: id.New(), Remote: true, Arriving: mine})
	at := time.Now()
	for range 100 {
		e.s.holdBack(context.Background(), mine, 256<<10)
	}
	if took := time.Since(at); took > 500*time.Millisecond {
		t.Errorf("held for %s", took)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	for ctx.Err() == nil {
		e.s.holdBack(ctx, other, 256<<10)
	}
	if !e.s.slowed(Download{ID: other, State: Downloading}) || e.s.slowed(Download{ID: mine, State: Downloading}) {
		t.Error("the other one is slowed, not the film watched")
	}
}

type pacedProgram struct {
	*fakeProgram
	mu    sync.Mutex
	paces []torrentwire.PaceRequest
	old   bool
}

func (p *pacedProgram) Call(ctx context.Context, method string, params, result any) error {
	if method == torrentwire.MethodPace {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.paces = append(p.paces, params.(torrentwire.PaceRequest))
		if p.old {
			return &protocol.Error{Code: protocol.CodeUnknown}
		}
		return nil
	}
	return p.fakeProgram.Call(ctx, method, params, result)
}

func TestTheTorrentModuleIsToldItsPace(t *testing.T) {
	e := newEnv(t)
	pace := yield.New(yield.Options{})
	e.s.o.Pace = pace
	p := &pacedProgram{fakeProgram: &fakeProgram{dir: t.TempDir()}}
	torrent, film := id.New(), id.New()
	follow := torrentPace{s: e.s, m: p, sent: torrentwire.PaceRequest{Down: -1}, done: -1}
	tell := func(done int64) { follow.follow(e.ctx, torrent, torrentwire.Status{Done: done}) }
	tell(0)
	tell(10 << 20)
	if len(p.paces) != 1 || p.paces[0] != (torrentwire.PaceRequest{}) {
		t.Fatalf("with nobody watching: %+v", p.paces)
	}
	pace.Begin(yield.Watch{ID: film, Remote: true})
	tell(20 << 20)
	if len(p.paces) != 2 || p.paces[1].Down <= 0 || p.paces[1].Up <= 0 {
		t.Fatalf("someone watches from outside: %+v", p.paces)
	}
	pace.End(film)
	tell(30 << 20)
	if len(p.paces) != 3 || p.paces[2] != (torrentwire.PaceRequest{}) {
		t.Fatalf("given back: %+v", p.paces)
	}
	pace.Begin(yield.Watch{ID: film, Remote: true, Arriving: torrent})
	tell(40 << 20)
	if last := p.paces[len(p.paces)-1]; last.Down != 0 || last.Up <= 0 {
		t.Fatalf("the film watched comes by this torrent: %+v", last)
	}
	// A module from before: asked once, then left alone.
	p.old, p.paces = true, nil
	follow.again()
	tell(0)
	tell(1)
	if len(p.paces) != 1 {
		t.Errorf("asked %d times", len(p.paces))
	}
}
