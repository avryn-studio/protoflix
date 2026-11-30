package main

// The audio of one track: player page, TV player API, challenges, ranges.

import (
	"bytes"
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
)

// The clients YouTube accepts today. They change: keep them here, together.
const (
	webUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36"

	tvName    = "TVHTML5"
	tvNumber  = "7"
	tvVersion = "5.20260707"
	tvUA      = "Mozilla/5.0 (SMART-TV; Linux; Tizen 2.4.0) AppleWebKit/538.1 (KHTML, like Gecko) Version/2.4.0 TV Safari/538.1"

	musicName    = "WEB_REMIX"
	musicNumber  = "67"
	musicVersion = "1.20260707.12.00"
)

//go:embed lib.min.js
var solverLib string

//go:embed core.min.js
var solverCore string

var (
	reJS      = regexp.MustCompile(`"jsUrl":"/s/player/([0-9a-zA-Z_-]+)/`)
	reVisitor = regexp.MustCompile(`"VISITOR_DATA":"([^"]+)"`)
	reSTS     = regexp.MustCompile(`(?:signatureTimestamp|sts)\s*:\s*([0-9]{5})`)
)

// Client is one session with YouTube: its cookies, and the prepared player.
type Client struct {
	http  *http.Client
	cache string // folder for prepared players

	mu       sync.Mutex
	playerID string
	player   []byte
	sts      int
	visitor  string

	sapisid, sapisid1, sapisid3 string // an account's cookies (account.go)
	bearer                      string // a TV sign-in's token (tvlogin.go)

	formats  []string // the audio formats of the last player response
	lastWait time.Duration

	Log func(format string, args ...any)
}

func NewClient(cache string) *Client {
	jar, _ := cookiejar.New(nil)
	u, _ := url.Parse("https://www.youtube.com/")
	consent := []*http.Cookie{{Name: "PREF", Value: "hl=en&tz=UTC"}, {Name: "SOCS", Value: "CAI"}}
	jar.SetCookies(u, consent)
	mu, _ := url.Parse("https://music.youtube.com/")
	jar.SetCookies(mu, consent)
	// An HTTP/2 connection that stops answering is pinged, then dropped:
	// without it, every request after it waits for its timeout.
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.HTTP2 = &http.HTTP2Config{SendPingTimeout: 10 * time.Second, PingTimeout: 10 * time.Second}
	return &Client{http: &http.Client{Jar: jar, Timeout: 20 * time.Second, Transport: t}, cache: cache, Log: func(string, ...any) {}}
}

func (c *Client) get(u, ua string) ([]byte, error) {
	req, _ := http.NewRequest("GET", u, nil)
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept-Language", "en-us,en;q=0.5")
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("GET %s: %s", u, res.Status)
	}
	return io.ReadAll(res.Body)
}

func (c *Client) api(host, ep, name, number, version, ua, visitor string, body map[string]any) ([]byte, error) {
	cl := map[string]any{"clientName": name, "clientVersion": version, "hl": "en", "timeZone": "UTC", "utcOffsetMinutes": 0}
	if name == tvName {
		cl["deviceMake"], cl["deviceModel"], cl["osName"], cl["osVersion"], cl["userAgent"] = "Samsung", "UKS9800", "Tizen", "2.4.0", ua
	}
	body["context"] = map[string]any{"client": cl}
	b, _ := json.Marshal(body)
	var res *http.Response
	var err error
	for try := range 2 {
		req, _ := http.NewRequest("POST", "https://"+host+"/youtubei/v1/"+ep+"?prettyPrint=false", bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", ua)
		req.Header.Set("X-YouTube-Client-Name", number)
		req.Header.Set("X-YouTube-Client-Version", version)
		req.Header.Set("Origin", "https://"+host)
		if visitor != "" {
			req.Header.Set("X-Goog-Visitor-Id", visitor)
		}
		if c.bearer != "" && name == tvName { // the TV sign-in only works for the TV client
			req.Header.Set("Authorization", c.bearer)
		} else if auth := c.authorization("https://" + host); auth != "" && c.bearer == "" {
			req.Header.Set("Authorization", auth)
			req.Header.Set("X-Origin", "https://"+host)
			req.Header.Set("X-Goog-AuthUser", "0")
		}
		if res, err = c.http.Do(req); err == nil {
			break
		}
		if try == 0 {
			// Once more, on a new connection.
			c.Log("%s: %v; once more", ep, err)
			c.http.CloseIdleConnections()
		}
	}
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("%s: %s", ep, res.Status)
	}
	return raw, nil
}

// session reads the watch page once: player version and visitor.
func (c *Client) session(videoID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.playerID != "" {
		return nil
	}
	page, err := c.get("https://www.youtube.com/watch?v="+videoID, webUA)
	if err != nil {
		return err
	}
	m := reJS.FindSubmatch(page)
	if m == nil {
		return errors.New("no player in the watch page")
	}
	if v := reVisitor.FindSubmatch(page); v != nil {
		c.visitor = string(v[1])
	}
	c.playerID = string(m[1])
	variant := os.Getenv("YTM_VARIANT")
	if variant == "" {
		// The phone player: the same answers, the smallest (1.8 MB against 2.6).
		variant = "player-plasma-ias-phone-en_US.vflset/base.js"
	}
	c.player, err = c.get("https://www.youtube.com/s/player/"+c.playerID+"/"+variant, webUA)
	if err != nil {
		return err
	}
	sm := reSTS.FindSubmatch(c.player)
	if sm == nil {
		return errors.New("no signature timestamp in the player")
	}
	c.sts, _ = strconv.Atoi(string(sm[1]))
	return nil
}

// Format is one audio stream, ready to read.
type Format struct {
	Itag      int
	Mime      string
	Bitrate   int
	Size      int64
	URL       string
	NotBefore time.Time // the server refuses earlier (the pre-roll ad)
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
			AudioQuality    string
		}
	}
}

// Audio finds the best Opus stream of a track (an AAC one if none).
func (c *Client) Audio(videoID string) (Format, error) {
	if err := c.session(videoID); err != nil {
		return Format{}, err
	}
	at := time.Now()
	raw, err := c.api("www.youtube.com", "player", tvName, tvNumber, tvVersion, tvUA, c.visitor, map[string]any{
		"videoId": videoID,
		"playbackContext": map[string]any{"contentPlaybackContext": map[string]any{
			"html5Preference": "HTML5_PREF_WANTS", "signatureTimestamp": c.sts}},
		"contentCheckOk": true, "racyCheckOk": true,
	})
	if err != nil {
		return Format{}, err
	}
	var pr playerResponse
	if err := json.Unmarshal(raw, &pr); err != nil {
		return Format{}, err
	}
	if pr.PlayabilityStatus.Status != "OK" {
		return Format{}, fmt.Errorf("%s: %s", pr.PlayabilityStatus.Status, pr.PlayabilityStatus.Reason)
	}
	wait := adWait(raw)
	c.Log("ad wait %v, ads %v", wait, bytes.Contains(raw, []byte("AD_PLACEMENT_KIND_START")))
	if os.Getenv("YTM_DUMP") != "" {
		os.WriteFile(filepath.Join(c.cache, "pr-"+videoID+".json"), raw, 0o600)
	}
	c.formats = c.formats[:0]
	for _, f := range pr.StreamingData.AdaptiveFormats {
		if strings.HasPrefix(f.MimeType, "audio/") {
			c.formats = append(c.formats, fmt.Sprintf("itag %d, %s, %d kb/s, %s", f.Itag, f.MimeType, f.Bitrate/1000, f.AudioQuality))
		}
	}
	var best Format
	var cipher url.Values
	for _, f := range pr.StreamingData.AdaptiveFormats {
		opus := bytes.HasPrefix([]byte(f.MimeType), []byte("audio/webm"))
		aac := bytes.HasPrefix([]byte(f.MimeType), []byte("audio/mp4"))
		if !opus && !aac {
			continue
		}
		better := best.Itag == 0 ||
			(opus && !bytes.HasPrefix([]byte(best.Mime), []byte("audio/webm"))) ||
			(opus == bytes.HasPrefix([]byte(best.Mime), []byte("audio/webm")) && f.Bitrate > best.Bitrate)
		if !better {
			continue
		}
		size, _ := strconv.ParseInt(f.ContentLength, 10, 64)
		best = Format{Itag: f.Itag, Mime: f.MimeType, Bitrate: f.Bitrate, Size: size, URL: f.URL}
		cipher = nil
		if f.SignatureCipher != "" {
			cipher, _ = url.ParseQuery(f.SignatureCipher)
			best.URL = cipher.Get("url")
		}
	}
	if best.Itag == 0 || best.Size == 0 {
		return Format{}, errors.New("no audio stream")
	}
	u, err := url.Parse(best.URL)
	if err != nil {
		return Format{}, err
	}
	q := u.Query()
	n, sig := q.Get("n"), cipher.Get("s")
	answers, err := c.solve(n, sig)
	if err != nil {
		return Format{}, err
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
	best.URL = u.String()
	best.NotBefore = at.Add(wait)
	c.lastWait = wait
	return best, nil
}

// solve runs the challenges through yt-dlp's solver. Parsing the player takes
// seconds under QuickJS: what it keeps of it is saved, once per player version.
func (c *Client) solve(n, sig string) (map[string]string, error) {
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
	cache := filepath.Join(c.cache, "player-"+c.playerID+"-"+strconv.Itoa(len(c.player))+".js")
	data := map[string]any{"type": "player", "player": string(c.player), "requests": reqs, "output_preprocessed": true}
	if pre, err := os.ReadFile(cache); err == nil {
		data = map[string]any{"type": "preprocessed", "preprocessed_player": string(pre), "requests": reqs}
	}
	t := time.Now()
	in, _ := json.Marshal(data)
	vm, err := quickjs.NewVM()
	if err != nil {
		return nil, fmt.Errorf("solver: %w", err)
	}
	defer vm.Close()
	v, err := vm.Eval(solverLib+"\nObject.assign(globalThis, lib);\n"+solverCore+"\nJSON.stringify(jsc("+string(in)+"));\n", quickjs.EvalGlobal)
	if err != nil {
		return nil, fmt.Errorf("solver: %w", err)
	}
	out, ok := v.(string)
	if !ok {
		return nil, fmt.Errorf("solver: %T returned", v)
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
		return nil, fmt.Errorf("solver output: %w", err)
	}
	if r.Type == "error" {
		return nil, fmt.Errorf("solver: %s", r.Error)
	}
	if r.PreprocessedPlayer != "" {
		os.WriteFile(cache, []byte(r.PreprocessedPlayer), 0o600)
	}
	answers := map[string]string{}
	for _, resp := range r.Responses {
		if resp.Type == "error" {
			return nil, fmt.Errorf("solver: %s", resp.Error)
		}
		for k, v := range resp.Data {
			answers[k] = v
		}
	}
	c.Log("solved in %v", time.Since(t).Round(time.Millisecond))
	return answers, nil
}

// Read writes the stream to w, in ranges of chunk bytes (net.fetch allows 8 MiB).
func (c *Client) Read(f Format, w io.Writer, chunk int64) error {
	if d := time.Until(f.NotBefore.Add(500 * time.Millisecond)); d > 0 {
		time.Sleep(d)
	}
	var got int64
	retried := false
	for got < f.Size {
		end := min(got+chunk, f.Size) - 1
		req, _ := http.NewRequest("GET", f.URL+"&range="+strconv.FormatInt(got, 10)+"-"+strconv.FormatInt(end, 10), nil)
		req.Header.Set("User-Agent", tvUA)
		res, err := c.http.Do(req)
		if err != nil {
			return err
		}
		if res.StatusCode == 403 && !retried {
			res.Body.Close()
			retried = true
			c.Log("403 at %d bytes: once more in 5 s", got)
			time.Sleep(5 * time.Second)
			continue
		}
		if res.StatusCode != 200 && res.StatusCode != 206 {
			res.Body.Close()
			return fmt.Errorf("audio: %s", res.Status)
		}
		k, err := io.Copy(w, res.Body)
		res.Body.Close()
		if err != nil {
			return err
		}
		if k == 0 {
			return errors.New("audio: empty range")
		}
		got += k
	}
	return nil
}

// adWait is how long the ads before the track last, as the server counts them:
// until they could be skipped, or their whole length if they cannot. The audio
// is refused before (403).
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
	return wait
}
