package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The shape of yt-dlp's INNERTUBE_CLIENTS, cut down.
const basePySample = `INNERTUBE_CLIENTS = {
    'web': {
        'INNERTUBE_CONTEXT': {
            'client': {
                'clientName': 'WEB',
                'clientVersion': '2.20261120.01.00',
            },
        },
    },
    'web_music': {
        'INNERTUBE_HOST': 'music.youtube.com',
        'INNERTUBE_CONTEXT': {
            'client': {
                'clientName': 'WEB_REMIX',
                'clientVersion': '1.20261201.03.00',
            },
        },
    },
    'tv': {
        'INNERTUBE_CONTEXT': {
            'client': {
                'clientName': 'TVHTML5',
                'clientVersion': '7.20261101.10.00',
            },
        },
    },
    'tv_samsung': {
        'INNERTUBE_CONTEXT': {
            'client': {
                'clientName': 'TVHTML5',
                'clientVersion': '5.20260707',
            },
        },
    },
}
`

func TestClientVersion(t *testing.T) {
	if v := clientVersion(basePySample, "tv_samsung"); v != "5.20260707" {
		t.Fatalf("tv_samsung: %q", v)
	}
	if v := clientVersion(basePySample, "web_music"); v != "1.20261201.03.00" {
		t.Fatalf("web_music: %q", v)
	}
	// A client without a version of its own does not take the next client's.
	if v := clientVersion("    'a': {\n        'x': 1,\n    },\n    'b': {\n        'clientVersion': '9',\n    },\n", "a"); v != "" {
		t.Fatalf("borrowed the next client's version: %q", v)
	}
	if v := clientVersion(basePySample, "android_vr"); v != "" {
		t.Fatalf("absent client: %q", v)
	}
}

func TestOurClientsReadsYtGo(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "yt.go"))
	if err != nil {
		t.Fatal(err)
	}
	got := ourClients(string(src))
	if got["tv_samsung"] == "" || got["web_music"] == "" {
		t.Fatalf("the versions at the top of yt.go moved: %v", got)
	}
}

func TestWeighty(t *testing.T) {
	for title, want := range map[string]bool{
		"[ie/youtube] Update tv_samsung client version":    true,
		"[ie/youtube] Fix n-sig extraction for player 7ab": true,
		"[ie/youtube:tab] Fix shorts shelf titles":         false,
		"[jsc] Bump yt-dlp-ejs to 0.9.0":                   true,
	} {
		if weighty(title) != want {
			t.Errorf("%q: want %v", title, want)
		}
	}
}

type fake map[string]string

func (f fake) get(u string) ([]byte, error) {
	for prefix, body := range f {
		if strings.HasPrefix(u, prefix) {
			return []byte(body), nil
		}
	}
	return nil, fmt.Errorf("%s: 404 Not Found", u)
}

func module(t *testing.T, ejs string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "upstream.json"), []byte(`{"yt_dlp":"2026.11.23","yt_dlp_ejs":"`+ejs+`"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	yt := "const (\n\ttvVersion = \"5.20260707\"\n\tmusicVersion = \"1.20261201.03.00\"\n)\n"
	if err := os.WriteFile(filepath.Join(dir, "yt.go"), []byte(yt), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func site(latest, commits string) fake {
	return fake{
		"https://api.github.com/repos/yt-dlp/yt-dlp/releases/latest":            `{"tag_name":"` + latest + `"}`,
		"https://api.github.com/repos/yt-dlp/yt-dlp/releases/tags/2026.11.23":   `{"published_at":"2026-11-23T20:00:00Z"}`,
		"https://pypi.org/pypi/yt-dlp-ejs/json":                                 `{"info":{"version":"0.8.0"}}`,
		"https://api.github.com/repos/yt-dlp/yt-dlp/commits?":                   commits,
		"https://raw.githubusercontent.com/yt-dlp/yt-dlp/" + latest + "/yt_dlp": basePySample,
	}
}

func TestCheckUpToDate(t *testing.T) {
	rep, err := check(site("2026.11.23", `[]`), module(t, "0.8.0"), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if rep.ToReview || len(rep.Commits) != 0 {
		t.Fatalf("nothing changed, yet: %+v", rep)
	}
	if !strings.Contains(text(rep), "Rien à revoir") {
		t.Fatal(text(rep))
	}
}

func TestCheckFindsWhatChanged(t *testing.T) {
	commits := `[{"sha":"bbbbbbbbbbbb","html_url":"https://github.com/yt-dlp/yt-dlp/commit/b","commit":{"message":"[ie/youtube] Fix shorts\n\nbody","committer":{"date":"2026-12-02T10:00:00Z"}}},
	{"sha":"aaaaaaaaaaaa","html_url":"https://github.com/yt-dlp/yt-dlp/commit/a","commit":{"message":"[ie/youtube] Update tv_samsung client","committer":{"date":"2026-12-01T10:00:00Z"}}}]`
	rep, err := check(site("2026.12.05", commits), module(t, "0.7.0"), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !rep.ToReview || len(rep.Commits) != 2 || rep.Commits[0].SHA != "aaaaaaaaaaaa" || !rep.Commits[0].Weighty || rep.Commits[1].Weighty {
		t.Fatalf("report: %+v", rep)
	}
	if rep.Commits[1].Title != "[ie/youtube] Fix shorts" {
		t.Fatalf("title keeps only the first line: %q", rep.Commits[1].Title)
	}
	out := text(rep)
	for _, want := range []string{"2026.12.05", "À REVOIR", "* 2026-12-01", "yt-dlp-ejs"} {
		if !strings.Contains(out, want) {
			t.Errorf("text lacks %q:\n%s", want, out)
		}
	}
}

func TestCheckFlagsAClientThatMoved(t *testing.T) {
	src := strings.Replace(basePySample, "5.20260707", "5.20261204", 1)
	f := site("2026.11.23", `[]`)
	f["https://raw.githubusercontent.com/yt-dlp/yt-dlp/2026.11.23/yt_dlp"] = src
	rep, err := check(f, module(t, "0.8.0"), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !rep.ToReview || rep.Clients[0].Theirs != "5.20261204" {
		t.Fatalf("a newer tv_samsung must be flagged: %+v", rep.Clients)
	}
}
