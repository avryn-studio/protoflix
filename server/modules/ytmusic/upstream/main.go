// Command upstream tells what changed in yt-dlp since the release the
// YouTube Music module follows (upstream.json): newer releases of yt-dlp and
// of its challenge solver yt-dlp-ejs, the commits that touch YouTube, and the
// client versions yt-dlp sends against the ones in yt.go. The module carries
// yt-dlp's fixes over by hand; without this, it breaks without warning.
//
//	go run ./upstream            # from server/modules/ytmusic
//	go run ./upstream -json      # the same, for a script
//
// It reads public pages of GitHub and PyPI only, and downloads no file.
// GITHUB_TOKEN, when set, lifts GitHub's limit of 60 calls an hour.
//
// Exit status: 0 up to date, 1 something to review, 2 the check failed.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Pinned is upstream.json.
type Pinned struct {
	YtDlp    string `json:"yt_dlp"`
	YtDlpEJS string `json:"yt_dlp_ejs"`
	// ReviewedTo: the YouTube commits of yt-dlp up to this date (RFC 3339)
	// were read and carried over, or judged of no use to the module.
	ReviewedTo string `json:"reviewed_to,omitempty"`
}

// Commit is one change of yt-dlp that touches YouTube.
type Commit struct {
	SHA     string    `json:"sha"`
	Date    time.Time `json:"date"`
	Title   string    `json:"title"`
	URL     string    `json:"url"`
	Weighty bool      `json:"weighty"` // names something the module copies: a client, the player, the solver, tokens
}

// Client compares one client version of yt-dlp with the module's.
type Client struct {
	Name   string `json:"name"`   // yt-dlp's key, tv_samsung or web_music
	Ours   string `json:"ours"`   // in yt.go
	Theirs string `json:"theirs"` // in yt-dlp's latest release; empty when not found
}

// Report is what the check found.
type Report struct {
	Pinned        Pinned   `json:"pinned"`
	LatestYtDlp   string   `json:"latest_yt_dlp"`
	LatestEJS     string   `json:"latest_yt_dlp_ejs"`
	Commits       []Commit `json:"commits"`
	Clients       []Client `json:"clients"`
	ToReview      bool     `json:"to_review"`
	Notes         []string `json:"notes,omitempty"`
	CheckedAt     string   `json:"checked_at"`
	PinnedRelease string   `json:"pinned_release_date,omitempty"`
}

const (
	ytdlpRepo   = "yt-dlp/yt-dlp"
	youtubePath = "yt_dlp/extractor/youtube"
	basePy      = "yt_dlp/extractor/youtube/_base.py"
)

func main() {
	asJSON := flag.Bool("json", false, "print the report as JSON")
	dir := flag.String("dir", ".", "the module's folder (holds upstream.json and yt.go)")
	flag.Parse()

	rep, err := check(&web{c: &http.Client{Timeout: 30 * time.Second}, token: os.Getenv("GITHUB_TOKEN")}, *dir, time.Now())
	if err != nil {
		fmt.Fprintln(os.Stderr, "upstream:", err)
		os.Exit(2)
	}
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(rep)
	} else {
		fmt.Print(text(rep))
	}
	if rep.ToReview {
		os.Exit(1)
	}
}

// fetcher reads a public URL; a fake one in the tests.
type fetcher interface {
	get(u string) ([]byte, error)
}

type web struct {
	c     *http.Client
	token string
}

func (w *web) get(u string) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "protoflix-upstream-watch")
	if strings.HasPrefix(u, "https://api.github.com/") {
		req.Header.Set("Accept", "application/vnd.github+json")
		if w.token != "" {
			req.Header.Set("Authorization", "Bearer "+w.token)
		}
	}
	res, err := w.c.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", u, res.Status)
	}
	return body, nil
}

func check(f fetcher, dir string, now time.Time) (Report, error) {
	rep := Report{CheckedAt: now.UTC().Format(time.RFC3339)}
	raw, err := os.ReadFile(filepath.Join(dir, "upstream.json"))
	if err != nil {
		return rep, err
	}
	if err := json.Unmarshal(raw, &rep.Pinned); err != nil {
		return rep, fmt.Errorf("upstream.json: %w", err)
	}
	if rep.Pinned.YtDlp == "" {
		return rep, errors.New("upstream.json: yt_dlp is empty")
	}
	ytGo, err := os.ReadFile(filepath.Join(dir, "yt.go"))
	if err != nil {
		return rep, err
	}

	// The releases.
	var latest struct {
		Tag string `json:"tag_name"`
	}
	if err := getJSON(f, "https://api.github.com/repos/"+ytdlpRepo+"/releases/latest", &latest); err != nil {
		return rep, err
	}
	rep.LatestYtDlp = latest.Tag
	var pinned struct {
		Published time.Time `json:"published_at"`
	}
	if err := getJSON(f, "https://api.github.com/repos/"+ytdlpRepo+"/releases/tags/"+url.PathEscape(rep.Pinned.YtDlp), &pinned); err != nil {
		return rep, err
	}
	rep.PinnedRelease = pinned.Published.UTC().Format(time.RFC3339)
	var ejs struct {
		Info struct {
			Version string `json:"version"`
		} `json:"info"`
	}
	if err := getJSON(f, "https://pypi.org/pypi/yt-dlp-ejs/json", &ejs); err != nil {
		rep.Notes = append(rep.Notes, "yt-dlp-ejs: "+err.Error())
	}
	rep.LatestEJS = ejs.Info.Version

	// What changed for YouTube since the pinned release.
	var commits []struct {
		SHA     string `json:"sha"`
		HTMLURL string `json:"html_url"`
		Commit  struct {
			Message   string `json:"message"`
			Committer struct {
				Date time.Time `json:"date"`
			} `json:"committer"`
		} `json:"commit"`
	}
	from := pinned.Published
	if rep.Pinned.ReviewedTo != "" {
		r, err := time.Parse(time.RFC3339, rep.Pinned.ReviewedTo)
		if err != nil {
			return rep, fmt.Errorf("upstream.json: reviewed_to: %w", err)
		}
		if r.After(from) {
			from = r
		}
	}
	since := from.Add(time.Second).UTC().Format(time.RFC3339)
	if err := getJSON(f, "https://api.github.com/repos/"+ytdlpRepo+"/commits?per_page=100&path="+url.QueryEscape(youtubePath)+"&since="+url.QueryEscape(since), &commits); err != nil {
		return rep, err
	}
	for _, c := range commits {
		title, _, _ := strings.Cut(c.Commit.Message, "\n")
		rep.Commits = append(rep.Commits, Commit{SHA: c.SHA, Date: c.Commit.Committer.Date, Title: title, URL: c.HTMLURL, Weighty: weighty(title)})
	}
	sort.Slice(rep.Commits, func(i, j int) bool { return rep.Commits[i].Date.Before(rep.Commits[j].Date) })

	// The client versions in yt-dlp's latest release against ours.
	ours := ourClients(string(ytGo))
	src, err := f.get("https://raw.githubusercontent.com/" + ytdlpRepo + "/" + url.PathEscape(rep.LatestYtDlp) + "/" + basePy)
	if err != nil {
		rep.Notes = append(rep.Notes, "_base.py: "+err.Error())
	}
	for _, name := range []string{"tv_samsung", "web_music"} {
		c := Client{Name: name, Ours: ours[name], Theirs: clientVersion(string(src), name)}
		if c.Theirs == "" && src != nil {
			rep.Notes = append(rep.Notes, "client "+name+" not found in yt-dlp's _base.py: its layout changed, or yt-dlp dropped it; read it by hand")
		}
		rep.Clients = append(rep.Clients, c)
	}

	rep.ToReview = rep.LatestYtDlp != rep.Pinned.YtDlp || (rep.LatestEJS != "" && rep.LatestEJS != rep.Pinned.YtDlpEJS) || len(rep.Commits) > 0
	for _, c := range rep.Clients {
		if c.Theirs == "" || c.Theirs != c.Ours {
			rep.ToReview = true
		}
	}
	return rep, nil
}

func getJSON(f fetcher, u string, v any) error {
	b, err := f.get(u)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%s: %w", u, err)
	}
	return nil
}

// The words of a commit title that name what the module copies from yt-dlp.
var reWeighty = regexp.MustCompile(`(?i)\b(client|clients|innertube|player|nsig|n-sig|signature|sig|sts|solver|ejs|jsc|challenge|po.?token|pot|tv|tv_samsung|web_music|music|visitor|sabr|cipher|throttl\w*|403|age.?gate)\b`)

func weighty(title string) bool { return reWeighty.MatchString(title) }

var (
	reOurTV    = regexp.MustCompile(`tvVersion\s*=\s*"([^"]+)"`)
	reOurMusic = regexp.MustCompile(`musicVersion\s*=\s*"([^"]+)"`)
	reVersion  = regexp.MustCompile(`'clientVersion'\s*:\s*'([^']+)'`)
)

// ourClients reads the client versions at the top of yt.go.
func ourClients(src string) map[string]string {
	out := map[string]string{}
	if m := reOurTV.FindStringSubmatch(src); m != nil {
		out["tv_samsung"] = m[1]
	}
	if m := reOurMusic.FindStringSubmatch(src); m != nil {
		out["web_music"] = m[1]
	}
	return out
}

// clientVersion finds the clientVersion of the client `name` in yt-dlp's
// INNERTUBE_CLIENTS: the first one after `'name': {`, before the next client.
func clientVersion(src, name string) string {
	i := strings.Index(src, "'"+name+"': {")
	if i < 0 {
		return ""
	}
	rest := src[i+len(name)+5:]
	// The next client starts with a key at the same indentation: stop there.
	if j := regexp.MustCompile(`\n    '[a-z0-9_]+': \{`).FindStringIndex(rest); j != nil {
		rest = rest[:j[0]]
	}
	if m := reVersion.FindStringSubmatch(rest); m != nil {
		return m[1]
	}
	return ""
}

func text(r Report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "YouTube Music et yt-dlp, %s\n\n", r.CheckedAt)
	mark := func(same bool) string {
		if same {
			return "à jour"
		}
		return "À REVOIR"
	}
	fmt.Fprintf(&b, "yt-dlp      suivi %-12s dernière %-12s %s\n", r.Pinned.YtDlp, r.LatestYtDlp, mark(r.Pinned.YtDlp == r.LatestYtDlp))
	if r.LatestEJS != "" {
		fmt.Fprintf(&b, "yt-dlp-ejs  suivi %-12s dernière %-12s %s\n", r.Pinned.YtDlpEJS, r.LatestEJS, mark(r.Pinned.YtDlpEJS == r.LatestEJS))
	}
	for _, c := range r.Clients {
		theirs := c.Theirs
		if theirs == "" {
			theirs = "introuvable"
		}
		fmt.Fprintf(&b, "client %-11s yt.go %-18s yt-dlp %-18s %s\n", c.Name, c.Ours, theirs, mark(c.Theirs != "" && c.Theirs == c.Ours))
	}
	if len(r.Commits) == 0 {
		fmt.Fprintf(&b, "\nAucun commit de yt-dlp sur YouTube depuis %s.\n", r.Pinned.YtDlp)
	} else {
		fmt.Fprintf(&b, "\n%d commit(s) de yt-dlp sur YouTube depuis %s (* : touche ce que le module recopie) :\n", len(r.Commits), r.Pinned.YtDlp)
		for _, c := range r.Commits {
			star := " "
			if c.Weighty {
				star = "*"
			}
			fmt.Fprintf(&b, "%s %s %.10s %s\n  %s\n", star, c.Date.Format("2006-01-02"), c.SHA, c.Title, c.URL)
		}
	}
	for _, n := range r.Notes {
		fmt.Fprintf(&b, "\nNote : %s\n", n)
	}
	if r.ToReview {
		b.WriteString("\nÀ revoir : reporter les corrections utiles dans yt.go, puis mettre upstream.json à jour.\n")
	} else {
		b.WriteString("\nRien à revoir.\n")
	}
	return b.String()
}
