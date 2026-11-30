// Command opensubtitles finds and fetches subtitles on OpenSubtitles.com (ADR 0024,
// lot 8), for the administrator's own server, under his own account. It reaches the
// service only through the server.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/modules/protocol"
	"protoflix/server/internal/subtitles"
	"protoflix/server/modules/internal/kit"
)

const moduleID = "subtitles.opensubtitles"

// version and apiKey are set at build time: the key is the application's, one for
// ProtoFlix, as the service requires; never asked of the administrator.
var (
	version = "dev"
	apiKey  = ""
)

const (
	defaultHost = "api.opensubtitles.com"
	vipHost     = "vip-api.opensubtitles.com"
	// Credit asked by the service of applications on a free key.
	credit = "Subtitles provided by OpenSubtitles.com"
)

type client struct {
	fetch    kit.Fetcher
	settings func(key string) string
	key      string

	mu    sync.Mutex
	token string
	host  string
	creds string // the account and password the token is for
	quota *subtitles.Quota

	pace sync.Mutex
	last time.Time
}

// The free key allows 5 requests a second per address: kept under it.
const gap = 250 * time.Millisecond

// call sends a request to the service, paced, and once more after a wait when the
// service says it is going too fast.
func (c *client) call(ctx context.Context, method, url string, h map[string][]string, body []byte) (kit.Response, error) {
	for attempt := 0; ; attempt++ {
		if err := c.wait(ctx); err != nil {
			return kit.Response{}, err
		}
		r, err := c.fetch(ctx, method, url, h, body)
		if err != nil || r.Status != 429 {
			return r, err
		}
		pause := retryAfter(r.Headers)
		if attempt > 0 || pause > 3*time.Second {
			return kit.Response{}, subtitles.Refusal(subtitles.ReasonBusy, max(pause, time.Second), "OpenSubtitles reçoit trop de demandes de ce serveur : réessayez dans un instant.")
		}
		select {
		case <-time.After(pause):
		case <-ctx.Done():
			return kit.Response{}, ctx.Err()
		}
	}
}

func (c *client) wait(ctx context.Context) error {
	c.pace.Lock()
	defer c.pace.Unlock()
	if d := time.Until(c.last.Add(gap)); d > 0 {
		select {
		case <-time.After(d):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	c.last = time.Now()
	return nil
}

// retryAfter reads how long the service asks to wait; a second when it says nothing.
func retryAfter(h map[string][]string) time.Duration {
	for k, v := range h {
		if len(v) == 0 {
			continue
		}
		switch strings.ToLower(k) {
		case "retry-after", "ratelimit-reset":
			if n, err := strconv.Atoi(strings.TrimSpace(v[0])); err == nil && n >= 0 {
				return time.Duration(max(n, 1)) * time.Second
			}
		}
	}
	return time.Second
}

// known is the quota last heard of, while it holds.
func (c *client) known() *subtitles.Quota {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.quota == nil {
		return nil
	}
	if t, err := time.Parse(time.RFC3339, c.quota.ResetAt); err == nil && time.Now().After(t) {
		c.quota = nil
		return nil
	}
	q := *c.quota
	return &q
}

func (c *client) setQuota(remaining int, reset time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.quota = &subtitles.Quota{Remaining: max(remaining, 0), ResetAt: reset.UTC().Format(time.RFC3339)}
}

// nextMidnight is when the service renews its counts: at midnight, UTC.
func nextMidnight(now time.Time) time.Time {
	y, m, d := now.UTC().Date()
	return time.Date(y, m, d+1, 0, 0, 0, 0, time.UTC)
}

// fingerprint tells whether the account set changed, without keeping the password.
func fingerprint(user, pass string) string {
	if user == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(user + "\x00" + pass))
	return hex.EncodeToString(sum[:])
}

func (c *client) headers(auth bool) map[string][]string {
	h := map[string][]string{
		"Api-Key": {c.key}, "Accept": {"application/json"}, "Content-Type": {"application/json"},
		// The server sets its own User-Agent: the service reads this one instead.
		"X-User-Agent": {"ProtoFlix v" + version},
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if auth && c.token != "" {
		h["Authorization"] = []string{"Bearer " + c.token}
	}
	return h
}

func (c *client) base() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.host == "" {
		return "https://" + defaultHost + "/api/v1"
	}
	return "https://" + c.host + "/api/v1"
}

// message reads the service's own words about a refusal.
func message(body []byte) string {
	var m struct {
		Message string `json:"message"`
		Errors  []any  `json:"errors"`
	}
	if json.Unmarshal(body, &m) == nil && m.Message != "" {
		return m.Message
	}
	if len(m.Errors) > 0 {
		return fmt.Sprint(m.Errors[0])
	}
	return ""
}

// login opens a session for the account set, once: the service asks clients not
// to retry a refused password. Without an account, there is nothing to open.
func (c *client) login(ctx context.Context) error {
	user, pass := strings.TrimSpace(c.settings("username")), c.settings("password")
	creds := fingerprint(user, pass)
	c.mu.Lock()
	same := c.creds == creds && (c.token != "" || user == "")
	c.mu.Unlock()
	if same {
		return nil
	}
	// Another account, or none: what was known of the quota was the other's.
	c.forget()
	if user == "" {
		return nil
	}
	body, _ := json.Marshal(map[string]string{"username": user, "password": pass})
	r, err := c.call(ctx, "POST", "https://"+defaultHost+"/api/v1/login", c.headers(false), body)
	if err != nil {
		return fmt.Errorf("OpenSubtitles est injoignable : %w", err)
	}
	if r.Status == 401 || r.Status == 403 {
		return subtitles.Refusal(subtitles.ReasonLogin, 0, "OpenSubtitles refuse cet identifiant ou ce mot de passe.")
	}
	if r.Status != 200 {
		return fmt.Errorf("OpenSubtitles a répondu HTTP %d à la connexion", r.Status)
	}
	var out struct {
		Token   string `json:"token"`
		BaseURL string `json:"base_url"`
	}
	if err := json.Unmarshal(r.Body, &out); err != nil || out.Token == "" {
		return fmt.Errorf("réponse illisible d'OpenSubtitles")
	}
	host := defaultHost
	if out.BaseURL == vipHost {
		host = vipHost
	}
	c.mu.Lock()
	c.token, c.host, c.creds = out.Token, host, creds
	c.mu.Unlock()
	c.userQuota(ctx)
	return nil
}

// userQuota asks what the account may still download today, once per session:
// shown before anything is spent.
func (c *client) userQuota(ctx context.Context) {
	r, err := c.call(ctx, "GET", c.base()+"/infos/user", c.headers(true), nil)
	if err != nil || r.Status != 200 {
		return
	}
	var out struct {
		Data struct {
			Remaining *int `json:"remaining_downloads"`
		} `json:"data"`
	}
	if json.Unmarshal(r.Body, &out) == nil && out.Data.Remaining != nil {
		c.setQuota(*out.Data.Remaining, nextMidnight(time.Now()))
	}
}

// retrying sends a request, and once more with a new session if the service no
// longer takes the one held: it lasts a day.
func (c *client) retrying(ctx context.Context, send func() (kit.Response, error)) (kit.Response, error) {
	for attempt := 0; ; attempt++ {
		r, err := send()
		var refused *subtitles.Error
		if errors.As(err, &refused) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return kit.Response{}, err
		}
		if err != nil {
			return kit.Response{}, fmt.Errorf("OpenSubtitles est injoignable : %w", err)
		}
		if r.Status == 401 && attempt == 0 && strings.TrimSpace(c.settings("username")) != "" {
			c.forget()
			if err := c.login(ctx); err != nil {
				return kit.Response{}, err
			}
			continue
		}
		return r, nil
	}
}

// forget drops a session the service no longer takes.
func (c *client) forget() {
	c.mu.Lock()
	c.token, c.host, c.creds, c.quota = "", "", "", nil
	c.mu.Unlock()
}

// numeric keeps the digits of an id, without "tt" or leading zeros, as the service
// asks.
func numeric(s string) string {
	s = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(s)), "tt")
	s = strings.TrimLeft(s, "0")
	if _, err := strconv.ParseUint(s, 10, 64); err != nil {
		return ""
	}
	return s
}

// searchURL writes the parameters sorted and in lower case, without defaults:
// otherwise the service answers with a redirect.
func searchURL(base string, q subtitles.Query) string {
	v := map[string]string{"languages": strings.Join(q.Languages, ",")}
	set := func(k, val string) {
		if val != "" {
			v[k] = strings.ToLower(val)
		}
	}
	if q.Kind == "episode" {
		if id := numeric(q.IMDbID); id != "" {
			set("imdb_id", id) // the episode's own: nothing else is needed
		} else {
			set("parent_imdb_id", numeric(q.ParentIMDbID))
			set("parent_tmdb_id", numeric(q.ParentTMDbID))
			if q.Season > 0 {
				set("season_number", strconv.Itoa(q.Season))
			}
			if q.Episode > 0 {
				set("episode_number", strconv.Itoa(q.Episode))
			}
		}
	} else {
		set("imdb_id", numeric(q.IMDbID))
		if v["imdb_id"] == "" {
			set("tmdb_id", numeric(q.TMDbID))
		}
	}
	set("moviehash", q.MovieHash)
	if v["imdb_id"] == "" && v["tmdb_id"] == "" && v["parent_imdb_id"] == "" && v["parent_tmdb_id"] == "" {
		set("query", q.Title)
		if q.Year > 0 {
			set("year", strconv.Itoa(q.Year))
		}
	}
	keys := make([]string, 0, len(v))
	for k := range v {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k + "=" + strings.ReplaceAll(url.QueryEscape(v[k]), "%2C", ",")
	}
	return base + "/subtitles?" + strings.Join(parts, "&")
}

// Search implements subtitles.Provider.
func (c *client) Search(ctx context.Context, q subtitles.Query) (subtitles.Answer, error) {
	if err := c.login(ctx); err != nil {
		return subtitles.Answer{}, err
	}
	r, err := c.retrying(ctx, func() (kit.Response, error) { return c.call(ctx, "GET", searchURL(c.base(), q), c.headers(true), nil) })
	if err != nil {
		return subtitles.Answer{}, err
	}
	if r.Status != 200 {
		return subtitles.Answer{}, refusal(r.Status, r.Body)
	}
	var out struct {
		Data []struct {
			Attributes struct {
				Language          string  `json:"language"`
				Release           string  `json:"release"`
				DownloadCount     int     `json:"download_count"`
				HearingImpaired   bool    `json:"hearing_impaired"`
				MoviehashMatch    bool    `json:"moviehash_match"`
				AITranslated      bool    `json:"ai_translated"`
				MachineTranslated bool    `json:"machine_translated"`
				FPS               float64 `json:"fps"`
				Files             []struct {
					FileID int64 `json:"file_id"`
				} `json:"files"`
			} `json:"attributes"`
		} `json:"data"`
	}
	if err := json.Unmarshal(r.Body, &out); err != nil {
		return subtitles.Answer{}, fmt.Errorf("réponse illisible d'OpenSubtitles")
	}
	a := subtitles.Answer{Results: []subtitles.Result{}, Credit: credit, Quota: c.known()}
	for _, d := range out.Data {
		at := d.Attributes
		if len(at.Files) != 1 { // in several parts: no single file to play
			continue
		}
		a.Results = append(a.Results, subtitles.Result{ID: strconv.FormatInt(at.Files[0].FileID, 10), Language: at.Language, Release: at.Release,
			Downloads: at.DownloadCount, HearingImpaired: at.HearingImpaired, HashMatch: at.MoviehashMatch,
			MachineMade: at.AITranslated || at.MachineTranslated, FPS: at.FPS})
	}
	return a, nil
}

func refusal(status int, body []byte) error {
	text := message(body)
	if len(text) > 300 {
		text = text[:300]
	}
	switch status {
	case 401, 403, 406, 429:
		if text == "" {
			text = fmt.Sprintf("OpenSubtitles refuse (HTTP %d).", status)
		}
		return subtitles.Refused("OpenSubtitles : " + text)
	}
	return fmt.Errorf("OpenSubtitles a répondu HTTP %d", status)
}

// Fetch implements subtitles.Provider: a temporary link, then the file.
func (c *client) Fetch(ctx context.Context, fileID string) (subtitles.File, error) {
	n, err := strconv.ParseInt(fileID, 10, 64)
	if err != nil || n <= 0 {
		return subtitles.File{}, subtitles.Refused("Référence de sous-titres inconnue.")
	}
	if err := c.login(ctx); err != nil {
		return subtitles.File{}, err
	}
	// SubRip whatever the original format: the server keeps text it can read.
	body, _ := json.Marshal(map[string]any{"file_id": n, "sub_format": "srt"})
	r, err := c.retrying(ctx, func() (kit.Response, error) { return c.call(ctx, "POST", c.base()+"/download", c.headers(true), body) })
	if err != nil {
		return subtitles.File{}, err
	}
	var out struct {
		Link      string    `json:"link"`
		FileName  string    `json:"file_name"`
		Remaining *int      `json:"remaining"`
		Reset     time.Time `json:"reset_time_utc"`
	}
	_ = json.Unmarshal(r.Body, &out)
	if out.Reset.IsZero() {
		out.Reset = nextMidnight(time.Now())
	}
	if r.Status == 406 || (out.Remaining != nil && *out.Remaining < 0) {
		// The day's downloads are spent: the service says so with 406.
		c.setQuota(0, out.Reset)
		return subtitles.File{}, subtitles.Refusal(subtitles.ReasonQuota, time.Until(out.Reset), spent(c.settings("username") != "", out.Reset))
	}
	if r.Status != 200 {
		return subtitles.File{}, refusal(r.Status, r.Body)
	}
	if out.Link == "" {
		return subtitles.File{}, fmt.Errorf("réponse illisible d'OpenSubtitles")
	}
	if out.Remaining != nil {
		c.setQuota(*out.Remaining, out.Reset)
	}
	f, err := c.fetch(ctx, "GET", out.Link, map[string][]string{"X-User-Agent": {"ProtoFlix v" + version}}, nil)
	if err != nil {
		return subtitles.File{}, fmt.Errorf("le fichier de sous-titres est injoignable : %w", err)
	}
	if f.Status != 200 {
		return subtitles.File{}, fmt.Errorf("le fichier de sous-titres a répondu HTTP %d", f.Status)
	}
	return subtitles.File{Name: out.FileName, Data: f.Body, Quota: c.known()}, nil
}

// spent says the day's downloads are used, and what to do.
func spent(account bool, reset time.Time) string {
	when := reset.UTC().Format("15:04") + " UTC"
	if account {
		return "OpenSubtitles : les téléchargements du jour de ce compte sont épuisés. Ils reviennent à " + when + "."
	}
	return "OpenSubtitles : les téléchargements gratuits du jour sont épuisés pour ce serveur. Ils reviennent à " + when +
		". Un compte OpenSubtitles, même gratuit, en donne davantage : renseignez-le dans les réglages du module."
}

type module struct {
	kit.Base
	c *client
}

// Check signs in with the account set, if any: a wrong password shows at once.
// Setup, not an error, when the service is unreachable: an outage there must not
// undo an update of this module.
func (m *module) Check(ctx context.Context) protocol.CheckResult {
	if m.c.key == "" {
		return protocol.CheckResult{State: protocol.CheckSetup, Message: "Cette version du module n'a pas de clé d'application OpenSubtitles."}
	}
	// A session already open for these settings is kept: the service asks not to
	// sign in again and again.
	if err := m.c.login(ctx); err != nil {
		return protocol.CheckResult{State: protocol.CheckSetup, Message: err.Error()}
	}
	return protocol.CheckResult{State: protocol.CheckOK}
}

func main() {
	m := &module{}
	m.c = &client{fetch: m.Fetch, settings: m.Text, key: apiKey}
	kit.Run(moduleID, version, m, func(ctx context.Context, method string, params json.RawMessage) (any, error) {
		return subtitles.Handle(ctx, m.c, method, params)
	})
}
