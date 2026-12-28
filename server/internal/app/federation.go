package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"path/filepath"
	"protoflix/server/internal/installkey"
	"protoflix/server/internal/platform/secretbox"
	"slices"
	"strconv"
	"sync"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/downloads"
	"protoflix/server/internal/events"
	"protoflix/server/internal/federation"
	fedsqlstore "protoflix/server/internal/federation/sqlstore"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/identity/sqlstore"
	"protoflix/server/internal/library"
	"protoflix/server/internal/metadata"
	"protoflix/server/internal/notify"
	"protoflix/server/internal/platform/config"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/yield"
	"protoflix/server/internal/welcome"
)

// fedAccounts reads accounts for the links between servers.
type fedAccounts struct{ st *sqlstore.Store }

func (a fedAccounts) Principal(ctx context.Context, account id.ID) (identity.Principal, bool, error) {
	acc, err := a.st.GetAccount(ctx, account)
	if errors.Is(err, identity.ErrNotFound) {
		return identity.Principal{}, false, nil
	}
	if err != nil {
		return identity.Principal{}, false, err
	}
	if acc.State == identity.StateDisabled {
		return identity.Principal{}, false, nil
	}
	pol, err := a.st.GetPolicy(ctx, account)
	if err != nil {
		return identity.Principal{}, false, err
	}
	return identity.Principal{AccountID: account, Role: acc.Role, DisplayName: acc.DisplayName, Policy: pol}, true, nil
}

func (a fedAccounts) Household(ctx context.Context) ([]federation.Member, error) {
	accs, err := a.st.ListAccounts(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]federation.Member, 0, len(accs))
	for _, acc := range accs {
		if acc.State != identity.StateDisabled {
			out = append(out, federation.Member{ID: acc.ID, DisplayName: acc.DisplayName, Role: acc.Role})
		}
	}
	return out, nil
}

func (a fedAccounts) DisplayName(ctx context.Context, account id.ID) string {
	acc, err := a.st.GetAccount(ctx, account)
	if err != nil {
		return ""
	}
	return acc.DisplayName
}

// newFederation prepares the links between servers (ADR 0050). Playback is
// given later: it needs the service's runner first.
func newFederation(cfg config.Config, cdb *coordinatorDB, libs *library.Service, ids *identity.Service, wel *welcome.Service,
	pace *yield.Controller, log *slog.Logger) (*federation.Service, error) {
	key, err := notify.LoadOrCreateInstallKey(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	acts, err := installkey.LoadHistory(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	// The secrets of invitations and links are sealed (review of links v2, B4); those kept
	// clear before 00072 are sealed now.
	secrets, err := secretbox.LoadOrCreateKey(cfg.DataDir)
	if err != nil && !errors.Is(err, secretbox.ErrKeyExposed) {
		return nil, fmt.Errorf("secrets key: %w", err)
	}
	box, err := secretbox.New(secrets)
	if err != nil {
		return nil, fmt.Errorf("secrets key: %w", err)
	}
	fstore := fedsqlstore.New(cdb.db).Sealed(box)
	if n, l, err := fstore.SealExisting(context.Background()); err != nil {
		log.Warn("federation: sealing secrets", slog.Any("error", err))
	} else if n+l > 0 {
		log.Info("federation: secrets sealed", slog.Int("invitations", n), slog.Int("links", l))
	}
	accs := fedAccounts{st: sqlstore.New(cdb.db)}
	svc := federation.New(fstore, federation.Options{
		Pace: pace,
		Key:  key, KeyHistory: acts,
		// Read at each use: a renamed server says so at the next sync (V1 review, 1.11).
		Name: func(ctx context.Context) string { return serverName(ctx, cdb) },
		Addresses: func(context.Context) []string {
			if wel == nil {
				return nil
			}
			if info, on := wel.Current(); on && info.PublicURL != "" {
				return []string{info.PublicURL}
			}
			return nil
		},
		Accounts: accs,
		// The TV and the phones seen in the last 30 days come home through the boxes too (ADR 0067).
		AppDevices: func(ctx context.Context) ([][]byte, error) {
			now := time.Now()
			return sqlstore.New(cdb.db).AwayDeviceHashes(ctx, now.Add(-awayDeviceAge), now)
		},
		Visible: libs.VisibleIDs,
		Shareable: func(ctx context.Context, p identity.Principal) ([]id.ID, error) {
			ids, err := libs.VisibleIDs(ctx, p)
			if err != nil {
				return nil, err
			}
			own, _, ok, err := libs.PrivateOf(ctx, p.AccountID)
			if err != nil || !ok {
				return ids, err
			}
			return slices.DeleteFunc(ids, func(x id.ID) bool { return x == own.ID }), nil
		},
		LocalNetworks: cfg.LocalNetworks,
		AllowLoopback: cfg.FederationLoopback,
		// Its VPNs' addresses go into the invitations (Tailscale, WireGuard).
		Interfaces: machineInterfaces,
		Port:       listenPort(cfg.HTTPAddr),
		TLSPublic:  cfg.FederationTLSPublic,
		Logger:     log.With(slog.String("component", "federation")),
		Audit: func(ctx context.Context, p identity.Principal, action string, details map[string]any) {
			if err := ids.RecordSystemAction(ctx, action, "federation_link", withActor(p, details)); err != nil {
				log.WarnContext(ctx, "federation: not audited", slog.String("action", action), slog.Any("error", err))
			}
		},
		Scan: func(ctx context.Context, libraryID id.ID, dir string) error {
			all, err := libs.All(ctx)
			if err != nil {
				return err
			}
			for _, l := range all {
				if l.ID != libraryID {
					continue
				}
				for _, src := range l.Sources {
					if rel, err := filepath.Rel(src.Root, dir); err == nil && filepath.IsLocal(rel) {
						libs.ScanPrivate(ctx, src) // any source: a scan request
						return nil
					}
				}
			}
			return library.ErrNotFound
		},
		Destination: func(ctx context.Context, p identity.Principal, libraryID id.ID) (string, string, bool, error) {
			lib, err := libs.Get(ctx, p, libraryID)
			if errors.Is(err, library.ErrNotFound) {
				return "", "", false, nil
			}
			if err != nil {
				return "", "", false, err
			}
			if !downloads.MayDownloadTo(p, lib) {
				return "", "", false, nil
			}
			all, err := libs.All(ctx)
			if err != nil {
				return "", "", false, err
			}
			for _, l := range all {
				if l.ID == libraryID && len(l.Sources) > 0 {
					return l.Sources[0].Root, string(l.Kind), true, nil
				}
			}
			return "", "", false, nil
		},
	})
	return svc, nil
}

func withActor(p identity.Principal, details map[string]any) map[string]any {
	out := make(map[string]any, len(details)+1)
	for k, v := range details {
		out[k] = v
	}
	out["account"] = id.Encode(id.Account, p.AccountID)
	return out
}

// federatedArtwork lets the artwork cache fetch the images of received works
// from their server.
func federatedArtwork(fed *federation.Service, next func(string) metadata.Provider) func(string) metadata.Provider {
	prov := fed.ArtworkProvider()
	return func(source string) metadata.Provider {
		if source == federation.ArtworkSource {
			return prov
		}
		if next == nil {
			return nil
		}
		return next(source)
	}
}

// maxArtworkAhead: images of one link kept here ahead, posters first.
const maxArtworkAhead = 3000

// keepLinkedArtwork brings the images of received works here as soon as their server
// answers, so that they show when it is off. One pass at a time per link.
func keepLinkedArtwork(ctx context.Context, fed *federation.Service, cat *catalog.Service, cache *catalog.ArtworkCache, log *slog.Logger) func(id.ID) {
	var running sync.Map
	return func(linkID id.ID) {
		if _, busy := running.LoadOrStore(linkID, true); busy {
			return
		}
		go func() {
			defer running.Delete(linkID)
			arts, err := fed.LinkArtwork(ctx, linkID, maxArtworkAhead)
			n := 0
			if err == nil {
				n, err = cat.KeepAhead(ctx, cache, arts)
			}
			if err != nil && ctx.Err() == nil {
				log.InfoContext(ctx, "federation: images not all kept ahead", slog.Int("images", n), slog.Any("error", err))
			} else if n > 0 {
				log.InfoContext(ctx, "federation: images kept ahead", slog.Int("images", n))
			}
		}()
	}
}

// artworkFetch serves this server's images to linked servers.
func artworkFetch(cat *catalog.Service, cache *catalog.ArtworkCache) func(ctx context.Context, p identity.Principal, artID id.ID, width int) (string, string, error) {
	return func(ctx context.Context, p identity.Principal, artID id.ID, width int) (string, string, error) {
		img, err := cat.ArtworkAt(ctx, p, cache, artID, width)
		return img.Path, img.ContentType, err
	}
}

// copyNotifier says that a copy from a linked server arrived, or failed, as a
// download is said (ADR 0050): every client already shows these.
func copyNotifier(notes *notify.Service, log *slog.Logger) func(ctx context.Context, c federation.Copy, code string) {
	return func(ctx context.Context, c federation.Copy, code string) {
		n := notify.Notification{Account: &c.AccountID, Kind: notify.DownloadDone, Params: map[string]string{"name": c.Title},
			Key: "federation-copy:" + c.ID.String() + ":done"}
		if code != "" {
			n.Kind, n.Params["code"], n.Key = notify.DownloadFailed, code, "federation-copy:"+c.ID.String()+":failed"
		}
		if err := notes.Add(ctx, n); err != nil {
			log.WarnContext(ctx, "federation: copy not notified", slog.Any("error", err))
		}
	}
}

// deadLinkNotifier tells a link's account its other server has been silent
// for days (links v2): the page of the links says it too.
func deadLinkNotifier(notes *notify.Service, log *slog.Logger) func(ctx context.Context, l federation.Link) {
	return func(ctx context.Context, l federation.Link) {
		name := l.Label
		if name == "" {
			name = l.PeerName
		}
		since := l.CreatedAt
		if l.LastSeen != nil {
			since = *l.LastSeen
		}
		n := notify.Notification{Account: &l.AccountID, Kind: notify.LinkDead,
			Params: map[string]string{"name": name, "since": since.UTC().Format(time.RFC3339)},
			Key:    "federation-dead:" + l.ID.String() + ":" + strconv.FormatInt(since.UnixMilli(), 10)}
		if err := notes.Add(ctx, n); err != nil {
			log.WarnContext(ctx, "federation: silent link not notified", slog.Any("error", err))
		}
	}
}

// listenPort is the port of a listening address such as 0.0.0.0:8097.
func listenPort(addr string) int {
	_, p, err := net.SplitHostPort(addr)
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(p)
	return n
}

// forgetTwinsOnChange makes the catalogue look again for films held twice
// when one of its libraries changed (ADR 0050).
func forgetTwinsOnChange(ctx context.Context, bus *events.Bus, cat *catalog.Service) {
	if bus == nil {
		return
	}
	for ctx.Err() == nil {
		sub, _, _ := bus.Subscribe(0)
	read:
		for {
			select {
			case <-ctx.Done():
				break read
			case ev, ok := <-sub.C():
				if !ok {
					break read // dropped, too slow: again
				}
				if ev.Topic == "catalog" {
					cat.ForgetTwins()
				}
			}
		}
		sub.Close()
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
}

// awayDeviceAge: a device of the apps unseen for longer is no longer announced to the meeting point
// (ADR 0067); it comes back at its next contact from home.
const awayDeviceAge = 30 * 24 * time.Hour

// machineInterfaces lists this machine's network interfaces; the tests set their own.
var machineInterfaces = federation.SystemInterfaces
