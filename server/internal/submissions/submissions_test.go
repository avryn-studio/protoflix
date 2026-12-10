package submissions

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"protoflix/server/internal/club"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/modules/repo"
)

type mails struct {
	mu   sync.Mutex
	sent []struct{ to, subject, body string }
}

func (m *mails) Send(to, subject, body string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = append(m.sent, struct{ to, subject, body string }{to, subject, body})
	return nil
}

func (w *world) lastMail() (string, string) {
	w.t.Helper()
	w.c.WaitMail()
	w.mail.mu.Lock()
	defer w.mail.mu.Unlock()
	if len(w.mail.sent) == 0 {
		w.t.Fatal("no mail")
	}
	x := w.mail.sent[len(w.mail.sent)-1]
	return x.to, x.body
}

// module packs the RSS example under an id; without its graph, the automatic
// review refuses it.
func module(t *testing.T, id string, graph bool) []byte {
	t.Helper()
	src := "../../../api/blueprints/examples/rss-accueil"
	dir := t.TempDir()
	m, err := os.ReadFile(filepath.Join(src, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(strings.Replace(string(m), `"x.rss_accueil"`, `"`+id+`"`, 1)), 0o644)
	if graph {
		g, _ := os.ReadFile(filepath.Join(src, "graph.json"))
		_ = os.WriteFile(filepath.Join(dir, "graph.json"), g, 0o644)
	}
	var buf bytes.Buffer
	if err := repo.Pack(dir, &buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

type world struct {
	t     *testing.T
	srv   *httptest.Server
	mail  *mails
	c     *club.Service
	s     *Service
	owner *club.Who
}

const pw = "correct horse battery"

// newWorld opens a service where any checked account may become an author, as
// with PFCLUB_AUTHORS=open: these tests are about what authors submit.
func newWorld(t *testing.T) *world { return newWorldAuthors(t, true) }

func newWorldAuthors(t *testing.T, open bool) *world {
	w := &world{t: t, mail: &mails{}}
	c, err := club.New(t.Context(), club.Options{Dir: t.TempDir(), SiteURL: "https://protoflix.club", Mailer: w.mail, AuthorsOpen: open,
		Key: bytes.Repeat([]byte{1}, 32), Hasher: identity.NewHasher(identity.Argon2Params{MemoryKiB: 64, Iterations: 1, Parallelism: 1}, 4)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	w.c, w.s = c, New(c, Options{})
	w.srv = httptest.NewUnstartedServer(nil)
	h := &club.Handler{S: c, Origins: []string{"http://" + w.srv.Listener.Addr().String()}, Insecure: true}
	w.srv.Config.Handler = h.Routes()
	w.s.Routes(h)
	w.srv.Start()
	t.Cleanup(w.srv.Close)
	w.owner = w.staff("owner@example.org")
	return w
}

// staff makes an account with roles and TOTP; with no role, it is the owner.
func (w *world) staff(email string, roles ...string) *club.Who {
	w.t.Helper()
	ctx := w.t.Context()
	a, err := w.c.CreateVerified(ctx, email, pw, strings.Split(email, "@")[0])
	if err != nil {
		w.t.Fatal(err)
	}
	if len(roles) == 0 {
		if err := w.c.GrantOwner(ctx, email); err != nil {
			w.t.Fatal(err)
		}
	} else if _, err := w.c.SetAccountRoles(ctx, w.owner, a.ID, roles); err != nil {
		w.t.Fatal(err)
	}
	who, _ := w.c.WhoOf(ctx, a)
	secret, _, err := w.c.StartTOTP(ctx, who, pw)
	if err != nil {
		w.t.Fatal(err)
	}
	code, _ := club.TOTPCode(secret, time.Now())
	if _, err := w.c.EnableTOTP(ctx, who, code); err != nil {
		w.t.Fatal(err)
	}
	who, _ = w.c.WhoOf(ctx, a)
	return who
}

func (w *world) token(who *club.Who, perms ...string) string {
	w.t.Helper()
	t, err := w.c.CreateToken(w.t.Context(), who, "pfrepo", perms, 30)
	if err != nil {
		w.t.Fatal(err)
	}
	return t.Token
}

// author makes an account, signs it in and, with terms, makes it an author.
func (w *world) author(email string, terms bool) *http.Client {
	w.t.Helper()
	if _, err := w.c.CreateVerified(w.t.Context(), email, pw, "Ada"); err != nil {
		w.t.Fatal(err)
	}
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	if res, _ := w.call(c, "", "POST", "/api/account/signin", map[string]string{"email": email, "password": pw}, nil); res != 200 {
		w.t.Fatal("sign in", res)
	}
	if terms {
		if res, _ := w.call(c, "", "POST", "/api/account/author", map[string]string{"name": strings.Split(email, "@")[0], "terms_version": "2026-11-10"}, nil); res != 200 {
			w.t.Fatal("author", res)
		}
	}
	return c
}

// call sends JSON, with a token or the client's cookie; out receives the answer.
func (w *world) call(c *http.Client, token, method, path string, body, out any) (int, string) {
	w.t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, w.srv.URL+path, r)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	} else {
		req.Header.Set("Origin", w.srv.URL)
	}
	if c == nil {
		c = http.DefaultClient
	}
	res, err := c.Do(req)
	if err != nil {
		w.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if out != nil && len(b) > 0 {
		_ = json.Unmarshal(b, out)
	}
	var e struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(b, &e)
	return res.StatusCode, e.Error.Code
}

func (w *world) upload(c *http.Client, file []byte, origin string) (int, *Submission) {
	w.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", "m.pfmod")
	_, _ = fw.Write(file)
	_ = mw.Close()
	req, _ := http.NewRequest(http.MethodPost, w.srv.URL+"/api/account/submissions", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	res, err := c.Do(req)
	if err != nil {
		w.t.Fatal(err)
	}
	defer res.Body.Close()
	var sub Submission
	_ = json.NewDecoder(res.Body).Decode(&sub)
	return res.StatusCode, &sub
}

// Until third-party modules open (2.0), an account outside the team does not
// become an author, so it cannot submit (PFCLUB_AUTHORS=team, the default).
func TestAuthorsClosed(t *testing.T) {
	w := newWorldAuthors(t, false)
	ada := w.author("ada@example.org", false)
	res, body := w.call(ada, "", "POST", "/api/account/author", map[string]string{"name": "ada", "terms_version": "2026-11-10"}, nil)
	if res != http.StatusForbidden || !strings.Contains(body, "authors_closed") {
		t.Fatalf("%d %s", res, body)
	}
	if got, _ := w.upload(ada, module(t, "x.rss", true), w.srv.URL); got == http.StatusCreated || got == http.StatusOK {
		t.Fatalf("a non-author submitted: %d", got)
	}
}

func TestSubmitReviewAccept(t *testing.T) {
	w := newWorld(t)
	ada := w.author("ada@example.org", true)
	// A form from elsewhere is refused.
	if got, _ := w.upload(ada, module(t, "x.rss", true), "https://evil.example"); got != http.StatusForbidden {
		t.Fatalf("another origin: %d", got)
	}
	got, sub := w.upload(ada, module(t, "x.rss", true), w.srv.URL)
	if got != 201 || sub.State != Pending || sub.Report == nil || !sub.Report.Passed {
		t.Fatalf("%d %+v", got, sub)
	}
	var mine []Submission
	w.call(ada, "", "GET", "/api/account/submissions", nil, &mine)
	if len(mine) != 1 || mine[0].ID != sub.ID {
		t.Fatal(mine)
	}
	// The reviewers' queue, by a personal token.
	rev := w.staff("rev@example.org", "reviewer")
	tok := w.token(rev, club.PermReview)
	if got, _ := w.call(nil, "", "GET", "/api/review/submissions", nil, nil); got != http.StatusUnauthorized {
		t.Fatal("the queue without a token")
	}
	if got, _ := w.call(nil, "pfc_wrong", "GET", "/api/review/submissions", nil, nil); got != http.StatusUnauthorized {
		t.Fatal("a wrong token")
	}
	var list struct{ Submissions []Submission }
	w.call(nil, tok, "GET", "/api/review/submissions?state=pending", nil, &list)
	if len(list.Submissions) != 1 || list.Submissions[0].Report != nil {
		t.Fatalf("queue %+v", list)
	}
	var one struct {
		Submission Submission
		Sheet      string
		Author     Author
	}
	w.call(nil, tok, "GET", "/api/review/submissions/"+sub.ID, nil, &one)
	if !strings.Contains(one.Sheet, "# Relecture") || one.Author.Email != "ada@example.org" || one.Author.Name != "ada" || one.Author.ID == "" {
		t.Fatalf("submission %+v", one)
	}
	if got, _ := w.call(nil, tok, "GET", "/api/review/submissions/"+sub.ID+"/file", nil, nil); got != 200 {
		t.Fatal("file")
	}
	if got, _ := w.call(nil, tok, "POST", "/api/review/submissions/"+sub.ID+"/decision", map[string]string{"decision": "refuse"}, nil); got != 400 {
		t.Error("a refusal without a reason")
	}
	if got, _ := w.call(nil, tok, "POST", "/api/review/submissions/"+sub.ID+"/decision", map[string]string{"decision": "accept", "message": "Merci !"}, nil); got != 204 {
		t.Fatal("accept", got)
	}
	to, body := w.lastMail()
	if to != "ada@example.org" || !strings.Contains(body, "acceptée") || !strings.Contains(body, "Merci !") || !strings.Contains(body, "/compte/?soumission="+sub.ID) {
		t.Errorf("mail %s %s", to, body)
	}
	if got, _ := w.call(nil, tok, "POST", "/api/review/submissions/"+sub.ID+"/decision", map[string]string{"decision": "changes", "message": "x"}, nil); got != 409 {
		t.Error("an accepted submission sent back")
	}
	// Publishing needs its own permission.
	if got, code := w.call(nil, tok, "POST", "/api/review/submissions/"+sub.ID+"/decision", map[string]string{"decision": "published"}, nil); got != 403 || code != "permission" {
		t.Error("published without submissions.publish", got, code)
	}
	pub := w.token(rev, club.PermReview, club.PermPublish)
	if got, _ := w.call(nil, pub, "POST", "/api/review/submissions/"+sub.ID+"/decision", map[string]string{"decision": "published"}, nil); got != 204 {
		t.Error("published", got)
	}
	// Published, the module can be rated and followed.
	var r club.Ratings
	if got, _ := w.call(nil, "", "GET", "/api/modules/x.rss/ratings", nil, &r); got != 200 || r.Module != "x.rss" {
		t.Error("ratings", got)
	}
	// The id is Ada's: nobody else sends a version of it.
	bob := w.author("bob@example.org", true)
	if got, _ := w.upload(bob, module(t, "x.rss", true), w.srv.URL); got != http.StatusConflict {
		t.Errorf("another author took the id: %d", got)
	}
	// A moderator does not see the queue.
	mod := w.token(w.staff("mod@example.org", "moderator"), club.PermReports)
	if got, code := w.call(nil, mod, "GET", "/api/review/submissions", nil, nil); got != 403 || code != "permission" {
		t.Error("a moderator in the queue", got, code)
	}
	// The journal has the decisions.
	log, _, _ := w.c.AuditLog(t.Context(), 1)
	found := false
	for _, e := range log {
		found = found || (e.Action == "submission.published" && e.Target == sub.ID && strings.HasSuffix(e.Actor.Name, "(jeton)"))
	}
	if !found {
		t.Errorf("%+v", log)
	}
}

func TestNotAnAuthor(t *testing.T) {
	w := newWorld(t)
	c := w.author("eve@example.org", false)
	var mine []Submission
	if got, _ := w.call(c, "", "GET", "/api/account/submissions", nil, &mine); got != 200 || len(mine) != 0 {
		t.Error(got, mine)
	}
	if got, _ := w.upload(c, module(t, "x.eve", true), w.srv.URL); got != 403 {
		t.Errorf("a member submits: %d", got)
	}
}

func TestAutoRefusedAndAccountDeleted(t *testing.T) {
	w := newWorld(t)
	ada := w.author("ada@example.org", true)
	got, sub := w.upload(ada, module(t, "x.broken", false), w.srv.URL)
	if got != 201 || sub.State != AutoRefused || sub.Report.Passed {
		t.Fatalf("%d %+v", got, sub)
	}
	w.upload(ada, module(t, "x.rss", true), w.srv.URL)
	if l, _ := w.s.List(t.Context(), Pending); len(l) != 1 {
		t.Error("an auto-refused submission in the queue")
	}
	if got, _ := w.call(ada, "", "POST", "/api/account/delete", map[string]string{"password": pw}, nil); got != 200 {
		t.Fatal("delete", got)
	}
	if l, _ := w.s.List(t.Context(), ""); len(l) != 0 {
		t.Error("submissions left")
	}
	entries, _ := os.ReadDir(filepath.Join(w.c.Dir(), club.FilesDir))
	if len(entries) != 0 {
		t.Error("files left")
	}
	// The module id stays taken.
	bob := w.author("bob@example.org", true)
	if got, _ := w.upload(bob, module(t, "x.rss", true), w.srv.URL); got != http.StatusConflict {
		t.Errorf("a deleted author's id was taken: %d", got)
	}
}

func TestChangesNewVersion(t *testing.T) {
	w := newWorld(t)
	tok := w.token(w.owner, club.PermReview, club.PermPublish)
	ada := w.author("ada@example.org", true)
	_, first := w.upload(ada, module(t, "x.rss", true), w.srv.URL)
	if got, _ := w.call(nil, tok, "POST", "/api/review/submissions/"+first.ID+"/decision", map[string]string{"decision": "changes", "message": "Un titre plus clair."}, nil); got != 204 {
		t.Fatal("changes")
	}
	if got, _ := w.call(nil, tok, "POST", "/api/review/submissions/"+first.ID+"/messages", map[string]string{"text": "Et une icône ?"}, nil); got != 204 {
		t.Fatal("say")
	}
	if to, body := w.lastMail(); to != "ada@example.org" || !strings.Contains(body, "Et une icône ?") {
		t.Error(body)
	}
	// The author answers; nobody else reads it.
	var sub Submission
	if got, _ := w.call(ada, "", "POST", "/api/account/submissions/"+first.ID+"/messages", map[string]string{"text": "C'est fait."}, &sub); got != 200 || len(sub.Messages) != 3 {
		t.Fatalf("%d %+v", got, sub)
	}
	if sub.Messages[0].From != "reviewer" || sub.Messages[2].From != "author" {
		t.Error(sub.Messages)
	}
	bob := w.author("bob@example.org", true)
	if got, _ := w.call(bob, "", "GET", "/api/account/submissions/"+first.ID, nil, nil); got != 404 {
		t.Error("another author reads the submission")
	}
	if got, _ := w.call(bob, "", "POST", "/api/account/submissions/"+first.ID+"/messages", map[string]string{"text": "x"}, nil); got != 404 {
		t.Error("another author writes on the submission")
	}
	// A new version replaces the one sent back.
	_, second := w.upload(ada, module(t, "x.rss", true), w.srv.URL)
	pending, _ := w.s.List(t.Context(), Pending)
	if len(pending) != 1 || pending[0].ID != second.ID {
		t.Fatalf("queue %v", pending)
	}
	old, _ := w.s.Get(t.Context(), first.ID, "")
	if old.State != Refused {
		t.Error(old.State)
	}
	if got, _ := w.call(nil, tok, "POST", "/api/review/submissions/"+second.ID+"/decision", map[string]string{"decision": "published"}, nil); got != 409 {
		t.Error("published before accepted")
	}
	for _, d := range []string{"accept", "published"} {
		if got, _ := w.call(nil, tok, "POST", "/api/review/submissions/"+second.ID+"/decision", map[string]string{"decision": d}, nil); got != 204 {
			t.Fatal(d)
		}
	}
	if _, body := w.lastMail(); !strings.Contains(body, "publiée dans le catalogue communautaire") {
		t.Error(body)
	}
}

func TestLimits(t *testing.T) {
	w := newWorld(t)
	ada := w.author("ada@example.org", true)
	for i := range maxSubmissionsPerDay {
		if got, _ := w.upload(ada, module(t, "x.m"+string(rune('a'+i)), false), w.srv.URL); got != 201 {
			t.Fatal(got)
		}
	}
	if got, _ := w.upload(ada, module(t, "x.mz", false), w.srv.URL); got != http.StatusTooManyRequests {
		t.Errorf("not limited: %d", got)
	}
}
