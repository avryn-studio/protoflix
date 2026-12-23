package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/backup"
)

func answer(t *testing.T, text string) {
	t.Helper()
	was := stdin
	stdin = strings.NewReader(text)
	t.Cleanup(func() { stdin = was })
}

// cli runs a command; only its exit code and texts matter.
func cli(args ...string) (code int, out string) {
	var b bytes.Buffer
	code = run(args, &b, &b)
	return code, b.String()
}

func TestVerifyFetchAndRestoreAnEncryptedBackup(t *testing.T) {
	old, dir := t.TempDir(), t.TempDir()
	t.Setenv("PROTOFLIX_DATA_DIR", old)
	if code, out := cli("migrate", "up"); code != exitOK {
		t.Fatal(out)
	}
	if err := os.WriteFile(filepath.Join(old, "protoflix.key"), bytes.Repeat([]byte{7}, 32), 0o600); err != nil {
		t.Fatal(err)
	}
	var secret [20]byte
	copy(secret[:], "a key made for tests")
	key := backup.FormatRecoveryKey(secret)
	k, err := backup.ParseRecoveryKey(key)
	if err != nil {
		t.Fatal(err)
	}
	var sealed bytes.Buffer
	if _, err := backup.WriteArchive(t.Context(), &sealed, k.PublicKey(), backup.Manifest{CreatedAt: time.Now(), ServerVersion: "test"},
		backup.Source{DataDir: old, Database: "protoflix.db", Snapshot: filepath.Join(old, "protoflix.db"), Required: []string{"protoflix.key"}}); err != nil {
		t.Fatal(err)
	}

	// The storage: a list, and the objects.
	name := "protoflix-aaaaaaaa-20261201T040000Z.pfbackup"
	s3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/bucket/home/"+name {
			_, _ = w.Write(sealed.Bytes())
			return
		}
		fmt.Fprintf(w, "<ListBucketResult><Contents><Key>home/%s</Key><Size>%d</Size></Contents></ListBucketResult>", name, sealed.Len())
	}))
	defer s3.Close()
	t.Setenv("AWS_ACCESS_KEY_ID", "TESTACCESS")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "test-secret")
	if code, out := cli("backup", "fetch", "-s3", s3.URL+"/bucket/home"); code != exitOK || !strings.Contains(out, name) {
		t.Fatalf("list: %d %s", code, out)
	}
	if code, out := cli("backup", "fetch", "-s3", s3.URL+"/bucket/home", "-o", dir, "latest"); code != exitOK {
		t.Fatalf("fetch: %d %s", code, out)
	}
	file := filepath.Join(dir, name)

	answer(t, key+"\n")
	if code, out := cli("backup", "verify", file); code != exitOK || strings.Contains(out, key) {
		t.Fatalf("verify: %d %s", code, out)
	}
	secret[0]++
	answer(t, backup.FormatRecoveryKey(secret)+"\n")
	if code, out := cli("backup", "verify", file); code != exitError || !strings.Contains(out, "does not open") && !strings.Contains(out, backup.KeyID(k.PublicKey())) {
		t.Fatalf("wrong key: %d %s", code, out)
	}

	// The key from the file the interface saves, a folder that does not exist yet.
	keyFile := filepath.Join(dir, "key.txt")
	if err := os.WriteFile(keyFile, []byte("ProtoFlix — clé de récupération\r\n\r\n"+key+"\r\n\r\nSans elle…\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fresh := filepath.Join(t.TempDir(), "new")
	t.Setenv("PROTOFLIX_DATA_DIR", fresh)
	stdin = io.LimitReader(nil, 0)
	if code, out := cli("backup", "restore", "-key-file", keyFile, file); code != exitOK {
		t.Fatalf("restore: %d %s", code, out)
	}
	if b, err := os.ReadFile(filepath.Join(fresh, "protoflix.key")); err != nil || !bytes.Equal(b, bytes.Repeat([]byte{7}, 32)) {
		t.Fatal(err)
	}
	if code, out := cli("migrate", "status"); code != exitOK || strings.Contains(out, "pending") {
		t.Fatalf("restored database: %d %s", code, out)
	}
	// The plain copies of the database are restored as before.
	plain := filepath.Join(dir, "copy.db")
	if code, out := cli("backup", "create", "-o", plain); code != exitOK {
		t.Fatal(out)
	}
	if code, out := cli("backup", "verify", plain); code != exitOK {
		t.Fatal(out)
	}
	if code, out := cli("backup", "restore", plain); code != exitOK || !strings.Contains(out, "previous file kept") {
		t.Fatalf("%d %s", code, out)
	}
}
