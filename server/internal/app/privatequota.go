package app

import (
	"context"
	"io/fs"
	"log/slog"
	"path/filepath"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/library"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/scanner"
)

// privateQuota is the scanner's admission for an account's own space (ADR 0018): the files posed there
// by hand, outside an upload or a download, are indexed only within the account's quota (V2, accounts).
// A shared library admits everything.
func privateQuota(libs *library.Service, policy func(ctx context.Context, account id.ID) (identity.Policy, error), log *slog.Logger) scanner.Admit {
	return func(ctx context.Context, src scanner.SourceInfo, known []scanner.Known, seen []scanner.Seen) ([]scanner.Seen, error) {
		s, err := libs.Source(ctx, src.ID)
		if err != nil {
			return nil, err
		}
		owner, err := libs.OwnerOf(ctx, s.LibraryID)
		if err != nil || owner == nil {
			return seen, err
		}
		pol, err := policy(ctx, *owner)
		if err != nil {
			return nil, err
		}
		used := folderSize(src.Root)
		kept, refused := scanner.WithinQuota(pol.PrivateQuotaBytes, used, known, seen)
		if len(refused) > 0 {
			var bytes int64
			for _, r := range refused {
				bytes += r.Size
			}
			log.WarnContext(ctx, "private space: files over the quota not indexed", slog.String("account", id.Encode(id.Account, *owner)),
				slog.Int("files", len(refused)), slog.Int64("bytes", bytes), slog.Int64("used", used), slog.Int64("quota", pol.PrivateQuotaBytes))
		}
		return kept, nil
	}
}

// folderSize is what a folder's files take: the quota's measure.
func folderSize(dir string) int64 {
	var n int64
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if st, err := d.Info(); err == nil {
				n += st.Size()
			}
		}
		return nil
	})
	return n
}
