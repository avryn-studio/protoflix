package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"protoflix/server/internal/submissions"
	"strings"
	"time"
	"unicode"

	"protoflix/server/internal/blueprint/review"
)

const communityUsage = `Usage: pfrepo community [-url address] [-token-file file] <command>

  list      [-state pending]              the queue (pending by default; "" for all)
  show      [-sheet file.md] id           a submission, its messages and the reviewer's sheet
  fetch     -o file.pfmod id              download it, check its digest, review it again here
  accept    [-m message] id               accept it (it is fetched and reviewed again first)
  changes   -m message id                 send it back to its author
  refuse    -m message id                 refuse it, saying why
  published [-m message] id               say it is in the catalogue (after pfrepo release)
  say       -m message id                 write to its author

The address is the site's (https://protoflix.club). The token is a personal
token of a team account (pfc_…, made in "Mon compte" on the site), with
submissions.review, and submissions.publish for "published". The address and
the token come from PFREPO_COMMUNITY_URL and PFREPO_COMMUNITY_TOKEN_FILE when
the flags are not given.
`

// resolveHosts looks the module's hosts up again before accepting; tests turn it off.
var resolveHosts = true

// community is the reviewer's side of the submission service (ADR 0039), now on
// the site's service (pfclub, ADR 0045): it reads the queue and records
// decisions with a personal token. Signing stays with pfrepo release.
type community struct {
	base  string
	token string
	http  *http.Client
	out   io.Writer
}

func communityCmd(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("community", flag.ContinueOnError)
	base := fs.String("url", os.Getenv("PFREPO_COMMUNITY_URL"), "the site's address, whose service takes the submissions")
	tokenFile := fs.String("token-file", os.Getenv("PFREPO_COMMUNITY_TOKEN_FILE"), "the file that holds a personal token (pfc_…) of the site")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		fmt.Fprint(out, communityUsage)
		return errors.New("community: a command is needed")
	}
	if *base == "" || *tokenFile == "" {
		return errors.New("community: -url and -token-file (or PFREPO_COMMUNITY_URL and PFREPO_COMMUNITY_TOKEN_FILE) are needed")
	}
	b, err := os.ReadFile(*tokenFile)
	if err != nil {
		return err
	}
	u, err := url.Parse(*base)
	if err != nil || u.Host == "" {
		return fmt.Errorf("community: %q is not an address", *base)
	}
	if u.Scheme != "https" && u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1" && u.Hostname() != "::1" {
		return errors.New("community: the token only travels over https")
	}
	c := &community{base: strings.TrimRight(*base, "/"), token: strings.TrimSpace(string(b)), out: out,
		http: &http.Client{Timeout: 2 * time.Minute}}
	sub := fs.Args()
	switch sub[0] {
	case "list":
		return c.list(sub[1:])
	case "show":
		return c.show(sub[1:])
	case "fetch":
		return c.fetchCmd(sub[1:])
	case "accept", "changes", "refuse", "published":
		return c.decide(sub[0], sub[1:])
	case "say":
		return c.say(sub[1:])
	}
	fmt.Fprint(out, communityUsage)
	return fmt.Errorf("community: unknown command %q", sub[0])
}

type submission struct {
	ID        string    `json:"id"`
	Module    string    `json:"module"`
	Version   string    `json:"version"`
	Name      string    `json:"name"`
	State     string    `json:"state"`
	Size      int64     `json:"size"`
	SHA256    string    `json:"sha256"`
	CreatedAt time.Time `json:"created_at"`
	Messages  []struct {
		From string    `json:"from"`
		Text string    `json:"text"`
		At   time.Time `json:"at"`
	} `json:"messages"`
}

func (c *community) do(method, path string, body any, into any) error {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.base+path, r)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		var e struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&e)
		return fmt.Errorf("community: %s %s: %d %s", method, path, res.StatusCode, e.Error.Message)
	}
	if into == nil {
		return nil
	}
	// Bounded: the service is on the Internet, and what it sends lands in this machine's memory.
	got := io.LimitReader(res.Body, submissions.MaxFile+1<<20)
	if w, ok := into.(io.Writer); ok {
		_, err = io.Copy(w, got)
		return err
	}
	return json.NewDecoder(got).Decode(into)
}

// shown makes a text an author wrote fit for this terminal: no control character, so no escape
// sequence that rewrites lines, hides a finding, writes the clipboard or plants a link (audit V1, 5.5).
func shown(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return '?'
		}
		return r
	}, strings.ToValidUTF8(s, "?"))
}

func one(fs *flag.FlagSet, args []string) (string, error) {
	if err := fs.Parse(args); err != nil {
		return "", err
	}
	if fs.NArg() != 1 {
		return "", fmt.Errorf("community %s: one submission id is expected", fs.Name())
	}
	return url.PathEscape(fs.Arg(0)), nil
}

func (c *community) list(args []string) error {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	state := fs.String("state", "pending", "the state to list; empty for all")
	if err := fs.Parse(args); err != nil {
		return err
	}
	var res struct {
		Submissions []submission `json:"submissions"`
	}
	if err := c.do("GET", "/api/review/submissions?state="+url.QueryEscape(*state), nil, &res); err != nil {
		return err
	}
	for _, s := range res.Submissions {
		fmt.Fprintf(c.out, "%s  %-12s %s %s  %q  %s\n", s.ID, s.State, s.Module, s.Version, s.Name, s.CreatedAt.Format("2006-01-02 15:04"))
	}
	if len(res.Submissions) == 0 {
		fmt.Fprintln(c.out, "nothing to review")
	}
	return nil
}

func (c *community) show(args []string) error {
	fs := flag.NewFlagSet("show", flag.ContinueOnError)
	sheet := fs.String("sheet", "", "write the reviewer's sheet, in Markdown, to this file")
	id, err := one(fs, args)
	if err != nil {
		return err
	}
	var res struct {
		Submission submission `json:"submission"`
		Sheet      string     `json:"sheet"`
		Author     struct {
			Name  string `json:"name"`
			Email string `json:"email"`
		} `json:"author"`
	}
	if err := c.do("GET", "/api/review/submissions/"+id, nil, &res); err != nil {
		return err
	}
	s := res.Submission
	fmt.Fprintf(c.out, "%s  %s %s  %q\nstate   %s\nauthor  %s <%s>\nfile    %d bytes, sha256 %s\n",
		s.ID, shown(s.Module), shown(s.Version), s.Name, s.State, shown(res.Author.Name), shown(res.Author.Email), s.Size, s.SHA256)
	for _, m := range s.Messages {
		fmt.Fprintf(c.out, "\n[%s %s]\n%s\n", m.From, m.At.Format("2006-01-02 15:04"), shown(m.Text))
	}
	if *sheet != "" {
		return os.WriteFile(*sheet, []byte(res.Sheet), 0o644)
	}
	fmt.Fprintf(c.out, "\n%s", shown(res.Sheet))
	return nil
}

// fetch downloads a submission, checks it is the file the service reviewed, and
// reviews it again on this machine: what gets signed is what was read here.
func (c *community) fetch(id, path string) (*review.Report, error) {
	var res struct {
		Submission submission `json:"submission"`
	}
	if err := c.do("GET", "/api/review/submissions/"+id, nil, &res); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := c.do("GET", "/api/review/submissions/"+id+"/file", nil, &buf); err != nil {
		return nil, err
	}
	sum := sha256.Sum256(buf.Bytes())
	if hex.EncodeToString(sum[:]) != res.Submission.SHA256 {
		return nil, errors.New("community: the file differs from the one the service reviewed")
	}
	r, err := review.Archive(context.Background(), bytes.NewReader(buf.Bytes()), review.Options{ResolveHosts: resolveHosts})
	if err != nil {
		return nil, err
	}
	if r.Module != res.Submission.Module || r.Version != res.Submission.Version {
		return nil, fmt.Errorf("community: the file is %s %s, the submission %s %s", r.Module, r.Version, res.Submission.Module, res.Submission.Version)
	}
	if path != "" {
		if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
			return nil, err
		}
	}
	return r, nil
}

func (c *community) fetchCmd(args []string) error {
	fs := flag.NewFlagSet("fetch", flag.ContinueOnError)
	o := fs.String("o", "", "the file to write")
	id, err := one(fs, args)
	if err != nil {
		return err
	}
	if *o == "" {
		return errors.New("community fetch: -o is needed")
	}
	r, err := c.fetch(id, *o)
	if err != nil {
		return err
	}
	for _, f := range r.Findings {
		fmt.Fprintf(c.out, "%-5s %-16s %s\n", f.Level, f.Rule, shown(f.Message))
	}
	if !r.Passed {
		return errors.New("community fetch: the review here refuses it")
	}
	fmt.Fprintf(c.out, "%s %s: passed, written to %s\n", r.Module, r.Version, *o)
	return nil
}

func (c *community) decide(decision string, args []string) error {
	fs := flag.NewFlagSet(decision, flag.ContinueOnError)
	msg := fs.String("m", "", "the message to the author")
	id, err := one(fs, args)
	if err != nil {
		return err
	}
	if (decision == "changes" || decision == "refuse") && strings.TrimSpace(*msg) == "" {
		return fmt.Errorf("community %s: -m says why", decision)
	}
	if decision == "accept" {
		r, err := c.fetch(id, "")
		if err != nil {
			return err
		}
		if !r.Passed {
			return errors.New("community accept: the review here refuses it")
		}
	}
	if err := c.do("POST", "/api/review/submissions/"+id+"/decision", map[string]string{"decision": decision, "message": *msg}, nil); err != nil {
		return err
	}
	fmt.Fprintf(c.out, "%s: %s\n", fs.Arg(0), decision)
	return nil
}

func (c *community) say(args []string) error {
	fs := flag.NewFlagSet("say", flag.ContinueOnError)
	msg := fs.String("m", "", "the message to the author")
	id, err := one(fs, args)
	if err != nil {
		return err
	}
	if strings.TrimSpace(*msg) == "" {
		return errors.New("community say: -m is needed")
	}
	return c.do("POST", "/api/review/submissions/"+id+"/messages", map[string]string{"text": *msg}, nil)
}
