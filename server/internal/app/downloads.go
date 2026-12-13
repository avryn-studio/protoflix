package app

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"time"

	catsqlstore "protoflix/server/internal/catalog/sqlstore"
	"protoflix/server/internal/downloads"
	dlsqlstore "protoflix/server/internal/downloads/sqlstore"
	"protoflix/server/internal/events"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/identity/sqlstore"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/library"
	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/mediaanalysis/ffprobe"
	"protoflix/server/internal/platform/config"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/secretbox"
	"protoflix/server/internal/platform/yield"
	"protoflix/server/internal/scanner"
)

// newDownloads prepares the downloads module and its Mega-Debrid route
// (ADR 0017). Partial files live in DATA_DIR/downloads, outside libraries.
func newDownloads(ctx context.Context, cfg config.Config, log *slog.Logger, cdb *coordinatorDB, bus *events.Bus, q *jobs.Queue,
	libs *library.Service, box *secretbox.Box, changed func(context.Context), pace *yield.Controller) *downloads.Service {
	scan := scanRequester(q)
	ids := sqlstore.New(cdb.db)
	var probe ma.Prober
	if cfg.FFprobePath != "" {
		if pr := ffprobe.New(ctx, cfg.FFprobePath); pr.Engine() != "" {
			probe = pr
		}
	}
	dl := downloads.New(downloads.Options{
		Pace: pace, DNS: cfg.DNS,
		Store: dlsqlstore.New(cdb.db), Box: box, Libraries: libs, Queue: q, Bus: bus, Logger: log,
		AccountChanged: changed, Probe: probe,
		MayDownload: func(ctx context.Context, account, libraryID id.ID) (bool, error) {
			acc, err := ids.GetAccount(ctx, account)
			if errors.Is(err, identity.ErrNotFound) {
				return false, nil
			}
			if err != nil {
				return false, err
			}
			if acc.State == identity.StateDisabled {
				return false, nil
			}
			pol, err := ids.GetPolicy(ctx, account)
			if err != nil {
				return false, err
			}
			p := identity.Principal{AccountID: account, Role: acc.Role, Policy: pol}
			owner, err := libs.OwnerOf(ctx, libraryID)
			if err != nil && !errors.Is(err, library.ErrNotFound) {
				return false, err
			}
			if owner != nil {
				return *owner == account && downloads.MayDownloadToOwn(p), nil
			}
			lib, err := libs.Get(ctx, p, libraryID)
			if errors.Is(err, library.ErrNotFound) {
				return false, nil // deleted, or no longer visible
			}
			if err != nil {
				return false, err
			}
			return downloads.MayDownloadTo(p, lib), nil
		},
		Incoming: filepath.Join(cfg.DataDir, "downloads"), IsMedia: scanner.Indexable,
		Arrivals: &arrivals{store: catsqlstore.New(cdb.db), libs: libs, q: q, now: time.Now},
		ToIdentify: func(ctx context.Context, d downloads.Download) (downloads.Identify, bool, error) {
			item, title, ok, err := catsqlstore.New(cdb.db).WorkToIdentify(ctx, d.ID, d.Library, d.ImportedAs)
			if err != nil || !ok {
				return downloads.Identify{}, false, err
			}
			return downloads.Identify{ItemID: id.Encode(id.Item, item), Title: title}, true, nil
		},
		FileWithTags: func(ctx context.Context, lib id.ID, want map[string]string, nearMs int64) (id.ID, string, int64, bool, error) {
			return catsqlstore.New(cdb.db).FileWithTags(ctx, lib, want, nearMs)
		},
		WorkOf: func(ctx context.Context, d downloads.Download) (downloads.Work, bool, error) {
			item, kind, title, art, gone, ok, err := catsqlstore.New(cdb.db).WorkOfDownload(ctx, d.ID, d.Library, d.ImportedAs)
			if err != nil || !ok {
				return downloads.Work{}, false, err
			}
			w := downloads.Work{ItemID: id.Encode(id.Item, item), Kind: kind, Title: title, Gone: gone}
			switch {
			case kind == "album":
				w.Image = "/api/v1/music/albums/" + w.ItemID + "/cover"
			case art != nil:
				w.Image = "/api/v1/artwork/" + id.Encode(id.Artwork, *art)
			}
			return w, true, nil
		},
		Scan: func(ctx context.Context, src library.Source) error {
			_, err := scan(ctx, src, false, false)
			return err
		},
	})
	dl.SetFollows(dlsqlstore.New(cdb.db), fedAccounts{st: ids}.Principal)
	return dl
}
