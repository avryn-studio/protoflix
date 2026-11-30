package transcoding_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/transcoding"
)

// pickyEngine has a hardware chain that fails, and remembers what it was asked.
type pickyEngine struct {
	aheadEngine
	soft   bool
	err    error
	asked  []transcoding.VideoEncode
	unread bool
}

func (e *pickyEngine) Start(ctx context.Context, spec transcoding.Spec, dir string) (transcoding.Run, error) {
	if spec.Encode != nil {
		e.asked = append(e.asked, *spec.Encode)
		if e.unread {
			return nil, transcoding.ErrUnreadable
		}
		if spec.Encode.Hardware != "" {
			return nil, e.err
		}
	}
	return e.aheadEngine.Start(ctx, spec, dir)
}

func (e *pickyEngine) Hardware(context.Context) transcoding.Hardware {
	return transcoding.Hardware{Name: "gs101", SoftToneMap: e.soft}
}

func fallbackManager(t *testing.T, e *pickyEngine) *transcoding.Manager {
	t.Helper()
	m, err := transcoding.NewManager(e, transcoding.Options{Dir: filepath.Join(t.TempDir(), "t"), Free: func(string) (int64, bool) { return 1 << 40, true }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Shutdown)
	return m
}

func TestAFailingHardwareChainFallsBackToSoftware(t *testing.T) {
	e := &pickyEngine{soft: true, err: transcoding.ErrFailed}
	m := fallbackManager(t, e)
	sid := id.New()
	spec := transcoding.Spec{VideoIndex: 0, Encode: &transcoding.VideoEncode{Width: 1920, Height: 1080, ToneMap: true, HWDecode: true}}
	if err := m.Start(context.Background(), sid, spec); err != nil {
		t.Fatal(err)
	}
	if len(e.asked) != 2 {
		t.Fatalf("asked: %+v", e.asked)
	}
	if first := e.asked[0]; first.Hardware != "gs101" || !first.HWDecode || first.SoftToneMap {
		t.Fatalf("first: %+v", first)
	}
	if second := e.asked[1]; second.Hardware != "" || second.HWDecode || !second.ToneMap || !second.SoftToneMap {
		t.Fatalf("second: %+v", second)
	}
	in, ok := m.Info(sid)
	if !ok || !in.SoftwareFallback {
		t.Fatalf("info: %+v", in)
	}
}

func TestNoFallbackWhereItCouldNotHelp(t *testing.T) {
	spec := transcoding.Spec{VideoIndex: 0, Encode: &transcoding.VideoEncode{Width: 1920, Height: 1080}}
	// A file that cannot be read fails the same way in software.
	e := &pickyEngine{unread: true}
	if err := fallbackManager(t, e).Start(context.Background(), id.New(), spec); !errors.Is(err, transcoding.ErrUnreadable) || len(e.asked) != 1 {
		t.Fatalf("unreadable: %v, %+v", err, e.asked)
	}
	// HDR without tone mapping on the processor: nothing to fall back on.
	e = &pickyEngine{err: transcoding.ErrFailed}
	hdr := transcoding.Spec{VideoIndex: 0, Encode: &transcoding.VideoEncode{Width: 1920, Height: 1080, ToneMap: true}}
	if err := fallbackManager(t, e).Start(context.Background(), id.New(), hdr); !errors.Is(err, transcoding.ErrFailed) || len(e.asked) != 1 {
		t.Fatalf("hdr: %v, %+v", err, e.asked)
	}
	// A copy has no hardware to leave.
	e = &pickyEngine{err: transcoding.ErrFailed}
	m := fallbackManager(t, e)
	sid := id.New()
	if err := m.Start(context.Background(), sid, transcoding.Spec{VideoIndex: 0}); err != nil {
		t.Fatal(err)
	}
	if in, _ := m.Info(sid); in.SoftwareFallback {
		t.Fatalf("copy: %+v", in)
	}
}
