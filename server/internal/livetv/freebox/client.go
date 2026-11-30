// Package freebox talks to a Freebox OS box on the local network: discovery,
// app pairing, sessions, the multiposte TV playlist and PVR recordings.
//
// Only documented endpoints are used (dev.freebox.fr/sdk/os). The PVR API is
// documented as unstable; its decoding is lenient. The TV API is not
// documented, so channels come from the multiposte playlist instead.
//
// Network rules: the client only talks to mafreebox.freebox.fr or a private
// address discovered on the LAN, never follows redirects, and caps every
// response size. The app token and session token never appear in errors.
package freebox

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DefaultHost is the name every Freebox answers to on its own LAN.
const DefaultHost = "mafreebox.freebox.fr"

const (
	maxJSON     = 1 << 20 // 1 MiB
	maxPlaylist = 4 << 20 // 4 MiB
)

// ErrHostNotAllowed is returned for a host that is neither the Freebox name
// nor a private (LAN) address.
var ErrHostNotAllowed = errors.New("freebox: host must be mafreebox.freebox.fr or a private address")

// ErrNotPaired means the client has no app token yet.
var ErrNotPaired = errors.New("freebox: not paired")

// ErrRedirect means the box (or something in its place) answered with a
// redirect, which the client never follows.
var ErrRedirect = errors.New("freebox: unexpected redirect")

// APIError is an error reported by Freebox OS in its response envelope.
type APIError struct {
	Code string // error_code, e.g. "auth_required", "insufficient_rights"
	Msg  string // msg, human-readable (French) text from the box
}

func (e *APIError) Error() string { return "freebox: " + e.Code + ": " + e.Msg }

// IsAPIError reports whether err is an APIError with one of codes.
func IsAPIError(err error, codes ...string) bool {
	var ae *APIError
	if !errors.As(err, &ae) {
		return false
	}
	for _, c := range codes {
		if ae.Code == c {
			return true
		}
	}
	return false
}

// UnreachableError wraps a transport failure (DNS, refused, timeout…).
type UnreachableError struct{ Err error }

func (e *UnreachableError) Error() string { return "freebox: unreachable: " + e.Err.Error() }
func (e *UnreachableError) Unwrap() error { return e.Err }

// AllowedHost reports whether host (without port) may be contacted.
func AllowedHost(host string) bool {
	if strings.EqualFold(host, DefaultHost) {
		return true
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && (ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast())
}

// Info is what GET /api_version returns (no authentication needed).
type Info struct {
	UID            string `json:"uid"`
	DeviceName     string `json:"device_name"`
	APIVersion     string `json:"api_version"`
	APIBaseURL     string `json:"api_base_url"`
	DeviceType     string `json:"device_type"`
	APIDomain      string `json:"api_domain"`
	HTTPSAvailable bool   `json:"https_available"`
	HTTPSPort      int    `json:"https_port"`
}

// Model returns a readable box model from device_type
// ("FreeboxServer7,1" → "Freebox Server 7"), or the device name.
func (i Info) Model() string {
	t := i.DeviceType
	if name, rest, ok := strings.Cut(t, "FreeboxServer"); ok && name == "" {
		major, _, _ := strings.Cut(rest, ",")
		if major != "" {
			return "Freebox Server " + major
		}
	}
	if i.DeviceName != "" {
		return i.DeviceName
	}
	return "Freebox"
}

// Options configure a Client.
type Options struct {
	// Host is the box address: DefaultHost or a private IP, optionally with
	// a port. Default: DefaultHost.
	Host string
	// Scheme is "http" (default) or "https". On the LAN the box serves both;
	// HTTPS uses Free's own CA, so plain HTTP is the default.
	Scheme string
	// AppID identifies the application to the box (fixed for ProtoFlix).
	AppID string
	// Timeout per request. Default: 10 s.
	Timeout time.Duration
	// Transport overrides the HTTP transport (tests).
	Transport http.RoundTripper
}

// Client is safe for concurrent use.
type Client struct {
	base  url.URL // scheme://host
	appID string
	http  *http.Client

	mu       sync.Mutex
	prefix   string // "/api/v8/", from discovery
	appToken string
	session  string
}

// New returns a client for the box at o.Host.
func New(o Options) (*Client, error) {
	if o.Host == "" {
		o.Host = DefaultHost
	}
	if o.Scheme == "" {
		o.Scheme = "http"
	}
	if o.Scheme != "http" && o.Scheme != "https" {
		return nil, fmt.Errorf("freebox: scheme %q not supported", o.Scheme)
	}
	host := o.Host
	if h, _, err := net.SplitHostPort(o.Host); err == nil {
		host = h
	}
	if !AllowedHost(host) {
		return nil, ErrHostNotAllowed
	}
	if o.AppID == "" {
		return nil, errors.New("freebox: app id required")
	}
	if o.Timeout <= 0 {
		o.Timeout = 10 * time.Second
	}
	return &Client{
		base:  url.URL{Scheme: o.Scheme, Host: o.Host},
		appID: o.AppID,
		http: &http.Client{
			Timeout:   o.Timeout,
			Transport: o.Transport,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

// Host returns the configured host (with port if any).
func (c *Client) Host() string { return c.base.Host }

// SetAppToken installs the app token obtained at pairing. It drops any
// session opened with a previous token.
func (c *Client) SetAppToken(token string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if token != c.appToken {
		c.appToken = token
		c.session = ""
	}
}

// Paired reports whether an app token is installed.
func (c *Client) Paired() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.appToken != ""
}

// Discover reads /api_version and fixes the API prefix for later calls.
func (c *Client) Discover(ctx context.Context) (Info, error) {
	var info Info
	resp, err := c.send(ctx, http.MethodGet, "/api_version", nil, nil)
	if err != nil {
		return info, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return info, fmt.Errorf("freebox: api_version: HTTP %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxJSON)).Decode(&info); err != nil {
		return info, fmt.Errorf("freebox: api_version: %w", err)
	}
	prefix, err := apiPrefix(info)
	if err != nil {
		return info, err
	}
	c.mu.Lock()
	c.prefix = prefix
	c.mu.Unlock()
	return info, nil
}

// apiPrefix builds "/api/v<major>/" from api_base_url and api_version.
func apiPrefix(info Info) (string, error) {
	base := info.APIBaseURL
	if base == "" {
		base = "/api/"
	}
	if !strings.HasPrefix(base, "/") || strings.Contains(base, "..") || strings.ContainsAny(base, "?#") {
		return "", fmt.Errorf("freebox: unexpected api_base_url")
	}
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	major, _, _ := strings.Cut(info.APIVersion, ".")
	n, err := strconv.Atoi(major)
	if err != nil || n < 1 || n > 99 {
		return "", fmt.Errorf("freebox: unexpected api_version %q", info.APIVersion)
	}
	// Login v4+ is what this client speaks; newer boxes keep it.
	if n < 4 {
		return "", fmt.Errorf("freebox: API v%d too old (v4 or later required)", n)
	}
	return base + "v" + strconv.Itoa(n) + "/", nil
}

// AppInfo describes the application in a pairing request; the box shows
// AppName and DeviceName on its screen.
type AppInfo struct {
	AppName    string
	AppVersion string
	DeviceName string
}

// RequestAuthorization asks the box for an app token. The owner must then
// confirm on the Freebox Server's display; poll AuthorizationStatus with the
// returned track id. The token is only valid once granted.
func (c *Client) RequestAuthorization(ctx context.Context, app AppInfo) (appToken string, trackID int, err error) {
	body := map[string]string{
		"app_id":      c.appID,
		"app_name":    app.AppName,
		"app_version": app.AppVersion,
		"device_name": app.DeviceName,
	}
	var out struct {
		AppToken string `json:"app_token"`
		TrackID  int    `json:"track_id"`
	}
	if err := c.call(ctx, http.MethodPost, "login/authorize/", body, &out, false); err != nil {
		return "", 0, err
	}
	if out.AppToken == "" {
		return "", 0, errors.New("freebox: authorize: empty app token")
	}
	return out.AppToken, out.TrackID, nil
}

// Authorization status values.
const (
	StatusUnknown = "unknown" // the app token is invalid or was revoked
	StatusPending = "pending" // waiting for the owner on the box
	StatusTimeout = "timeout" // the owner did not answer in time
	StatusGranted = "granted"
	StatusDenied  = "denied"
)

// AuthorizationStatus returns the status of a pairing request.
func (c *Client) AuthorizationStatus(ctx context.Context, trackID int) (string, error) {
	var out struct {
		Status string `json:"status"`
	}
	if err := c.call(ctx, http.MethodGet, "login/authorize/"+strconv.Itoa(trackID), nil, &out, false); err != nil {
		return "", err
	}
	switch out.Status {
	case StatusUnknown, StatusPending, StatusTimeout, StatusGranted, StatusDenied:
		return out.Status, nil
	}
	return "", fmt.Errorf("freebox: unexpected authorization status %q", out.Status)
}

// Permissions granted to the app's session (keys as named by the box:
// "settings", "pvr", "explorer", "tv"…).
type Permissions map[string]bool

// OpenSession logs in with the app token (challenge-response) and keeps
// the session token for later calls.
func (c *Client) OpenSession(ctx context.Context) (Permissions, error) {
	c.mu.Lock()
	token := c.appToken
	c.mu.Unlock()
	if token == "" {
		return nil, ErrNotPaired
	}
	var login struct {
		Challenge string `json:"challenge"`
	}
	if err := c.call(ctx, http.MethodGet, "login/", nil, &login, false); err != nil {
		return nil, err
	}
	var out struct {
		SessionToken string      `json:"session_token"`
		Permissions  Permissions `json:"permissions"`
	}
	body := map[string]string{"app_id": c.appID, "password": Password(token, login.Challenge)}
	if err := c.call(ctx, http.MethodPost, "login/session/", body, &out, false); err != nil {
		return nil, err
	}
	if out.SessionToken == "" {
		return nil, errors.New("freebox: login: empty session token")
	}
	c.mu.Lock()
	if c.appToken == token { // not re-paired meanwhile
		c.session = out.SessionToken
	}
	c.mu.Unlock()
	return out.Permissions, nil
}

// Password is the login answer: hex(HMAC-SHA1(key = app token, challenge)).
func Password(appToken, challenge string) string {
	m := hmac.New(sha1.New, []byte(appToken))
	m.Write([]byte(challenge))
	return hex.EncodeToString(m.Sum(nil))
}

// Logout closes the current session, if any.
func (c *Client) Logout(ctx context.Context) error {
	c.mu.Lock()
	had := c.session != ""
	c.mu.Unlock()
	if !had {
		return nil
	}
	err := c.call(ctx, http.MethodPost, "login/logout/", nil, nil, true)
	c.mu.Lock()
	c.session = ""
	c.mu.Unlock()
	return err
}

// Recording is a finished PVR recording (Frecord). The PVR API is unstable,
// so unknown fields are ignored and the id accepts a number or a string.
type Recording struct {
	ID             FlexID `json:"id"`
	Media          string `json:"media"`
	Path           string `json:"path"`
	Filename       string `json:"filename"`
	ByteSize       int64  `json:"byte_size"`
	State          string `json:"state"`
	Error          string `json:"error"`
	ChannelUUID    string `json:"channel_uuid"`
	ChannelName    string `json:"channel_name"`
	ChannelQuality string `json:"channel_quality"`
	Name           string `json:"name"`
	Subname        string `json:"subname"`
	Start          int64  `json:"start"` // Unix seconds
	End            int64  `json:"end"`
	Secure         bool   `json:"secure"`
}

// FlexID decodes a JSON number or string into a string.
type FlexID string

func (f *FlexID) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) > 0 && b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*f = FlexID(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	*f = FlexID(n.String())
	return nil
}

// FinishedRecordings lists recordings stored on the box (needs the "pvr"
// permission).
func (c *Client) FinishedRecordings(ctx context.Context) ([]Recording, error) {
	var out []Recording
	if err := c.call(ctx, http.MethodGet, "pvr/finished/", nil, &out, true); err != nil {
		return nil, err
	}
	return out, nil
}

// Download opens a file stored on the box (path as the box gives it, e.g.
// a recording's path) for streaming, forwarding an optional Range header.
// The caller closes the body. Needs the "explorer" permission.
func (c *Client) Download(ctx context.Context, path, rangeHeader string) (*http.Response, error) {
	if path == "" || strings.ContainsAny(path, "/?#\\") && !isBase64Path(path) {
		return nil, errors.New("freebox: invalid file path")
	}
	header := http.Header{}
	if rangeHeader != "" {
		header.Set("Range", rangeHeader)
	}
	for attempt := 0; ; attempt++ {
		h, err := c.authHeader(ctx)
		if err != nil {
			return nil, err
		}
		header.Set("X-Fbx-App-Auth", h)
		resp, err := c.send(ctx, http.MethodGet, c.apiPath("dl/"+url.PathEscape(path)), header, nil)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusPartialContent {
			return resp, nil
		}
		apiErr := readEnvelopeError(resp)
		if attempt == 0 && IsAPIError(apiErr, "auth_required", "invalid_session") {
			c.dropSession()
			continue
		}
		return nil, apiErr
	}
}

// isBase64Path accepts the box's base64-encoded file paths (which may hold
// '/' from the standard alphabet).
func isBase64Path(p string) bool {
	for _, r := range p {
		if !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '+' || r == '/' || r == '=' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

// Playlist fetches the multiposte playlist (LAN only, no authentication).
func (c *Client) Playlist(ctx context.Context) ([]Channel, error) {
	resp, err := c.send(ctx, http.MethodGet, "/freeboxtv/playlist.m3u", nil, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("freebox: playlist: HTTP %d", resp.StatusCode)
	}
	return ParsePlaylist(io.LimitReader(resp.Body, maxPlaylist), c.base.Hostname())
}

// ---------- plumbing ----------

func (c *Client) apiPath(rel string) string {
	c.mu.Lock()
	p := c.prefix
	c.mu.Unlock()
	if p == "" {
		p = "/api/v4/" // login and pvr exist since v4; Discover refines it
	}
	return p + rel
}

func (c *Client) dropSession() {
	c.mu.Lock()
	c.session = ""
	c.mu.Unlock()
}

// authHeader returns the session token, opening a session if needed.
func (c *Client) authHeader(ctx context.Context) (string, error) {
	c.mu.Lock()
	s := c.session
	c.mu.Unlock()
	if s != "" {
		return s, nil
	}
	if _, err := c.OpenSession(ctx); err != nil {
		return "", err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.session == "" {
		return "", ErrNotPaired
	}
	return c.session, nil
}

// call performs an API request and decodes the envelope's result into out.
// With auth, it sends the session token and re-logs in once on expiry.
func (c *Client) call(ctx context.Context, method, rel string, in, out any, auth bool) error {
	var payload []byte
	if in != nil {
		var err error
		if payload, err = json.Marshal(in); err != nil {
			return err
		}
	}
	for attempt := 0; ; attempt++ {
		header := http.Header{}
		if in != nil {
			header.Set("Content-Type", "application/json")
		}
		if auth {
			s, err := c.authHeader(ctx)
			if err != nil {
				return err
			}
			header.Set("X-Fbx-App-Auth", s)
		}
		var body io.Reader
		if payload != nil {
			body = bytes.NewReader(payload)
		}
		resp, err := c.send(ctx, method, c.apiPath(rel), header, body)
		if err != nil {
			return err
		}
		err = decodeEnvelope(resp, out)
		if auth && attempt == 0 && IsAPIError(err, "auth_required", "invalid_session") {
			c.dropSession()
			continue
		}
		return err
	}
}

func (c *Client) send(ctx context.Context, method, path string, header http.Header, body io.Reader) (*http.Response, error) {
	u := c.base
	u.Path = path
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, err
	}
	for k, v := range header {
		req.Header[k] = v
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &UnreachableError{Err: stripURL(err)}
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		resp.Body.Close()
		return nil, ErrRedirect
	}
	return resp, nil
}

// stripURL removes the request URL from a transport error (it is harmless
// today, but keeps error text stable and free of query strings).
func stripURL(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

type envelope struct {
	Success   bool            `json:"success"`
	Result    json.RawMessage `json:"result"`
	ErrorCode string          `json:"error_code"`
	Msg       string          `json:"msg"`
}

func decodeEnvelope(resp *http.Response, out any) error {
	defer resp.Body.Close()
	var env envelope
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxJSON)).Decode(&env); err != nil {
		return fmt.Errorf("freebox: HTTP %d: undecodable response", resp.StatusCode)
	}
	if !env.Success {
		code := env.ErrorCode
		if code == "" {
			code = "http_" + strconv.Itoa(resp.StatusCode)
		}
		return &APIError{Code: code, Msg: env.Msg}
	}
	if out == nil || len(env.Result) == 0 || string(env.Result) == "null" {
		return nil
	}
	if err := json.Unmarshal(env.Result, out); err != nil {
		return fmt.Errorf("freebox: unexpected result: %w", err)
	}
	return nil
}

func readEnvelopeError(resp *http.Response) error {
	err := decodeEnvelope(resp, nil)
	if err == nil {
		return fmt.Errorf("freebox: HTTP %d", resp.StatusCode)
	}
	return err
}
