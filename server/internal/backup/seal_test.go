package backup

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The web's test (recoveryKey.test.ts) holds the same key: both sides must
// write and check it alike.
const vectorKey = "PFR1-000G-40R4-0M30-E209-185G-R38E-1W81-24GK-VZX4"

func testKey(b byte) string {
	var s [recoveryBytes]byte
	for i := range s {
		s[i] = b + byte(i)
	}
	return FormatRecoveryKey(s)
}

func sealedBytes(t *testing.T, key string, plain []byte) []byte {
	t.Helper()
	k, err := ParseRecoveryKey(key)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	w, err := Seal(&out, k.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	for p := plain; len(p) > 0; { // odd pieces, not the chunks' size
		n := min(len(p), 7777)
		if _, err := w.Write(p[:n]); err != nil {
			t.Fatal(err)
		}
		p = p[n:]
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func opened(key string, sealed []byte) ([]byte, error) {
	k, err := ParseRecoveryKey(key)
	if err != nil {
		return nil, err
	}
	r, err := Open(bytes.NewReader(sealed), k)
	if err != nil {
		return nil, err
	}
	return io.ReadAll(r)
}

func TestRecoveryKey(t *testing.T) {
	if got := testKey(0); got != vectorKey {
		t.Fatalf("the shared key is written %q", got)
	}
	k, err := ParseRecoveryKey(vectorKey)
	if err != nil {
		t.Fatal(err)
	}
	// As a person types it: spaces, lower case, O for 0, l for 1.
	typed := strings.ToLower(strings.ReplaceAll(vectorKey, "-", " "))
	typed = strings.ReplaceAll(strings.Replace(typed, "0", "o", 3), " 1", " l")
	again, err := ParseRecoveryKey(typed)
	if err != nil || KeyID(again.PublicKey()) != KeyID(k.PublicKey()) {
		t.Fatalf("typed by hand: %v", err)
	}
	for _, bad := range []string{"", "PFR1", vectorKey[:len(vectorKey)-1], strings.Replace(vectorKey, "185G", "158G", 1), strings.Replace(vectorKey, "R38E", "R39E", 1), "PFR2" + vectorKey[4:]} {
		if _, err := ParseRecoveryKey(bad); !errors.Is(err, ErrBadRecoveryKey) {
			t.Errorf("%q accepted: %v", bad, err)
		}
	}
}

func TestSealOpensAndSeesEveryChange(t *testing.T) {
	key := testKey(1)
	for _, size := range []int{0, 1, chunkSize - 1, chunkSize, chunkSize + 1, 3*chunkSize + 5} {
		plain := make([]byte, size)
		_, _ = rand.Read(plain)
		sealed := sealedBytes(t, key, plain)
		if got, err := opened(key, sealed); err != nil || !bytes.Equal(got, plain) {
			t.Fatalf("size %d: %v", size, err)
		}
		if size > 64 && bytes.Contains(sealed, plain[:64]) {
			t.Fatal("clear text in the file")
		}
	}

	plain := make([]byte, 3*chunkSize)
	_, _ = rand.Read(plain)
	good := sealedBytes(t, key, plain)
	full := chunkSize + 16
	chunk := func(b []byte, n int) []byte { return b[headerSize+n*full : headerSize+(n+1)*full] }
	for name, change := range map[string]func([]byte) []byte{
		"a bit of the file key": func(b []byte) []byte { b[prefixSize+3] ^= 1; return b },
		"a bit of a chunk":      func(b []byte) []byte { b[headerSize+full+9] ^= 1; return b },
		"a bit of the last tag": func(b []byte) []byte { b[len(b)-1] ^= 1; return b },
		"cut in a chunk":        func(b []byte) []byte { return b[:len(b)-100] },
		"cut between chunks":    func(b []byte) []byte { return b[:headerSize+2*full] },
		"cut after the header":  func(b []byte) []byte { return b[:headerSize] },
		"cut in the header":     func(b []byte) []byte { return b[:headerSize-4] },
		"bytes added":           func(b []byte) []byte { return append(b, 1, 2, 3) },
		"chunks exchanged": func(b []byte) []byte {
			first := bytes.Clone(chunk(b, 0))
			copy(chunk(b, 0), chunk(b, 1))
			copy(chunk(b, 1), first)
			return b
		},
	} {
		if _, err := opened(key, change(bytes.Clone(good))); !errors.Is(err, ErrDamaged) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := opened(testKey(2), good); !errors.Is(err, ErrWrongKey) {
		t.Errorf("another key: %v", err)
	}
	if _, err := opened(key, []byte("SQLite format 3\x00, and what follows it in a database file, longer than a header would be, by far, and more, and more")); !errors.Is(err, ErrNotBackup) {
		t.Errorf("not a backup: %v", err)
	}
	newer := bytes.Clone(good)
	newer[len(magic)] = 2
	if _, err := opened(key, newer); !errors.Is(err, ErrNewFormat) {
		t.Errorf("a newer format: %v", err)
	}
}

func write(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestArchiveRefusesNamesThatLeaveTheFolder(t *testing.T) {
	k, _ := ParseRecoveryKey(testKey(1))
	data := t.TempDir()
	write(t, filepath.Join(data, "snap"), "db")
	for _, name := range []string{"../out", "/abs", "a/../../out", "a//b"} {
		var out bytes.Buffer
		if _, err := WriteArchive(t.Context(), &out, k.PublicKey(), Manifest{}, Source{DataDir: data, Database: name, Snapshot: filepath.Join(data, "snap")}); err != nil {
			t.Fatal(err)
		}
		if _, _, err := ReadArchive(t.Context(), &out, k, t.TempDir()); !errors.Is(err, ErrDamaged) {
			t.Errorf("%q: %v", name, err)
		}
	}
}

func TestPutInPlaceKeepsWhatWasThereAndUndoes(t *testing.T) {
	data := t.TempDir()
	write(t, filepath.Join(data, "db"), "old")
	write(t, filepath.Join(data, "db-wal"), "old wal")
	write(t, filepath.Join(data, "modules", "x"), "old module")
	write(t, filepath.Join(data, "cache", "x"), "cache")
	stage := filepath.Join(data, StagePrefix+"1")
	write(t, filepath.Join(stage, "db"), "new")
	write(t, filepath.Join(stage, "modules", "y"), "new module")
	before, err := PutInPlace(stage, data, []string{"db-wal"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(data, "db")) != "new" || read(t, filepath.Join(data, "modules", "y")) != "new module" || read(t, filepath.Join(data, "cache", "x")) != "cache" {
		t.Fatal("not in place")
	}
	if _, err := os.Stat(filepath.Join(data, "db-wal")); err == nil {
		t.Fatal("the old journal outlives its database")
	}
	if read(t, filepath.Join(before, "db")) != "old" || read(t, filepath.Join(before, "db-wal")) != "old wal" || read(t, filepath.Join(before, "modules", "x")) != "old module" {
		t.Fatal("what was there is not kept")
	}
	base := time.Now().UTC()
	for i := range 5 {
		write(t, filepath.Join(data, BeforePrefix+base.Add(time.Duration(i+1)*time.Hour).Format(stampFormat), "db"), "x")
	}
	PruneBefore(data)
	if left, _ := filepath.Glob(filepath.Join(data, BeforePrefix+"*")); len(left) != KeepBefore {
		t.Fatalf("%d folders kept", len(left))
	}
}

func archive(t *testing.T, server string, at time.Time, content string) Archive {
	t.Helper()
	p := filepath.Join(t.TempDir(), "a")
	write(t, p, content)
	sum, size, err := hashFile(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	return Archive{Path: p, Name: backupName(server, at), Size: size, SHA256: sum}
}

func TestFolder(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	f := &Folder{Path: dir, Mark: "aaaaaaaa"}
	a := archive(t, "aaaaaaaa", time.Now(), "content")

	// A disk that is not plugged in leaves an empty folder: nothing goes there.
	if err := f.Put(ctx, a); ReasonOf(err, "") != FolderNotMounted {
		t.Fatalf("without its marker: %v", err)
	}
	if err := f.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, backupName("aaaaaaaa", time.Unix(0, 0))+".partial"), "cut")
	if err := f.Put(ctx, a); err != nil {
		t.Fatal(err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*.partial")); len(left) != 0 {
		t.Fatalf("left: %v", left)
	}
	// An archive altered after it was made is seen when the copy is read back.
	bad := archive(t, "aaaaaaaa", time.Now().Add(time.Hour), "content")
	bad.SHA256[0] ^= 1
	if err := f.Put(ctx, bad); ReasonOf(err, "") != VerifyFailed {
		t.Fatalf("altered: %v", err)
	}
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if err := f.Put(stopped, archive(t, "aaaaaaaa", time.Now().Add(2*time.Hour), "content")); !errors.Is(err, context.Canceled) {
		t.Fatalf("stopped: %v", err)
	}
	write(t, filepath.Join(dir, backupName("bbbbbbbb", time.Now())), "another server's")
	write(t, filepath.Join(dir, "holidays.jpg"), "a photo")
	list, err := f.List(ctx, ServerPrefix("aaaaaaaa"))
	if err != nil || len(list) != 1 || list[0].Name != a.Name {
		t.Fatalf("list: %v %v", list, err)
	}
	if err := f.Remove(ctx, "holidays.jpg"); err == nil {
		t.Fatal("a file that is not a backup was removed")
	}
	if err := (&Folder{Path: filepath.Join(dir, "nope"), Mark: "aaaaaaaa"}).Prepare(ctx); ReasonOf(err, "") != FolderMissing {
		t.Fatalf("missing: %v", err)
	}
	data := t.TempDir()
	for _, p := range []string{"relative", "", data, filepath.Join(data, "backups")} {
		if _, err := CheckFolder(p, data); ReasonOf(err, "") != FolderInvalid {
			t.Errorf("%q: %v", p, err)
		}
	}
}
