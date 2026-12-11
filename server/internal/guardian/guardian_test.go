package guardian

import (
	"bytes"
	"context"
	"crypto/sha256"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
)

// The read rate is capped.
func TestThrottleRate(t *testing.T) {
	if testing.Short() {
		t.Skip("reads for about a second")
	}
	p := filepath.Join(t.TempDir(), "f")
	data := bytes.Repeat([]byte("x"), 12<<20)
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rd := &throttle{s: New(Options{}), rate: 8 << 20}
	start := time.Now()
	sum, err := rd.sum(context.Background(), f)
	if err != nil {
		t.Fatal(err)
	}
	want := sha256.Sum256(data)
	if !bytes.Equal(sum, want[:]) {
		t.Fatal("wrong sum")
	}
	// 12 MiB at 8 MiB/s: the first chunk is free, the other two wait.
	if d := time.Since(start); d < 900*time.Millisecond {
		t.Fatalf("read in %v: not capped", d)
	}
}

// While someone watches, the guardian waits.
func TestThrottlePausesWhileBusy(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(p, []byte("content"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	s := New(Options{})
	var asked atomic.Int32
	s.SetBusy(func(context.Context) (bool, error) { return asked.Add(1) == 1, nil })
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	rd := &throttle{s: s}
	if _, err := rd.sum(ctx, f); err == nil {
		t.Fatal("read while someone was watching")
	}
	if !s.Pass().Paused {
		t.Fatal("pause not shown")
	}
}

// fakeStore keeps checksums and events in memory.
type fakeStore struct {
	Store
	sums   map[id.ID]Checksum
	events []Event
}

func (f *fakeStore) SaveChecksum(_ context.Context, c Checksum) error {
	f.sums[c.FileID] = c
	return nil
}
func (f *fakeStore) AddEvent(_ context.Context, e Event) error {
	f.events = append(f.events, e)
	return nil
}
func (f *fakeStore) OpenEvent(_ context.Context, kind string, fileID, _ *id.ID) (Event, bool, error) {
	for _, e := range f.events {
		if e.Kind == kind && e.ResolvedAt == nil && e.FileID != nil && fileID != nil && *e.FileID == *fileID {
			return e, true, nil
		}
	}
	return Event{}, false, nil
}
func (f *fakeStore) Resolve(context.Context, []string, *id.ID, *id.ID, time.Time) (int, error) {
	return 0, nil
}

// A content change that moved ctime was written by a program: a warning,
// not a corruption. Without a ctime change, it is a corruption.
func TestRewrittenOrCorrupted(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "film.mkv"), []byte("new content"), 0o644); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(filepath.Join(dir, "film.mkv"))
	if err != nil {
		t.Fatal(err)
	}
	ctime := ctimeOf(fi)
	for _, tc := range []struct {
		name    string
		refCtim int64
		want    outcome
		kind    string
	}{
		{"same ctime", ctime, outCorrupted, EventCorrupted},
		{"ctime moved", ctime + 1, outRewritten, EventRewritten},
	} {
		if tc.want == outRewritten && ctime == 0 {
			continue // no ctime on this system: only the corruption case holds
		}
		st := &fakeStore{sums: map[id.ID]Checksum{}}
		s := New(Options{Store: st, RateMiB: 100})
		old := sha256.Sum256([]byte("old content"))
		fileID := id.New()
		ref := &Checksum{FileID: fileID, Digest: old[:], Size: fi.Size(), MTimeNs: fi.ModTime().UnixNano(), CTimeNs: tc.refCtim, State: StateOK}
		got, err := s.check(context.Background(), &throttle{s: s}, Candidate{FileID: fileID, Root: dir, RelPath: "film.mkv", Size: fi.Size(), Ref: ref})
		if err != nil {
			t.Fatal(err)
		}
		if got != tc.want || len(st.events) != 1 || st.events[0].Kind != tc.kind {
			t.Fatalf("%s: outcome %d, events %+v", tc.name, got, st.events)
		}
		if tc.want == outCorrupted {
			saved := st.sums[fileID]
			if saved.State != StateMismatch || !bytes.Equal(saved.Digest, old[:]) || len(saved.SeenDigest) != 32 {
				t.Fatalf("corruption must keep the reference: %+v", saved)
			}
		}
	}
}

func lf(source id.ID, version *id.ID, item, root id.ID, title string, digest string) LossFile {
	f := LossFile{FileID: id.New(), SourceID: source, Size: 10, VersionID: version, ItemID: &item, RootID: &root, RootTitle: title, RootKind: "movie"}
	if digest != "" {
		d := sha256.Sum256([]byte(digest))
		f.Digest = d[:]
	}
	return f
}

// What a disk's death costs: copies by version or by sum, a version lost
// beside another kept, a redundant volume, a series counted by episodes.
func TestComputeLoss(t *testing.T) {
	srcA, srcB, srcR := id.New(), id.New(), id.New()
	diskA, diskB, diskR1, diskR2 := id.New(), id.New(), id.New(), id.New()
	links := []SourceLink{{SourceID: srcA, DiskID: diskA}, {SourceID: srcB, DiskID: diskB},
		{SourceID: srcR, DiskID: diskR1, Redundant: true}, {SourceID: srcR, DiskID: diskR2, Redundant: true}}
	heat, alien, ronin, series, ep1, ep2, mirror := id.New(), id.New(), id.New(), id.New(), id.New(), id.New(), id.New()
	vHeat, vHeat4K, vRonin := id.New(), id.New(), id.New()
	files := []LossFile{
		lf(srcA, &vHeat, heat, heat, "Heat", "heat"),
		lf(srcB, &vHeat4K, heat, heat, "Heat", "heat 4k"), // another version: Heat is weakened, not lost
		lf(srcA, nil, alien, alien, "Alien", "alien"),
		lf(srcB, nil, alien, alien, "Alien", "alien"), // same sum: a copy
		lf(srcA, &vRonin, ronin, ronin, "Ronin", ""),
		lf(srcA, nil, ep1, series, "Les Revenants", ""),
		lf(srcA, nil, ep2, series, "Les Revenants", ""),
		lf(srcR, nil, mirror, mirror, "Sur RAID", ""),
		{FileID: id.New(), SourceID: srcA, Size: 3}, // an extra
	}
	r := computeLoss(files, links)
	a := r[diskA]
	if a.Files != 6 || a.Lost != 3 || a.Weakened != 1 || a.Protected != 1 || a.OtherFiles != 1 || a.OtherBytes != 3 {
		t.Fatalf("disk A: %+v", a.LossSummary)
	}
	if len(a.LostWorks) != 2 || a.LostWorks[0].Title != "Les Revenants" || a.LostWorks[0].Lost != 2 || a.LostWorks[1].Title != "Ronin" {
		t.Fatalf("lost works: %+v", a.LostWorks)
	}
	if len(a.WeakenedWorks) != 1 || a.WeakenedWorks[0].Title != "Heat" {
		t.Fatalf("weakened: %+v", a.WeakenedWorks)
	}
	if b := r[diskB]; b.Lost != 0 || b.Weakened != 1 || b.Protected != 1 {
		t.Fatalf("disk B: %+v", b.LossSummary)
	}
	if raid := r[diskR1]; raid.Files != 1 || raid.Lost != 0 || raid.Protected != 1 || raid.LostBytes != 0 {
		t.Fatalf("redundant volume: %+v", raid.LossSummary)
	}
}

func TestParseSmart(t *testing.T) {
	report := []byte(`{"smartctl":{"exit_status":0},"device":{"name":"/dev/sdb","type":"sat"},"model_name":"WDC WD40EFRX",
	"serial_number":"WD-WCC4E1234567","local_time":{"time_t":1794000000},"smart_status":{"passed":true},
	"temperature":{"current":34},"power_on_time":{"hours":21000},
	"ata_smart_attributes":{"table":[{"id":5,"raw":{"value":8}},{"id":197,"raw":{"value":0}},{"id":198,"raw":{"value":0}},{"id":9,"raw":{"value":21000}}]}}`)
	s, ok := parseSmart(report, time.Now())
	if !ok || s.Passed == nil || !*s.Passed || *s.TemperatureC != 34 || *s.Reallocated != 8 || *s.Pending != 0 || s.At.Unix() != 1794000000 {
		t.Fatalf("ata: %+v", s)
	}
	d := Disk{Key: "id:ata-WDC_WD40EFRX_WD-WCC4E1234567", Name: "sdc"}
	if (smartReports{s}).find(d) != s {
		t.Fatal("not matched by serial after a reboot renamed the disk")
	}
	if detail, worse := degrading(s, nil); detail != "reallocated: 8" || worse {
		t.Fatalf("first read: %q %v", detail, worse)
	}
	more := *s
	more.Reallocated = ptr(int64(12))
	if detail, worse := degrading(&more, s); !worse || detail != "reallocated: 8 → 12" {
		t.Fatalf("worse: %q %v", detail, worse)
	}

	usb := []byte(`{"smartctl":{"exit_status":2,"messages":[{"string":"/dev/sda: Unknown USB bridge [0x1234:0x5678]","severity":"error"}]},
	"device":{"name":"/dev/sda"}}`)
	if s, ok := parseSmart(usb, time.Now()); !ok || s.Passed != nil || s.Unavailable == "" {
		t.Fatalf("usb bridge: %+v", s)
	}
	// A disk the helper found asleep keeps its report, touched: older than
	// 48 h, it is not stale (deploy/smart, 2026-12-11).
	dir := t.TempDir()
	f := filepath.Join(dir, "sdb.json")
	if err := os.WriteFile(f, report, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(f, time.Now(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if rs := readSmart(dir); len(rs) != 1 || rs[0].At.Unix() != 1794000000 || time.Since(rs[0].lastLook()) > time.Minute {
		t.Fatalf("touched report: %+v", rs)
	}
	// The helper's own pass-through commands are taken off the kernel's
	// count, for this boot only.
	was := bootID
	bootID = func() string { return "b1" }
	t.Cleanup(func() { bootID = was })
	_ = os.WriteFile(filepath.Join(dir, "sdb.ioerr-own"), []byte("b1 7\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "sdc.ioerr-own"), []byte("b0 9\n"), 0o644)
	own := readOwnErrors(dir)
	if own["sdb"] != 7 || own["sdc"] != 0 || *withoutOwn(ptr(int64(491)), own["sdb"]) != 484 || *withoutOwn(ptr(int64(3)), 7) != 0 || withoutOwn(nil, 7) != nil {
		t.Fatalf("own errors: %v", own)
	}
	nvme := []byte(`{"device":{"name":"/dev/nvme0"},"smart_status":{"passed":false},
	"nvme_smart_health_information_log":{"media_errors":3,"percentage_used":104}}`)
	if s, ok := parseSmart(nvme, time.Now()); !ok || *s.Passed || *s.MediaErrors != 3 || *s.PercentUsed != 104 {
		t.Fatalf("nvme: %+v", s)
	}
}
