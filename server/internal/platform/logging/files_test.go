package logging

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range es {
		out = append(out, e.Name())
	}
	return out
}

// The lines of the journal land in the files too, in JSON, even when the
// journal is in text; a full file is set aside and compressed, and Tail
// reads across both.
func TestTheLogGoesToFilesAndTurns(t *testing.T) {
	dir := t.TempDir()
	c := &clock{t: time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)}
	fs, err := OpenFiles(FileOptions{Dir: dir, MaxSize: 4 << 10, Now: c.now})
	if err != nil {
		t.Fatal(err)
	}
	var journal bytes.Buffer
	log := NewWith(&journal, Options{Format: "text", Files: fs})
	if FilesOf(log) != fs {
		t.Fatal("FilesOf does not give the files back")
	}
	for i := range 100 {
		log.Info("line", slog.Int("n", i))
		c.add(time.Millisecond)
	}
	if err := fs.Close(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(journal.String(), "msg=line n=99") {
		t.Fatalf("journal: %q", journal.String()[:100])
	}
	ns := names(t, dir)
	gz := 0
	for _, n := range ns {
		if strings.HasSuffix(n, ".log.gz") {
			gz++
		} else if n != "protoflix.log" {
			t.Fatalf("left in the folder: %v", ns)
		}
	}
	if gz == 0 {
		t.Fatalf("nothing set aside: %v", ns)
	}
	fs2, err := OpenFiles(FileOptions{Dir: dir, MaxSize: 4 << 10, Now: c.now})
	if err != nil {
		t.Fatal(err)
	}
	defer fs2.Close()
	lines, err := fs2.Tail(60, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 60 {
		t.Fatalf("%d lines", len(lines))
	}
	for i, l := range lines {
		var rec struct {
			Msg string `json:"msg"`
			N   int    `json:"n"`
		}
		if err := json.Unmarshal([]byte(l), &rec); err != nil || rec.Msg != "line" || rec.N != 40+i {
			t.Fatalf("line %d: %s (%v)", i, l, err)
		}
	}
	// The byte cap keeps the latest lines.
	short, _ := fs2.Tail(60, 300)
	if len(short) == 0 || len(short) > 5 || !strings.Contains(short[len(short)-1], `"n":99`) {
		t.Fatalf("capped tail: %v", short)
	}
}

// A day-old file is set aside at the next line; files older than Keep go,
// and the oldest go when the folder holds more than MaxTotal.
func TestOldLogFilesGo(t *testing.T) {
	dir := t.TempDir()
	c := &clock{t: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)}
	// Files left by an earlier run: one too old, one plain (not compressed).
	old := filepath.Join(dir, "protoflix-20261101-100000.000.log.gz")
	os.WriteFile(old, []byte("x"), 0o640)
	os.Chtimes(old, c.t.Add(-20*24*time.Hour), c.t.Add(-20*24*time.Hour))
	plain := filepath.Join(dir, "protoflix-20261130-100000.000.log")
	os.WriteFile(plain, []byte(`{"msg":"before"}`+"\n"), 0o640)
	os.Chtimes(plain, c.t.Add(-time.Hour), c.t.Add(-time.Hour))
	fs, err := OpenFiles(FileOptions{Dir: dir, MaxSize: 1 << 20, MaxTotal: 2 << 20, Now: c.now})
	if err != nil {
		t.Fatal(err)
	}
	fs.Write([]byte(`{"msg":"one"}` + "\n"))
	c.add(25 * time.Hour)
	fs.Write([]byte(`{"msg":"two"}` + "\n"))
	fs.Close()
	ns := strings.Join(names(t, dir), " ")
	if strings.Contains(ns, "20261101") || strings.Contains(ns, "20261130-100000.000.log ") || !strings.Contains(ns, "20261130-100000.000.log.gz") {
		t.Fatalf("folder: %s", ns)
	}
	if strings.Count(ns, ".log.gz") != 2 {
		t.Fatalf("the day-old file was not set aside: %s", ns)
	}
	fs, _ = OpenFiles(FileOptions{Dir: dir, Now: c.now})
	lines, _ := fs.Tail(10, 1<<20)
	fs.Close()
	if fmt.Sprint(lines) != `[{"msg":"before"} {"msg":"one"} {"msg":"two"}]` {
		t.Fatalf("tail: %v", lines)
	}

	// Over the total: the oldest go first.
	dir = t.TempDir()
	for i := range 5 {
		p := filepath.Join(dir, fmt.Sprintf("protoflix-2026113%d-100000.000.log.gz", i))
		os.WriteFile(p, bytes.Repeat([]byte("x"), 1<<20), 0o640)
		os.Chtimes(p, c.t, c.t)
	}
	fs, _ = OpenFiles(FileOptions{Dir: dir, MaxSize: 1 << 20, MaxTotal: 2 << 20, Now: c.now})
	fs.Close()
	if got := strings.Join(names(t, dir), " "); got != "protoflix-20261133-100000.000.log.gz protoflix-20261134-100000.000.log.gz protoflix.log" {
		t.Fatalf("over the total: %s", got)
	}
}

// A folder that cannot hold the files does not stop the journal.
func TestAFileThatFailsLeavesTheJournal(t *testing.T) {
	dir := t.TempDir()
	fs, err := OpenFiles(FileOptions{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	fs.Close() // every write now fails
	var journal bytes.Buffer
	log := NewWith(&journal, Options{Files: fs})
	log.Error("still written")
	if !strings.Contains(journal.String(), "still written") {
		t.Fatal("the journal lost the line")
	}
}

// A line of a request its client gave up is kept for the admin, but not
// counted as the server's own trouble.
func TestAClientThatLeftIsNotCounted(t *testing.T) {
	recent := NewRecent(0, 0)
	log := NewWith(&bytes.Buffer{}, Options{Recent: recent})
	req := WithCorrelationID(context.Background(), "c1")
	gone, cancel := context.WithCancel(req)
	cancel()
	for _, l := range []struct {
		ctx context.Context
		err error
	}{
		{gone, errors.New("tmdb: lost")},
		{req, fmt.Errorf("get: %w", context.Canceled)},
		{req, fmt.Errorf("write: %w", syscall.EPIPE)},
		{context.Background(), fmt.Errorf("write: %w", syscall.EPIPE)}, // no request: the server's own
		{req, errors.New("bad answer")},
	} {
		log.ErrorContext(l.ctx, "artwork failed", slog.Any("error", l.err))
	}
	g := recent.Snapshot(slog.LevelError).Groups
	if len(g) != 1 || g[0].Count != 5 || g[0].Counted != 2 {
		t.Fatalf("groups: %+v", g)
	}
}
