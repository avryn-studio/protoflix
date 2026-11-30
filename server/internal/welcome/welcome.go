// Package welcome is the welcome of friends and family (ADR 0040): a word from
// the administrator and the server's public address on the invitation, a guide
// per device, and the throughput a newcomer measures when arriving.
package welcome

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/modules"
	"protoflix/server/internal/platform/id"
)

// ModuleID is the module's id in the catalogue.
const ModuleID = "welcome"

// MaxMessage bounds the administrator's word, in characters.
const MaxMessage = 500

// keepChecks is how many measures an account keeps.
const keepChecks = 20

// Devices a newcomer may say they measure from.
var Devices = []string{"tv", "phone", "computer", "other"}

// Error is an error with a stable API code.
type Error struct {
	Code   string
	Status int
	Msg    string
}

func (e *Error) Error() string { return e.Msg }

// ErrorCode is the API code.
func (e *Error) ErrorCode() string { return e.Code }

// HTTPStatus is the HTTP status.
func (e *Error) HTTPStatus() int { return e.Status }

// Errors.
var (
	ErrOff       = &Error{"module_disabled", 403, "the welcome module is off"}
	ErrForbidden = &Error{"forbidden", 403, "administrators only"}
	ErrInvalid   = &Error{"validation_failed", 422, "invalid measure"}
)

// Check is a throughput measured by a newcomer.
type Check struct {
	AccountID   string    `json:"account_id"`
	At          time.Time `json:"at"`
	DownBps     int64     `json:"down_bps"`
	RttMs       int64     `json:"rtt_ms"`
	Network     string    `json:"network"`
	Device      string    `json:"device"`
	DisplayName string    `json:"display_name,omitempty"`
}

// Info is what an invitation and the welcome page show.
type Info struct {
	PublicURL string `json:"public_url"`
	Message   string `json:"message"`
}

// Store keeps the measures (adapter: welcome/sqlstore).
type Store interface {
	// Record adds a measure and keeps only the account's last keep.
	Record(ctx context.Context, c Measure, keep int) error
	// Latest is each account's last measure, newest first, 1000 at most, with its display name.
	Latest(ctx context.Context) ([]Measure, error)
	// Purge forgets every measure.
	Purge(ctx context.Context) error
}

// Measure is a measure as the store keeps it.
type Measure struct {
	Account     id.ID
	At          time.Time
	DownBps     int64
	RttMs       int64
	Network     string
	Device      string
	DisplayName string // filled by Latest
}

// Service runs the module.
type Service struct {
	db  Store
	now func() time.Time

	mu     sync.RWMutex
	on     bool
	info   Info
	badURL bool // the address given is not one
}

// New returns the service, off until its module says otherwise.
func New(store Store) *Service { return &Service{db: store, now: time.Now} }

// Current returns the welcome while the module is on.
func (s *Service) Current() (Info, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.info, s.on
}

// Record keeps the throughput the account just measured.
func (s *Service) Record(ctx context.Context, p identity.Principal, downBps, rttMs int64, device string) (Check, error) {
	if _, on := s.Current(); !on {
		return Check{}, ErrOff
	}
	if downBps < 0 || downBps > 100_000_000_000 || rttMs < 0 || rttMs > 60_000 || (device != "" && !known(device)) {
		return Check{}, ErrInvalid
	}
	network := string(p.Network)
	if network != string(identity.NetworkLocal) {
		network = string(identity.NetworkRemote)
	}
	at := s.now().UTC().Truncate(time.Millisecond)
	err := s.db.Record(ctx, Measure{Account: p.AccountID, At: at, DownBps: downBps, RttMs: rttMs, Network: network, Device: device}, keepChecks)
	if err != nil {
		return Check{}, err
	}
	return Check{AccountID: id.Encode(id.Account, p.AccountID), At: at, DownBps: downBps, RttMs: rttMs, Network: network, Device: device}, nil
}

func known(device string) bool {
	for _, d := range Devices {
		if d == device {
			return true
		}
	}
	return false
}

// Latest returns each account's last measure (admin).
func (s *Service) Latest(ctx context.Context, p identity.Principal) ([]Check, error) {
	if !p.IsAdmin() {
		return nil, ErrForbidden
	}
	if _, on := s.Current(); !on {
		return nil, ErrOff
	}
	ms, err := s.db.Latest(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Check, 0, len(ms))
	for _, m := range ms {
		out = append(out, Check{AccountID: id.Encode(id.Account, m.Account), At: m.At, DownBps: m.DownBps, RttMs: m.RttMs,
			Network: m.Network, Device: m.Device, DisplayName: m.DisplayName})
	}
	return out, nil
}

// ---------- the module ----------

// Module is the welcome in the catalogue.
type Module struct{ S *Service }

// Manifest declares the module.
func (m *Module) Manifest() modules.Manifest {
	return modules.Manifest{
		ID:   ModuleID,
		Name: "Accueil des proches",
		Description: "Des invitations prêtes à envoyer, avec un lien, un QR code et votre mot d’accueil. À son arrivée, l’invité mesure sa connexion " +
			"et suit un guide pour son appareil. Vous voyez ensuite ce que sa connexion permet.",
		Category: "system",
		Support:  "experimental",
		Storage:  []string{"la base : le débit mesuré par chaque invité à son arrivée"},
		Settings: []modules.Setting{
			{Key: "public_url", Label: "Adresse publique du serveur", Type: modules.Text,
				Help: "Celle que vos proches ouvrent, par exemple https://films.exemple.fr. Vide : l’adresse depuis laquelle vous créez l’invitation."},
			{Key: "message", Label: "Mot d’accueil", Type: modules.Text,
				Help: "Affiché sur l’invitation et à l’arrivée, 500 caractères au plus."},
		},
	}
}

// Configure takes the settings.
func (m *Module) Configure(_ context.Context, enabled bool, settings map[string]any) {
	info, bad := Info{}, false
	if u, ok := settings["public_url"].(string); ok && strings.TrimSpace(u) != "" {
		info.PublicURL = cleanURL(u)
		bad = info.PublicURL == ""
	}
	if msg, ok := settings["message"].(string); ok {
		info.Message = clip(strings.TrimSpace(msg), MaxMessage)
	}
	m.S.mu.Lock()
	m.S.on, m.S.info, m.S.badURL = enabled, info, bad
	m.S.mu.Unlock()
}

// Check refuses an address that is not one.
func (m *Module) Check(context.Context) error {
	m.S.mu.RLock()
	defer m.S.mu.RUnlock()
	if m.S.badURL {
		return errors.New("l’adresse publique doit commencer par https:// ou http://")
	}
	return nil
}

// Unavailable has no prerequisite.
func (m *Module) Unavailable() string { return "" }

// Purge forgets every measure.
func (m *Module) Purge(ctx context.Context) error {
	return m.S.db.Purge(ctx)
}

// cleanURL keeps an http(s) address with a host, without what follows it.
func cleanURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return ""
	}
	return u.Scheme + "://" + u.Host + strings.TrimRight(u.EscapedPath(), "/")
}

func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}
