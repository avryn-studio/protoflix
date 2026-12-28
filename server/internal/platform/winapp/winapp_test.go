package winapp

import (
	"archive/zip"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TrustedInstaller's identity is written in Microsoft's documentation.
func TestServiceSID(t *testing.T) {
	const want = "S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464"
	if got := ServiceSID("TrustedInstaller"); got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
	if ServiceSID("protoflix") != ServiceSID(Service) {
		t.Error("capitals change the identity")
	}
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func layout(t *testing.T) Layout {
	d := t.TempDir()
	return Layout{Programs: filepath.Join(d, "Programmes é", "ProtoFlix"), Data: filepath.Join(d, "data")}
}

func pack(t *testing.T, trailer string, files map[string]string) string {
	t.Helper()
	d := t.TempDir()
	stub := filepath.Join(d, "stub.exe")
	write(t, stub, "MZ a program, PK\x05\x06 included")
	for name, text := range files {
		write(t, filepath.Join(d, "in", filepath.FromSlash(name)), text)
	}
	out := filepath.Join(d, "setup.exe")
	if err := Pack(out, stub, filepath.Join(d, "in")); err != nil {
		t.Fatal(err)
	}
	f, _ := os.OpenFile(out, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString(trailer)
	f.Close()
	return out
}

// A setup program reads as an archive, signed too: Authenticode puts its
// signature, some 10 KB, after everything.
func TestPlaceReadsASetupProgram(t *testing.T) {
	for _, trailer := range []string{"", strings.Repeat("\x00signature", 1200)} {
		l := layout(t)
		setup := pack(t, trailer, map[string]string{Binary: "server", "web/index.html": "<html>", "ffmpeg/bin/ffmpeg.exe": "ff"})
		var seen string
		dir, err := Place(l, setup, "1.5.0", func(d string) error { seen = d; return nil })
		if err != nil {
			t.Fatal(err)
		}
		if dir != l.App("1.5.0") || seen == dir {
			t.Errorf("placed in %s, checked in %s", dir, seen)
		}
		if b, _ := os.ReadFile(filepath.Join(dir, "web", "index.html")); string(b) != "<html>" {
			t.Errorf("web: %q", b)
		}
		if v := l.VersionOf(filepath.Join(strings.ToUpper(dir), "ProtoFlix.EXE")); v != "1.5.0" {
			t.Errorf("version of the program placed: %q", v)
		}
	}
}

// A version refused, or cut short, leaves nothing under its name.
func TestPlaceIsWholeOrNothing(t *testing.T) {
	l := layout(t)
	setup := pack(t, "", map[string]string{Binary: "server"})
	if _, err := Place(l, setup, "1.5.0", func(string) error { return errors.New("no") }); err == nil {
		t.Fatal("placed though refused")
	}
	b, _ := os.ReadFile(setup)
	write(t, setup, string(b[:len(b)-30]))
	if _, err := Place(l, setup, "1.5.0", nil); err == nil {
		t.Fatal("a cut archive was placed")
	}
	if e, _ := os.ReadDir(l.Programs); len(e) != 0 {
		t.Errorf("left behind: %v", e)
	}
	for _, v := range []string{"", "..", `..\x`, "a/b", "1.0:x"} {
		if _, err := Place(l, setup, v, nil); err == nil {
			t.Errorf("version %q accepted", v)
		}
	}
}

func TestArchiveCannotLeadOut(t *testing.T) {
	for _, name := range []string{"../out.txt", "/abs.txt", `..\out.txt`, "C:/x.txt", "a.txt:hidden", "a/../../b"} {
		file := filepath.Join(t.TempDir(), "a.zip")
		f, _ := os.Create(file)
		z := zip.NewWriter(f)
		w, _ := z.Create(name)
		w.Write([]byte("x"))
		z.Close()
		f.Close()
		if _, err := Place(layout(t), file, "1.0.0", nil); err == nil {
			t.Errorf("%q accepted", name)
		}
	}
}

func TestPruneKeepsWhatItIsTold(t *testing.T) {
	l := layout(t)
	for _, v := range []string{"1.0.0", "1.1.0", "1.2.0", "1.3.0.new"} {
		write(t, filepath.Join(l.App(v), Binary), v)
	}
	write(t, filepath.Join(l.Programs, "uninstall.exe"), "x")
	Prune(l, l.App("1.2.0"), l.App("1.1.0"), "")
	e, _ := os.ReadDir(l.Programs)
	var names []string
	for _, x := range e {
		names = append(names, x.Name())
	}
	if got := strings.Join(names, " "); got != "app-1.1.0 app-1.2.0 uninstall.exe" {
		t.Errorf("left: %s", got)
	}
}

func TestVersionOfAnotherProgram(t *testing.T) {
	l := layout(t)
	for _, p := range []string{filepath.Join(l.Programs, Binary), filepath.Join(l.App("1.0.0"), "other.exe"), filepath.Join(l.App("1.0.0"), "ffmpeg", Binary), filepath.Join(filepath.Dir(l.Programs), "x", "app-1", Binary)} {
		if v := l.VersionOf(p); v != "" {
			t.Errorf("%s is said to be version %s", p, v)
		}
	}
}

// Whoever installed starts, stops and looks: not a right that changes the program
// of the service (DC) or its rights (WD, WO), by which one becomes its account.
func TestPersonOnlyStartsAndStops(t *testing.T) {
	const who = "S-1-5-21-1-2-3-1001"
	sd := ServerServiceRights(who)
	if !strings.HasSuffix(sd, "(A;;LCRPWPRC;;;"+who+")") || strings.Count(sd, who) != 1 {
		t.Fatal(sd)
	}
}
