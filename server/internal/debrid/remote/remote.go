// Package remote carries the debrid port over the module protocol (ADR 0024): the
// server asks, a confined program answers. Both sides are here, so that the words
// on the wire live in one place. The provider's token stays with the server, sealed,
// and goes along with each call: the program keeps nothing.
package remote

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"protoflix/server/internal/debrid"
	"protoflix/server/internal/modules/protocol"
)

// The calls a debrid module answers.
const (
	MethodConnect = "debrid.connect"
	MethodUnlock  = "debrid.unlock"
	MethodSubmit  = "debrid.submit"
	MethodTorrent = "debrid.torrent"
	// MethodSubmitFile hands over a .torrent file, from module 1.4.0.
	MethodSubmitFile = "debrid.submit_file"
	// MethodHosters is optional: a module without it leaves the server's own
	// list of hosts.
	MethodHosters = "debrid.hosters"
)

// hoster: down is left out when the host is served, so that a module that
// predates it (no field) says every host is. quota is left out when unknown.
type hoster struct {
	Name    string   `json:"name"`
	Domains []string `json:"domains"`
	Down    bool     `json:"down,omitempty"`
	Quota   *quota   `json:"quota,omitempty"`
}

type quota struct {
	Unlimited   bool  `json:"unlimited,omitempty"`
	BytesPerDay int64 `json:"bytes_per_day,omitempty"`
}

// port is the quota when it says something, nil otherwise.
func (q *quota) port() *debrid.Quota {
	switch {
	case q == nil:
		return nil
	case q.Unlimited:
		return &debrid.Quota{Unlimited: true}
	case q.BytesPerDay > 0:
		return &debrid.Quota{BytesPerDay: q.BytesPerDay}
	}
	return nil
}

type hostersResult struct {
	Hosters []hoster `json:"hosters"`
}

// Bounds of a list of hosts: what a module says only routes links, but it is
// kept with the server.
const (
	maxHosters = 2000
	maxDomains = 64
)

type connectRequest struct {
	Login    string `json:"login"`
	Password string `json:"password"`
}

type connectResult struct {
	Token        string     `json:"token"`
	Name         string     `json:"name"`
	PremiumUntil *time.Time `json:"premium_until,omitempty"`
}

type unlockRequest struct {
	Token string `json:"token"`
	Link  string `json:"link"`
}

type unlockResult struct {
	Link string `json:"link"`
}

type submitRequest struct {
	Token  string `json:"token"`
	Magnet string `json:"magnet"`
}

type submitFileRequest struct {
	Token string `json:"token"`
	File  []byte `json:"file"`
}

type torrentRequest struct {
	Token string `json:"token"`
	Ref   string `json:"ref"`
}

type torrent struct {
	Ref   string  `json:"ref,omitempty"`
	Name  string  `json:"name"`
	Size  int64   `json:"size"`
	Ratio float64 `json:"ratio"`
	Peers int     `json:"peers"`
	Rate  int64   `json:"rate"`
	Link  string  `json:"link,omitempty"`
}

func wire(t debrid.Torrent, ref string) torrent {
	return torrent{Ref: ref, Name: t.Name, Size: t.Size, Ratio: t.Ratio, Peers: t.Peers, Rate: t.Rate, Link: t.Link}
}

func (t torrent) port() debrid.Torrent {
	return debrid.Torrent{Name: protocol.Text(t.Name), Size: t.Size, Ratio: t.Ratio, Peers: t.Peers, Rate: t.Rate, Link: t.Link}
}

// Caller reaches the running program.
type Caller func(ctx context.Context, method string, params, result any) error

// Provider is the server's side.
type Provider struct{ Call Caller }

const (
	callLimit = 60 * time.Second // a wedged program must not hold a job
	maxLink   = 8 << 10
	maxToken  = 8 << 10
	maxRef    = 512 // kept with the download
)

func tooLong() error {
	return &debrid.Error{Code: debrid.CodeUnavailable, Msg: "Le module de débridage a donné une réponse trop longue."}
}

func (p Provider) call(ctx context.Context, method string, params, result any) error {
	limited, cancel := context.WithTimeout(ctx, callLimit)
	defer cancel()
	err := p.Call(limited, method, params, result)
	if err != nil && limited.Err() != nil && ctx.Err() == nil {
		return &debrid.Error{Code: debrid.CodeUnavailable, Msg: "Le module de débridage ne répond pas."}
	}
	return err
}

var _ debrid.Provider = Provider{}

// failure turns what came back into the port's errors. A module chooses among
// these codes only, and its text is cleaned: it reaches the administrator's eyes.
func failure(err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	var e *protocol.Error
	if errors.As(err, &e) && slices.Contains([]string{debrid.CodeBadCredentials, debrid.CodeTokenExpired, debrid.CodeNotPremium,
		debrid.CodeRefused, debrid.CodeUnavailable}, e.Code) {
		r := &debrid.Error{Code: e.Code, Msg: protocol.Text(e.Message)}
		if e.Reason == debrid.ReasonHostBusy {
			r.Reason = e.Reason
		}
		return r
	}
	return &debrid.Error{Code: debrid.CodeUnavailable, Msg: "Le module de débridage ne répond pas."}
}

// Connect implements debrid.Provider.
func (p Provider) Connect(ctx context.Context, login, password string) (string, debrid.Account, error) {
	var r connectResult
	if err := p.call(ctx, MethodConnect, connectRequest{login, password}, &r); err != nil {
		return "", debrid.Account{}, failure(err)
	}
	if len(r.Token) > maxToken {
		return "", debrid.Account{}, tooLong()
	}
	a := debrid.Account{Name: protocol.Text(r.Name), PremiumUntil: r.PremiumUntil}
	if r.Token == "" {
		return "", a, &debrid.Error{Code: debrid.CodeUnavailable, Msg: "Le module de débridage n'a pas donné de jeton."}
	}
	return r.Token, a, nil
}

// Unlock implements debrid.Provider.
func (p Provider) Unlock(ctx context.Context, token, link string) (string, error) {
	var r unlockResult
	if err := p.call(ctx, MethodUnlock, unlockRequest{token, link}, &r); err != nil {
		return "", failure(err)
	}
	if len(r.Link) > maxLink {
		return "", tooLong()
	}
	return r.Link, nil
}

// SubmitMagnet implements debrid.Provider.
func (p Provider) SubmitMagnet(ctx context.Context, token, magnet string) (string, debrid.Torrent, error) {
	return p.submit(ctx, MethodSubmit, submitRequest{token, magnet})
}

// SubmitTorrentFile implements debrid.TorrentFiler.
func (p Provider) SubmitTorrentFile(ctx context.Context, token string, file []byte) (string, debrid.Torrent, error) {
	return p.submit(ctx, MethodSubmitFile, submitFileRequest{token, file})
}

func (p Provider) submit(ctx context.Context, method string, params any) (string, debrid.Torrent, error) {
	var r torrent
	if err := p.call(ctx, method, params, &r); err != nil {
		if method == MethodSubmitFile && protocol.IsCode(err, protocol.CodeUnknown) {
			return "", debrid.Torrent{}, debrid.ErrNoFile
		}
		return "", debrid.Torrent{}, failure(err)
	}
	if len(r.Ref) > maxRef || len(r.Link) > maxLink {
		return "", debrid.Torrent{}, tooLong()
	}
	return r.Ref, r.port(), nil
}

// Hosters implements debrid.HosterLister. Names are cleaned: lower case,
// at least one dot (a bare "com" would send every link there), 253 bytes at
// most; the rest is dropped.
func (p Provider) Hosters(ctx context.Context) ([]debrid.Hoster, error) {
	var r hostersResult
	if err := p.call(ctx, MethodHosters, struct{}{}, &r); err != nil {
		return nil, failure(err)
	}
	if len(r.Hosters) > maxHosters {
		return nil, tooLong()
	}
	out := make([]debrid.Hoster, 0, len(r.Hosters))
	for _, h := range r.Hosters {
		var ds []string
		for i, d := range h.Domains {
			if i == maxDomains {
				break
			}
			if d = CleanDomain(d); d != "" {
				ds = append(ds, d)
			}
		}
		out = append(out, debrid.Hoster{Name: protocol.Text(h.Name), Domains: ds, Down: h.Down, Quota: h.Quota.port()})
	}
	return out, nil
}

// CleanDomain is a host name fit for matching links, "" when it is not one.
func CleanDomain(d string) string {
	d = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(d)), ".")
	d = strings.TrimPrefix(d, "www.")
	if len(d) > 253 || !strings.Contains(d, ".") {
		return ""
	}
	for _, c := range d {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '.' || c == '-') {
			return ""
		}
	}
	return d
}

// Torrent implements debrid.Provider.
func (p Provider) Torrent(ctx context.Context, token, ref string) (debrid.Torrent, error) {
	var r torrent
	if err := p.call(ctx, MethodTorrent, torrentRequest{token, ref}, &r); err != nil {
		return debrid.Torrent{}, failure(err)
	}
	if len(r.Link) > maxLink {
		return debrid.Torrent{}, tooLong()
	}
	return r.port(), nil
}

// Handle answers the server's calls in a module, with the given provider.
func Handle(ctx context.Context, d debrid.Provider, method string, params json.RawMessage) (any, error) {
	read := func(v any) error {
		if err := json.Unmarshal(params, v); err != nil {
			return protocol.Errorf(protocol.CodeBadRequest, "%s", method)
		}
		return nil
	}
	switch method {
	case MethodConnect:
		var q connectRequest
		if err := read(&q); err != nil {
			return nil, err
		}
		token, a, err := d.Connect(ctx, q.Login, q.Password)
		if err != nil {
			return nil, answer(err)
		}
		return connectResult{Token: token, Name: a.Name, PremiumUntil: a.PremiumUntil}, nil
	case MethodUnlock:
		var q unlockRequest
		if err := read(&q); err != nil {
			return nil, err
		}
		l, err := d.Unlock(ctx, q.Token, q.Link)
		if err != nil {
			return nil, answer(err)
		}
		return unlockResult{Link: l}, nil
	case MethodSubmit:
		var q submitRequest
		if err := read(&q); err != nil {
			return nil, err
		}
		ref, t, err := d.SubmitMagnet(ctx, q.Token, q.Magnet)
		if err != nil {
			return nil, answer(err)
		}
		return wire(t, ref), nil
	case MethodSubmitFile:
		f, ok := d.(debrid.TorrentFiler)
		if !ok {
			return nil, protocol.Errorf(protocol.CodeUnknown, "no method %s", method)
		}
		var q submitFileRequest
		if err := read(&q); err != nil {
			return nil, err
		}
		ref, t, err := f.SubmitTorrentFile(ctx, q.Token, q.File)
		if err != nil {
			return nil, answer(err)
		}
		return wire(t, ref), nil
	case MethodTorrent:
		var q torrentRequest
		if err := read(&q); err != nil {
			return nil, err
		}
		t, err := d.Torrent(ctx, q.Token, q.Ref)
		if err != nil {
			return nil, answer(err)
		}
		return wire(t, ""), nil
	case MethodHosters:
		l, ok := d.(debrid.HosterLister)
		if !ok {
			return nil, protocol.Errorf(protocol.CodeUnknown, "no method %s", method)
		}
		hs, err := l.Hosters(ctx)
		if err != nil {
			return nil, answer(err)
		}
		r := hostersResult{Hosters: make([]hoster, 0, len(hs))}
		for _, h := range hs {
			w := hoster{Name: h.Name, Domains: h.Domains, Down: h.Down}
			if h.Quota != nil {
				w.Quota = &quota{Unlimited: h.Quota.Unlimited, BytesPerDay: h.Quota.BytesPerDay}
			}
			r.Hosters = append(r.Hosters, w)
		}
		return r, nil
	}
	return nil, protocol.Errorf(protocol.CodeUnknown, "no method %s", method)
}

func answer(err error) error {
	var e *debrid.Error
	if errors.As(err, &e) && e.Code != "" {
		r := protocol.Errorf(e.Code, "%s", e.Msg)
		r.Reason = e.Reason
		return r
	}
	return protocol.Errorf(debrid.CodeUnavailable, "%s", err.Error())
}
