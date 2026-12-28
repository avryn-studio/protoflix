package repo

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type keys struct {
	rootPub                  ed25519.PublicKey
	root, release, index, xx ed25519.PrivateKey
}

func newKeys(t *testing.T) keys {
	t.Helper()
	gen := func() (ed25519.PublicKey, ed25519.PrivateKey) {
		pub, priv, err := ed25519.GenerateKey(nil)
		if err != nil {
			t.Fatal(err)
		}
		return pub, priv
	}
	var k keys
	k.rootPub, k.root = gen()
	_, k.release = gen()
	_, k.index = gen()
	_, k.xx = gen()
	return k
}

func pub(k ed25519.PrivateKey) string { return FormatKey(k.Public().(ed25519.PublicKey)) }

func (k keys) rootDoc(t *testing.T, version uint64, revoked ...string) []byte {
	t.Helper()
	b, err := SignRoot(Root{Version: version, ReleaseKeys: []string{pub(k.release)}, IndexKeys: []string{pub(k.index)}, RevokedKeys: revoked}, k.root)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func release(seq uint64) Release {
	d := strings.Repeat("ab", 32)
	return Release{ID: "demo.mod", Sequence: seq, Version: "1.0", Definition: json.RawMessage(`{"id":"demo.mod"}`),
		Platforms: map[string]Artifact{"linux/amd64": {Size: 10, SHA256: d, Tree: d}, "windows/amd64": {Size: 10, SHA256: d, Tree: d}}}
}

func TestChainOfTrust(t *testing.T) {
	k := newKeys(t)
	now := time.Date(2026, 11, 7, 0, 0, 0, 0, time.UTC)
	root, err := OpenRoot(k.rootDoc(t, 3), k.rootPub, 3)
	if err != nil {
		t.Fatal(err)
	}
	relDoc, err := SignRelease(release(5), k.release)
	if err != nil {
		t.Fatal(err)
	}
	rel, err := root.OpenRelease(relDoc)
	if err != nil || rel.Sequence != 5 {
		t.Fatalf("release: %+v %v", rel, err)
	}
	ixDoc, err := SignIndex(Index{Version: 9, Expires: now.Add(time.Hour), Releases: []json.RawMessage{relDoc}}, k.index)
	if err != nil {
		t.Fatal(err)
	}
	if ix, err := root.OpenIndex(ixDoc, 9, now); err != nil || len(ix.Releases) != 1 {
		t.Fatalf("index: %v", err)
	}

	for name, check := range map[string]func() error{
		"root signed by another key": func() error {
			b, _ := SignRoot(Root{Version: 9}, k.xx)
			_, err := OpenRoot(b, k.rootPub, 0)
			return wantIs(err, ErrSignature)
		},
		"root older than seen": func() error {
			_, err := OpenRoot(k.rootDoc(t, 2), k.rootPub, 3)
			return wantIs(err, ErrRollback)
		},
		"index older than seen": func() error {
			_, err := root.OpenIndex(ixDoc, 10, now)
			return wantIs(err, ErrRollback)
		},
		"index that never ends": func() error {
			b, _ := SignIndex(Index{Version: 10, Expires: now.Add(MaxIndexLife + time.Hour)}, k.index)
			_, err := root.OpenIndex(b, 0, now)
			if err == nil {
				return errors.New("accepted")
			}
			return nil
		},
		"expired index": func() error {
			_, err := root.OpenIndex(ixDoc, 9, now.Add(time.Hour))
			return wantIs(err, ErrExpired)
		},
		"release signed by the index key": func() error {
			b, _ := SignRelease(release(6), k.index)
			_, err := root.OpenRelease(b)
			return wantIs(err, ErrSignature)
		},
		"index signed by the release key": func() error {
			b, _ := SignIndex(Index{Version: 10, Expires: now.Add(time.Hour)}, k.release)
			_, err := root.OpenIndex(b, 0, now)
			return wantIs(err, ErrSignature)
		},
		"same key, another role": func() error {
			// The index key signs bytes that read as a release: not one.
			payload, _ := json.Marshal(release(6))
			b, _ := sign(roleIndex, payload, k.release)
			_, err := root.OpenRelease(b)
			return wantIs(err, ErrSignature)
		},
		"changed payload": func() error {
			var e Envelope
			_ = json.Unmarshal(relDoc, &e)
			other, _ := json.Marshal(release(99))
			e.Payload = base64.StdEncoding.EncodeToString(other)
			b, _ := json.Marshal(e)
			_, err := root.OpenRelease(b)
			return wantIs(err, ErrSignature)
		},
		"unknown field in the envelope": func() error {
			b := bytes.Replace(relDoc, []byte(`{"payload"`), []byte(`{"extra":1,"payload"`), 1)
			_, err := root.OpenRelease(b)
			return wantIs(err, ErrSignature)
		},
	} {
		t.Run(name, func(t *testing.T) {
			if err := check(); err != nil {
				t.Error(err)
			}
		})
	}
}

func wantIs(err, target error) error {
	if !errors.Is(err, target) {
		return errors.New("got " + errText(err) + ", want " + target.Error())
	}
	return nil
}

func errText(err error) string {
	if err == nil {
		return "no error"
	}
	return err.Error()
}

func TestRevocation(t *testing.T) {
	k := newKeys(t)
	oldRoot, _ := OpenRoot(k.rootDoc(t, 1), k.rootPub, 0)
	relDoc, _ := SignRelease(release(1), k.release)

	// A key replaced, not revoked: what it signed stays valid.
	replaced, _ := SignRoot(Root{Version: 2, ReleaseKeys: []string{pub(k.xx)}, IndexKeys: []string{pub(k.index)}}, k.root)
	latest, err := OpenRoot(replaced, k.rootPub, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := CheckInstalled(relDoc, oldRoot, latest.RevokedIDs()); err != nil {
		t.Errorf("replaced key: %v", err)
	}
	if _, err := latest.OpenRelease(relDoc); !errors.Is(err, ErrSignature) {
		t.Errorf("a replaced key signs nothing new: %v", err)
	}

	// Stolen: refused, installed or not, even if still listed in its role.
	stolen, err := OpenRoot(k.rootDoc(t, 3, pub(k.release)), k.rootPub, 2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := CheckInstalled(relDoc, oldRoot, stolen.RevokedIDs()); !errors.Is(err, ErrRevoked) {
		t.Errorf("installed: %v", err)
	}
	if _, err := stolen.OpenRelease(relDoc); !errors.Is(err, ErrRevoked) {
		t.Errorf("new: %v", err)
	}
}

type entry struct {
	name string
	kind byte
	body string
	link string
}

func archive(t *testing.T, entries ...entry) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		kind := e.kind
		if kind == 0 {
			kind = tar.TypeReg
		}
		h := &tar.Header{Name: e.name, Typeflag: kind, Mode: 0o4777, Size: int64(len(e.body)), Linkname: e.link}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(e.body)); err != nil {
			t.Fatal(err)
		}
	}
	_ = tw.Close()
	_ = gz.Close()
	return &buf
}

func TestUnpackRefuses(t *testing.T) {
	m := entry{name: ManifestName, body: "{}"}
	for name, entries := range map[string][]entry{
		"symbolic link":   {m, {name: "bin/x", kind: tar.TypeSymlink, link: "/etc/passwd"}},
		"hard link":       {m, {name: "bin/x", kind: tar.TypeLink, link: "../../protoflix.db"}},
		"device":          {m, {name: "bin/x", kind: tar.TypeChar}},
		"pipe":            {m, {name: "bin/x", kind: tar.TypeFifo}},
		"going up":        {m, {name: "bin/../../x", body: "x"}},
		"absolute":        {m, {name: "/tmp/x", body: "x"}},
		"backslash":       {m, {name: `bin\..\..\x`, body: "x"}},
		"outside bin":     {m, {name: "other/x", body: "x"}},
		"twice":           {m, {name: "bin/x", body: "1"}, {name: "bin/x", body: "2"}},
		"no manifest":     {{name: "bin/x", body: "x"}},
		"manifest as dir": {{name: "manifest.json/x", body: "x"}},
	} {
		t.Run(name, func(t *testing.T) {
			dest := t.TempDir()
			err := Unpack(archive(t, entries...), dest)
			if !errors.Is(err, ErrArchive) {
				t.Fatalf("got %v", err)
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(dest), "x")); err == nil {
				t.Error("a file left the folder")
			}
		})
	}
	t.Run("not gzip", func(t *testing.T) {
		if err := Unpack(strings.NewReader("hello"), t.TempDir()); !errors.Is(err, ErrArchive) {
			t.Fatalf("got %v", err)
		}
	})
}

func TestPackUnpackDigest(t *testing.T) {
	src := t.TempDir()
	if err := os.MkdirAll(filepath.Join(src, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{ManifestName: "{}", "bin/prog": "program"} {
		if err := os.WriteFile(filepath.Join(src, filepath.FromSlash(name)), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var a, b bytes.Buffer
	if err := Pack(src, &a); err != nil {
		t.Fatal(err)
	}
	if err := Pack(src, &b); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Error("the same files gave different archives")
	}
	dest := t.TempDir()
	if err := Unpack(&a, dest); err != nil {
		t.Fatal(err)
	}
	want, err := TreeDigest(src)
	if err != nil {
		t.Fatal(err)
	}
	got, err := TreeDigest(dest)
	if err != nil || got != want {
		t.Fatalf("digest %s, want %s (%v)", got, want, err)
	}
	if err := os.WriteFile(filepath.Join(dest, "bin", "prog"), []byte("programm"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, _ := TreeDigest(dest); got == want {
		t.Error("a changed file kept the digest")
	}
}

func TestPackRefusesWhatCannotBeInstalled(t *testing.T) {
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, ManifestName), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "notes.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Pack(src, &bytes.Buffer{}); !errors.Is(err, ErrArchive) {
		t.Fatalf("got %v", err)
	}
}

func TestBundle(t *testing.T) {
	dir := t.TempDir()
	plain := filepath.Join(dir, "plain.tar.gz")
	if err := os.WriteFile(plain, archive(t, entry{name: ManifestName, body: "{}"}).Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := ReadBundle(plain, dir)
	if err != nil || !got.Unsigned {
		t.Fatalf("plain archive: %+v %v", got, err)
	}

	var buf bytes.Buffer
	if err := WriteBundle(&buf, []byte("root"), []byte("rel"), plain); err != nil {
		t.Fatal(err)
	}
	signed := filepath.Join(dir, "signed.pfmod")
	if err := os.WriteFile(signed, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err = ReadBundle(signed, dir)
	if err != nil || got.Unsigned || string(got.Root) != "root" || string(got.Release) != "rel" {
		t.Fatalf("bundle: %+v %v", got, err)
	}
	want, _, _ := FileDigest(plain)
	if have, _, _ := FileDigest(got.ArchivePath); have != want {
		t.Error("the archive changed in the bundle")
	}

	var extra bytes.Buffer
	tw := tar.NewWriter(&extra)
	_ = tw.WriteHeader(&tar.Header{Name: "../evil", Typeflag: tar.TypeReg, Size: 1})
	_, _ = tw.Write([]byte("x"))
	_ = tw.Close()
	bad := filepath.Join(dir, "bad.pfmod")
	if err := os.WriteFile(bad, extra.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadBundle(bad, dir); !errors.Is(err, ErrArchive) {
		t.Errorf("unexpected part: %v", err)
	}
}
