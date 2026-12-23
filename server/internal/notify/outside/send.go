package outside

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"protoflix/server/internal/platform/outbound"
)

const telegramAPI = "api.telegram.org"

var (
	discordHosts  = []string{"discord.com", "discordapp.com", "canary.discord.com", "ptb.discord.com"}
	discordPath   = regexp.MustCompile(`^/api(/v\d{1,2})?/webhooks/\d{1,24}/[A-Za-z0-9_-]{1,200}$`)
	telegramToken = regexp.MustCompile(`^\d{1,20}:[A-Za-z0-9_-]{20,100}$`)
	telegramChat  = regexp.MustCompile(`^(-?\d{1,20}|@[A-Za-z0-9_]{1,64})$`)
	ntfyTopic     = regexp.MustCompile(`^/[A-Za-z0-9_-]{1,64}$`)
	headerToken   = regexp.MustCompile(`^[\x21-\x7e]{1,512}$`)
)

// checkAddress refuses what cannot be this service's address, and puts it in
// the one form it is kept in.
func checkAddress(d *Destination) error {
	c := &d.Secret
	if d.Local && (d.Kind == Discord || d.Kind == Telegram) {
		return errLocalRefused
	}
	if d.Kind == Telegram {
		c.URL = ""
		if !telegramToken.MatchString(c.Token) {
			return errBadToken
		}
		if !telegramChat.MatchString(c.Chat) {
			return errBadChat
		}
		return nil
	}
	c.Chat = ""
	u, err := url.Parse(c.URL)
	if err != nil || len(c.URL) > 2000 || u.Hostname() == "" || u.User != nil || u.Opaque != "" || u.Scheme != "https" && u.Scheme != "http" {
		return errBadURL
	}
	if u.Scheme == "http" && !d.Local {
		return errNeedsHTTPS
	}
	u.Fragment = ""
	switch d.Kind {
	case Discord:
		c.Token = ""
		u.Path = strings.TrimRight(u.Path, "/")
		if !slices.Contains(discordHosts, strings.ToLower(u.Host)) || !discordPath.MatchString(u.Path) {
			return errBadURL
		}
		u.RawQuery = ""
	case Ntfy:
		u.Path = strings.TrimRight(u.Path, "/")
		if !ntfyTopic.MatchString(u.Path) {
			return errBadURL
		}
		u.RawQuery = ""
		if c.Token != "" && !headerToken.MatchString(c.Token) {
			return errBadToken
		}
	case Webhook:
		c.Token = ""
	}
	c.URL = u.String()
	return nil
}

func sameOrigin(a, b string) bool {
	x, err := url.Parse(a)
	if err != nil {
		return false
	}
	y, err := url.Parse(b)
	return err == nil && x.Scheme == y.Scheme && strings.EqualFold(x.Host, y.Host)
}

func newKey() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return "pfwh_" + base64.RawURLEncoding.EncodeToString(b)
}

// failure is why a message did not arrive: a stable code, and nothing that
// could quote an address.
type failure struct {
	code  string
	final bool          // trying again would change nothing
	after time.Duration // the service asked to wait
}

// maxRetryAfter bounds the pause a service may ask for.
const maxRetryAfter = time.Hour

// send tries once to reach a destination.
func (s *Service) send(ctx context.Context, d Destination, e Event) *failure {
	if d.Unreadable {
		return &failure{code: "secret_unreadable", final: true}
	}
	locale := ""
	if s.o.Locale != nil {
		locale = s.o.Locale(ctx)
	}
	target, header, body, err := request(d, e, say(locale, e), s.o.Now())
	if err != nil {
		return &failure{code: "secret_unreadable", final: true}
	}
	u, err := url.Parse(target)
	if err != nil {
		return &failure{code: "secret_unreadable", final: true}
	}
	// One client per try, for this one host. A redirect is never followed: it
	// would carry the message, and its token, where nobody chose to send it.
	c := outbound.New(outbound.Options{Hosts: []string{u.Hostname()}, LocalNetwork: d.Local, OnlyLocal: d.Local, AllowHTTP: d.Local,
		NoRedirects: true, Timeout: s.o.Timeout, MaxHeaderBytes: 64 << 10, RoundTripper: s.o.RoundTripper})
	defer c.CloseIdle()
	req, err := http.NewRequest(http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return &failure{code: "secret_unreadable", final: true}
	}
	req.Header = header
	resp, err := c.Do(ctx, req)
	if err != nil {
		return &failure{code: reasonOf(err), final: errors.Is(err, outbound.ErrPrivateAddress) || errors.Is(err, outbound.ErrPublicAddress)}
	}
	// The status says it all; the body is neither kept nor logged.
	_, _ = io.CopyN(io.Discard, resp.Body, 64<<10)
	resp.Body.Close()
	return failureOf(resp)
}

func reasonOf(err error) string {
	var ne net.Error
	var ce *tls.CertificateVerificationError
	switch {
	case errors.Is(err, outbound.ErrPrivateAddress):
		return "private_address"
	case errors.Is(err, outbound.ErrPublicAddress):
		return "public_address"
	case errors.As(err, &ce):
		return "certificate"
	case errors.As(err, &ne) && ne.Timeout():
		return "timeout"
	}
	return "unreachable"
}

func failureOf(resp *http.Response) *failure {
	c := resp.StatusCode
	switch {
	case c >= 200 && c < 300:
		return nil
	case c >= 300 && c < 400:
		return &failure{code: "redirected", final: true}
	case c == http.StatusUnauthorized || c == http.StatusForbidden:
		return &failure{code: "unauthorized", final: true}
	case c == http.StatusNotFound || c == http.StatusGone:
		return &failure{code: "address_unknown", final: true}
	case c == http.StatusTooManyRequests:
		return &failure{code: "rate_limited", after: retryAfter(resp)}
	case c >= 500 || c == http.StatusRequestTimeout || c == http.StatusTooEarly:
		return &failure{code: "service_error", after: retryAfter(resp)}
	}
	return &failure{code: "refused", final: true}
}

func retryAfter(resp *http.Response) time.Duration {
	// Discord gives fractions of a second.
	n, err := strconv.ParseFloat(strings.TrimSpace(resp.Header.Get("Retry-After")), 64)
	if err != nil || !(n > 0) {
		return 0
	}
	return time.Duration(min(n, maxRetryAfter.Seconds()) * float64(time.Second))
}

// SignatureHeader and the others go with a webhook's body. The signature is
// "sha256=" and the hex HMAC-SHA256, under the destination's secret, of the
// timestamp, a dot, and the body as sent.
const (
	SignatureHeader = "X-Protoflix-Signature"
	TimestampHeader = "X-Protoflix-Timestamp"
	DeliveryHeader  = "X-Protoflix-Delivery"
)

// Sign returns the signature of a webhook's body.
func Sign(key, stamp string, body []byte) string {
	m := hmac.New(sha256.New, []byte(key))
	m.Write([]byte(stamp + "."))
	m.Write(body)
	return "sha256=" + hex.EncodeToString(m.Sum(nil))
}

// request writes a message in the service's own form.
func request(d Destination, e Event, w words, now time.Time) (target string, h http.Header, body []byte, err error) {
	h = http.Header{"Content-Type": {"application/json"}}
	target = d.Secret.URL
	var v any
	switch d.Kind {
	case Discord:
		v = map[string]any{
			"content": "**" + escapeDiscord(w.title) + "**\n" + escapeDiscord(w.text),
			// Nobody is called, whatever a file is named.
			"allowed_mentions": map[string]any{"parse": []string{}},
			"flags":            4, // no preview of a link
		}
	case Telegram:
		target = "https://" + telegramAPI + "/bot" + d.Secret.Token + "/sendMessage"
		v = map[string]any{
			"chat_id":              d.Secret.Chat,
			"text":                 "<b>" + escapeTelegram(w.title) + "</b>\n" + escapeTelegram(w.text),
			"parse_mode":           "HTML",
			"link_preview_options": map[string]any{"is_disabled": true},
		}
	case Ntfy:
		u, perr := url.Parse(d.Secret.URL)
		if perr != nil {
			return "", nil, nil, perr
		}
		// Published as JSON at the server's root: a header would not carry accents.
		topic := strings.TrimPrefix(u.Path, "/")
		u.Path = "/"
		target = u.String()
		v = map[string]any{"topic": topic, "title": w.title, "message": w.text, "priority": w.priority}
		if d.Secret.Token != "" {
			h.Set("Authorization", "Bearer "+d.Secret.Token)
		}
	case Webhook:
		if d.Secret.Key == "" {
			return "", nil, nil, errors.New("no signing secret")
		}
		params := e.Params
		if params == nil {
			params = map[string]string{}
		}
		v = map[string]any{"id": e.ID, "kind": e.Kind, "title": w.title, "message": w.text, "params": params, "at": e.At.UTC().Format(time.RFC3339)}
	}
	if body, err = json.Marshal(v); err != nil {
		return "", nil, nil, err
	}
	if d.Kind == Webhook {
		stamp := strconv.FormatInt(now.Unix(), 10)
		h.Set(TimestampHeader, stamp)
		h.Set(DeliveryHeader, e.ID)
		h.Set(SignatureHeader, Sign(d.Secret.Key, stamp, body))
	}
	return target, h, body, nil
}
