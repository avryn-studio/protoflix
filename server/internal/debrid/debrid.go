// Package debrid is the port of debrid services (ADR 0017): a hoster link
// becomes a direct HTTP link, and a torrent is fetched by the service, so
// that the server never joins a peer-to-peer network. Providers live in
// sub-packages (megadebrid).
package debrid

import (
	"context"
	"errors"
	"time"
)

// Account is what a provider says about the linked account.
type Account struct {
	Name         string
	PremiumUntil *time.Time
}

// Torrent is a torrent held by the provider.
type Torrent struct {
	Name  string
	Size  int64
	Ratio float64 // 0..1, cached at the provider
	Peers int
	Rate  int64 // bytes per second at the provider
	// Link is set once the provider has the files: a hoster link, to
	// unlock before downloading.
	Link string
}

// Provider is a debrid service. The token is the provider's own session
// token, obtained by Connect; the password is never kept.
type Provider interface {
	// Connect exchanges the account's credentials for a token.
	Connect(ctx context.Context, login, password string) (token string, a Account, err error)
	// Unlock turns a hoster link into a direct HTTP link.
	Unlock(ctx context.Context, token, link string) (string, error)
	// SubmitMagnet hands a magnet link to the provider; ref identifies it.
	SubmitMagnet(ctx context.Context, token, magnet string) (ref string, t Torrent, err error)
	// Torrent reports a submitted torrent.
	Torrent(ctx context.Context, token, ref string) (Torrent, error)
}

// Hoster is a file host a provider unlocks, with the machine names its
// links use: one host often has many (turbobit.net, trbt.cc, turb.to...).
// Down: the provider says it does not serve this host at the moment; its
// links then go direct, as if it were not listed.
type Hoster struct {
	Name    string
	Domains []string
	Down    bool
}

// HosterLister is a provider that says which file hosts it unlocks, so that
// their links go to it without a list kept by hand.
type HosterLister interface {
	Hosters(ctx context.Context) ([]Hoster, error)
}

// Error is a provider refusal with a stable code.
type Error struct {
	Code string
	Msg  string
}

func (e *Error) Error() string { return e.Msg }

// Codes.
const (
	CodeBadCredentials = "debrid_bad_credentials"
	CodeTokenExpired   = "debrid_token_expired"
	CodeNotPremium     = "debrid_not_premium"
	CodeRefused        = "debrid_refused"
	CodeUnavailable    = "debrid_unavailable"
)

// CodeOf returns the code of a provider error ("" for other errors).
func CodeOf(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}
