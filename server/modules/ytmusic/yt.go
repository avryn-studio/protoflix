package main

// The audio of one track: watch page, TV player API, challenges, ranges.

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"modernc.org/quickjs"

	"protoflix/server/internal/modules/protocol"
)

// The clients YouTube accepts today. They change: they are all here, together,
// with the player's variant.
const (
	webUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36"

	// tv_samsung, as yt-dlp 2026.11.23 has it: the plain TV client says "The
	// page needs to be reloaded", and the others want proof tokens.
	tvName    = "TVHTML5"
	tvNumber  = "7"
	tvVersion = "5.20260707"
	tvUA      = "Mozilla/5.0 (SMART-TV; Linux; Tizen 2.4.0) AppleWebKit/538.1 (KHTML, like Gecko) Version/2.4.0 TV Safari/538.1"

	musicName    = "WEB_REMIX"
	musicNumber  = "67"
	musicVersion = "1.20260707.12.00"

	// The phone player: the same answers as the TV one, and the smallest
	// (1.8 MB against 2.6), which QuickJS prepares in under 256 MiB.
	playerVariant = "player-plasma-ias-phone-en_US.vflset/base.js"
)

// yt-dlp's challenge solver (yt-dlp-ejs 0.9.0, solver/README.md).
const solverVersion = "0.9.0"

// solverGlue runs it as yt-dlp does since 0.9.0: the core asks for its
// libraries through require, and its entry point is jsc.default.
const solverGlue = `
function require(name) {
  const result = (lib?.lib ?? lib)[name];
  if (!result) { throw "Missing library: " + name; }
  return result;
}
if (typeof structuredClone !== "function") {
  globalThis.structuredClone = x => JSON.parse(JSON.stringify(x));
}
`

var (
	//go:embed solver/lib.min.js
	solverLib string
	//go:embed solver/core.min.js
	solverCore string
)

var (
	reJS      = regexp.MustCompile(`"jsUrl":"/s/player/([0-9a-zA-Z_-]+)/`)
	reVisitor = regexp.MustCompile(`"VISITOR_DATA":"([^"]+)"`)
	reSTS     = regexp.MustCompile(`(?:signatureTimestamp|sts)\s*:\s*([0-9]{5,8})`) // 8 digits in the *tcl players (yt-dlp 2026.12.06)
)

// errRefused: YouTube will not give this track (private, removed, not here).
// Asking again changes nothing.
type errRefused struct{ reason string }

func (e *errRefused) Error() string { return e.reason }

// Client is one session with YouTube: its cookies, the prepared player, and
// the account's sign-in when there is one.
type Client struct {
	http  *http.Client
	net   *protocol.FetchTransport // the way out: net.fetch, through the server
	cache string                   // the data folder: prepared players, sign-in

	// preparing lets one track at a time prepare a new player: four at once
	// took 561 MiB and 57 s each on the Pixel, one alone 159 MiB and 16.5 s.
	// The others wait for what it saved. Made on first use (slot).
	preparing chan struct{}

	mu       sync.Mutex
	playerID string
	player   []byte
	sts      int
	visitor  string

	// me is the module's own account (tvlogin.go): it fetches the sound.
	// A listener's account only reads what they listen to (viewers.go).
	me *tvAccount

	// withAds counts the last sounds of the signed-in account that came
	// after ads: an account without Premium, or one that lost it. The module
	// waits for the ads as without an account, and says so (main.go).
	withAds int
}

// adsSinceSignIn: how many sounds in a row the signed-in account had to wait
// for; 0 without an account, or with Premium.
func (c *Client) adsSinceSignIn() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.withAds
}

// noteSound keeps whether the account's sound came after ads.
func (c *Client) noteSound(ads bool) {
	in := c.me.signedIn() // its own lock, never under c.mu
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case !in:
		c.withAds = 0
	case ads:
		c.withAds++
	default:
		c.withAds = 0
	}
}

func newClient(cache string) *Client {
	jar, _ := cookiejar.New(nil)
	consent := []*http.Cookie{{Name: "PREF", Value: "hl=en&tz=UTC"}, {Name: "SOCS", Value: "CAI"}}
	for _, h := range []string{"https://www.youtube.com/", "https://music.youtube.com/"} {
		u, _ := url.Parse(h)
		jar.SetCookies(u, consent)
	}
	// The module has no socket: the server makes each request, to the hosts
	// of the manifest only, never to this machine or the local network
	// (net.fetch). netguard.go checks the names once more on this side.
	t := &protocol.FetchTransport{}
	return &Client{http: &http.Client{Jar: jar, Timeout: 20 * time.Second, Transport: t, CheckRedirect: checkRedirect}, net: t, cache: cache,
		me: &tvAccount{key: "main"}}
}

func (c *Client) get(ctx context.Context, u, ua string) ([]byte, error) {
	if err := checkURL(u); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept-Language", "en-us,en;q=0.5")
	res, err := c.http.Do(req)
	if err != nil {
		return nil, quiet(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("%s: %s", strings.SplitN(u, "?", 2)[0], res.Status)
	}
	return io.ReadAll(io.LimitReader(res.Body, 32<<20))
}

// api calls YouTube's own API as one of its clients.
func (c *Client) api(ctx context.Context, host, ep, name, number, version, ua, visitor string, body map[string]any) ([]byte, error) {
	cl := map[string]any{"clientName": name, "clientVersion": version, "hl": "en", "timeZone": "UTC", "utcOffsetMinutes": 0}
	if name == tvName {
		cl["deviceMake"], cl["deviceModel"], cl["osName"], cl["osVersion"], cl["userAgent"] = "Samsung", "UKS9800", "Tizen", "2.4.0", ua
	}
	body["context"] = map[string]any{"client": cl}
	b, _ := json.Marshal(body)
	bearer := ""
	if name == tvName { // the TV sign-in is only good for the TV client
		// The sound always comes through the module's own account (Premium);
		// the lists through the account the call is made as (viewers.go).
		who := c.me
		if ep != "player" {
			who = whoOf(ctx)
		}
		if who != nil {
			var err error
			if bearer, err = who.bearer(ctx, c.http); err != nil {
				return nil, err
			}
		}
	}
	var res *http.Response
	var err error
	for try := range 2 {
		req, rerr := http.NewRequestWithContext(ctx, "POST", "https://"+host+"/youtubei/v1/"+ep+"?prettyPrint=false", bytes.NewReader(b))
		if rerr != nil {
			return nil, rerr
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", ua)
		req.Header.Set("X-YouTube-Client-Name", number)
		req.Header.Set("X-YouTube-Client-Version", version)
		req.Header.Set("Origin", "https://"+host)
		if visitor != "" {
			req.Header.Set("X-Goog-Visitor-Id", visitor)
		}
		if bearer != "" {
			req.Header.Set("Authorization", bearer)
		}
		if res, err = c.http.Do(req); err == nil || ctx.Err() != nil {
			break
		}
		if try == 0 {
			c.http.CloseIdleConnections() // once more, on a new connection
		}
	}
	if err != nil {
		return nil, quiet(err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("%s: %s", ep, res.Status)
	}
	return raw, nil
}

// session reads the watch page once: the player's version, and a visitor.
func (c *Client) session(ctx context.Context, videoID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.playerID != "" {
		return nil
	}
	page, err := c.get(ctx, "https://www.youtube.com/watch?v="+url.QueryEscape(videoID), webUA)
	if err != nil {
		return err
	}
	m := reJS.FindSubmatch(page)
	if m == nil {
		return errors.New("YouTube a changé sa page : lecteur introuvable")
	}
	if v := reVisitor.FindSubmatch(page); v != nil {
		c.visitor = string(v[1])
	}
	player, err := c.get(ctx, "https://www.youtube.com/s/player/"+string(m[1])+"/"+playerVariant, webUA)
	if err != nil {
		return err
	}
	sm := reSTS.FindSubmatch(player)
	if sm == nil {
		return errors.New("YouTube a changé son lecteur : signatureTimestamp introuvable")
	}
	c.sts, _ = strconv.Atoi(string(sm[1]))
	c.playerID, c.player = string(m[1]), player
	return nil
}

// forget drops the session: the next track starts a new one, with the player
// YouTube serves then.
func (c *Client) forget() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.playerID, c.player, c.visitor = "", nil, ""
}

// Audio is a track's stream, ready to read, and what the player says of it.
type Audio struct {
	Itag      int
	Bitrate   int
	Size      int64
	URL       string
	NotBefore time.Time // YouTube refuses the audio earlier: the ads before it

	Title, Author string
	Seconds       int
}

type playerResponse struct {
	PlayabilityStatus struct{ Status, Reason string }
	VideoDetails      struct {
		Title, Author, LengthSeconds string
	}
	StreamingData struct {
		AdaptiveFormats []struct {
			Itag            int
			URL             string
			SignatureCipher string
			MimeType        string
			Bitrate         int
			ContentLength   string
		}
	}
}

// audio finds the best Opus stream of a track.
func (c *Client) audio(ctx context.Context, videoID string) (Audio, error) {
	if err := c.session(ctx, videoID); err != nil {
		return Audio{}, err
	}
	at := time.Now()
	raw, err := c.api(ctx, "www.youtube.com", "player", tvName, tvNumber, tvVersion, tvUA, c.visitor, map[string]any{
		"videoId": videoID,
		"playbackContext": map[string]any{"contentPlaybackContext": map[string]any{
			"html5Preference": "HTML5_PREF_WANTS", "signatureTimestamp": c.sts}},
		"contentCheckOk": true, "racyCheckOk": true,
	})
	if err != nil {
		return Audio{}, err
	}
	var pr playerResponse
	if err := json.Unmarshal(raw, &pr); err != nil {
		return Audio{}, err
	}
	switch pr.PlayabilityStatus.Status {
	case "OK":
	case "UNPLAYABLE", "ERROR", "LOGIN_REQUIRED", "AGE_CHECK_REQUIRED", "CONTENT_CHECK_REQUIRED":
		reason := pr.PlayabilityStatus.Reason
		if reason == "" {
			reason = pr.PlayabilityStatus.Status
		}
		if strings.Contains(reason, "reloaded") { // the client is out of date, not the track
			c.forget()
			return Audio{}, errors.New("YouTube refuse le client : " + reason)
		}
		return Audio{}, &errRefused{reason}
	default:
		return Audio{}, fmt.Errorf("YouTube : %s %s", pr.PlayabilityStatus.Status, pr.PlayabilityStatus.Reason)
	}
	a := Audio{Title: pr.VideoDetails.Title, Author: strings.TrimSuffix(pr.VideoDetails.Author, " - Topic")}
	a.Seconds, _ = strconv.Atoi(pr.VideoDetails.LengthSeconds)
	var cipher url.Values
	for _, f := range pr.StreamingData.AdaptiveFormats {
		if !strings.HasPrefix(f.MimeType, "audio/webm") || !strings.Contains(f.MimeType, "opus") || f.Bitrate <= a.Bitrate {
			continue
		}
		size, _ := strconv.ParseInt(f.ContentLength, 10, 64)
		if size <= 0 || size > maxAudio {
			continue
		}
		a.Itag, a.Bitrate, a.Size, a.URL, cipher = f.Itag, f.Bitrate, size, f.URL, nil
		if f.SignatureCipher != "" {
			cipher, _ = url.ParseQuery(f.SignatureCipher)
			a.URL = cipher.Get("url")
		}
	}
	if a.Itag == 0 {
		return Audio{}, &errRefused{"aucun son en Opus pour ce titre"}
	}
	u, err := url.Parse(a.URL)
	if err != nil || !allowedURL(u) {
		return Audio{}, errForeign
	}
	q := u.Query()
	n, sig := q.Get("n"), cipher.Get("s")
	answers, err := c.solve(ctx, n, sig)
	if err != nil {
		c.forget()
		return Audio{}, err
	}
	if n != "" {
		q.Set("n", answers[n])
	}
	if sig != "" {
		sp := cipher.Get("sp")
		if sp == "" {
			sp = "signature"
		}
		q.Set(sp, answers[sig])
	}
	u.RawQuery = q.Encode()
	a.URL = u.String()
	wait := adWait(raw)
	a.NotBefore = at.Add(wait)
	c.noteSound(wait > 0)
	return a, nil
}

// The solver's bounds: a player script that loops or swells stops there,
// instead of holding a core and the track without end (audit V1, zone 4).
// Preparing a player takes a few seconds and well under 100 MiB.
const (
	solveTime   = 60 * time.Second
	solveMemory = 384 << 20
)

// maxAudio bounds the sound of one video: over four hours at 256 kb/s. A
// size YouTube announces past it is not taken (audit V1, zone 4).
const maxAudio = 512 << 20

// solve runs the challenges through yt-dlp's solver. Preparing the player
// takes seconds: what the solver keeps of it is saved, once per version.
func (c *Client) solve(ctx context.Context, n, sig string) (map[string]string, error) {
	var reqs []any
	if n != "" {
		reqs = append(reqs, map[string]any{"type": "n", "challenges": []string{n}})
	}
	if sig != "" {
		reqs = append(reqs, map[string]any{"type": "sig", "challenges": []string{sig}})
	}
	if len(reqs) == 0 {
		return nil, nil
	}
	c.mu.Lock()
	playerID, player := c.playerID, c.player
	c.mu.Unlock()
	// The solver's version is in the name: what one version prepared, the
	// next may not read.
	cache := filepath.Join(c.cache, "player-"+playerID+"-"+strconv.Itoa(len(player))+"-ejs"+solverVersion+".js")
	pre, err := os.ReadFile(cache)
	if err != nil {
		// No prepared player: wait for the one track preparing it, then read
		// what it saved; prepare it here if nobody did.
		slot := c.slot()
		select {
		case slot <- struct{}{}:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if pre, err = os.ReadFile(cache); err == nil {
			<-slot // prepared meanwhile: the place goes to the next
		} else {
			defer func() { <-slot }()
		}
	}
	data := map[string]any{"type": "player", "player": string(player), "requests": reqs, "output_preprocessed": true}
	if err == nil {
		data = map[string]any{"type": "preprocessed", "preprocessed_player": string(pre), "requests": reqs}
	}
	in, _ := json.Marshal(data)
	vm, err := quickjs.NewVM()
	if err != nil {
		return nil, fmt.Errorf("solveur : %w", err)
	}
	defer vm.Close()
	vm.SetMemoryLimit(solveMemory)
	_ = vm.SetEvalTimeout(solveTime)
	stop := context.AfterFunc(ctx, vm.Interrupt) // the track was dropped meanwhile
	defer stop()
	v, err := vm.Eval(solverLib+"\n"+solverGlue+"\n"+solverCore+"\nJSON.stringify(jsc.default("+string(in)+"));\n", quickjs.EvalGlobal)
	if err != nil {
		return nil, fmt.Errorf("solveur : %w", err)
	}
	out, ok := v.(string)
	if !ok {
		return nil, fmt.Errorf("solveur : %T rendu", v)
	}
	var r struct {
		Type, Error        string
		PreprocessedPlayer string `json:"preprocessed_player"`
		Responses          []struct {
			Type, Error string
			Data        map[string]string
		}
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		return nil, fmt.Errorf("solveur : %w", err)
	}
	if r.Type == "error" {
		return nil, fmt.Errorf("solveur : %s", r.Error)
	}
	if r.PreprocessedPlayer != "" {
		clearPlayers(c.cache)
		_ = os.WriteFile(cache, []byte(r.PreprocessedPlayer), 0o600)
	}
	answers := map[string]string{}
	for _, resp := range r.Responses {
		if resp.Type == "error" {
			return nil, fmt.Errorf("solveur : %s", resp.Error)
		}
		for k, v := range resp.Data {
			answers[k] = v
		}
	}
	return answers, nil
}

// slot is the one place to prepare a player.
func (c *Client) slot() chan struct{} {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.preparing == nil {
		c.preparing = make(chan struct{}, 1)
	}
	return c.preparing
}

// clearPlayers removes the prepared players of older versions.
func clearPlayers(dir string) {
	old, _ := filepath.Glob(filepath.Join(dir, "player-*.js"))
	for _, p := range old {
		_ = os.Remove(p)
	}
}

// read writes the stream to w, range after range, and counts what came.
func (c *Client) read(ctx context.Context, a Audio, w io.Writer, got func(int64)) error {
	if d := time.Until(a.NotBefore.Add(500 * time.Millisecond)); d > 0 {
		select {
		case <-time.After(d):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	const chunk = 4 << 20
	var done int64
	retried := false
	for done < a.Size {
		end := min(done+chunk, a.Size) - 1
		req, err := http.NewRequestWithContext(ctx, "GET", a.URL+"&range="+strconv.FormatInt(done, 10)+"-"+strconv.FormatInt(end, 10), nil)
		if err != nil {
			return err
		}
		req.Header.Set("User-Agent", tvUA)
		res, err := c.http.Do(req)
		if err != nil {
			return quiet(err)
		}
		if res.StatusCode == 403 && !retried { // an ad counted longer than announced
			res.Body.Close()
			retried = true
			select {
			case <-time.After(5 * time.Second):
			case <-ctx.Done():
				return ctx.Err()
			}
			continue
		}
		if res.StatusCode != 200 && res.StatusCode != 206 {
			res.Body.Close()
			if res.StatusCode == 403 {
				c.forget() // the answers may be stale: a new session next time
			}
			return fmt.Errorf("audio : %s", res.Status)
		}
		k, err := io.Copy(w, io.LimitReader(res.Body, end-done+1))
		res.Body.Close()
		if err != nil {
			return err
		}
		if k == 0 {
			return errors.New("audio : plage vide")
		}
		done += k
		got(k)
	}
	return nil
}

// adWait is how long the ads before the track last, as YouTube counts them:
// until they could be skipped, or their whole length if they cannot.
func adWait(raw []byte) time.Duration {
	var pr struct {
		AdPlacements []struct {
			AdPlacementRenderer struct {
				Config struct {
					AdPlacementConfig struct{ Kind string }
				}
				Renderer struct {
					InstreamVideoAdRenderer *struct {
						SkipOffsetMilliseconds *int
						PlayerVars             string
					}
				}
			}
		}
	}
	if json.Unmarshal(raw, &pr) != nil {
		return 0
	}
	var wait time.Duration
	for _, p := range pr.AdPlacements {
		r := p.AdPlacementRenderer
		ad := r.Renderer.InstreamVideoAdRenderer
		if r.Config.AdPlacementConfig.Kind != "AD_PLACEMENT_KIND_START" || ad == nil {
			continue
		}
		if ad.SkipOffsetMilliseconds != nil {
			wait += time.Duration(*ad.SkipOffsetMilliseconds) * time.Millisecond
			continue
		}
		q, _ := url.ParseQuery(ad.PlayerVars)
		if n, err := strconv.Atoi(q.Get("length_seconds")); err == nil {
			wait += time.Duration(n) * time.Second
		}
	}
	return min(wait, 2*time.Minute)
}
