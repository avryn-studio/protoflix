package club

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"protoflix/server/internal/modules/repo"
	"protoflix/server/internal/updates"
)

// Poller reads the signed index of the module repository (ADR 0024), and the
// signed release manifest of ProtoFlix (ADR 0027), every hour, and tells the
// followers of what came out. Nothing unsigned is read.
type Poller struct {
	S *Service
	// IndexURL is the repository's address; Key its root key.
	IndexURL string
	Key      ed25519.PublicKey
	// ReleaseURL is ProtoFlix's release manifest; ReleaseKeys its keys. Optional.
	ReleaseURL  string
	ReleaseKeys []ed25519.PublicKey
	Every       time.Duration
	HTTP        *http.Client
}

// Run polls until ctx ends.
func (p *Poller) Run(ctx context.Context) {
	if p.Every <= 0 {
		p.Every = time.Hour
	}
	t := time.NewTicker(p.Every)
	defer t.Stop()
	for {
		if err := p.Once(ctx); err != nil && ctx.Err() == nil {
			p.S.o.Log.WarnContext(ctx, "club: poll", slog.Any("error", err))
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (p *Poller) get(ctx context.Context, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Cache-Control", "no-cache")
	c := p.HTTP
	if c == nil {
		c = &http.Client{Timeout: time.Minute}
	}
	res, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %d", url, res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("%s: too large", url)
	}
	return b, nil
}

// Once polls each source once.
func (p *Poller) Once(ctx context.Context) error {
	var errs []string
	if p.IndexURL != "" && p.Key != nil {
		if err := p.index(ctx); err != nil {
			errs = append(errs, err.Error())
		}
	}
	if p.ReleaseURL != "" && len(p.ReleaseKeys) > 0 {
		if err := p.protoflix(ctx); err != nil {
			errs = append(errs, err.Error())
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	return nil
}

func (p *Poller) index(ctx context.Context) error {
	s := p.S
	base := strings.TrimRight(p.IndexURL, "/")
	rootDoc, err := p.get(ctx, base+"/"+repo.RootFile, repo.MaxRoot)
	if err != nil {
		return err
	}
	minRoot, _ := strconv.ParseUint(s.getKV(ctx, "root_version"), 10, 64)
	root, err := repo.OpenRoot(rootDoc, p.Key, minRoot)
	if err != nil {
		return err
	}
	indexDoc, err := p.get(ctx, base+"/"+repo.IndexFile, repo.MaxIndex)
	if err != nil {
		return err
	}
	minIndex, _ := strconv.ParseUint(s.getKV(ctx, "index_version"), 10, 64)
	ix, err := root.OpenIndex(indexDoc, minIndex, s.o.Now())
	if err != nil {
		return err
	}
	var releases []Release
	for _, raw := range ix.Releases {
		r, err := root.OpenRelease(raw)
		if err != nil {
			continue // a release a revoked key signed is not news
		}
		var def struct {
			Name string `json:"name"`
		}
		_ = json.Unmarshal(r.Definition, &def)
		if def.Name == "" {
			def.Name = r.ID
		}
		releases = append(releases, Release{Target: r.ID, Name: def.Name, Version: r.Version, Sequence: r.Sequence})
	}
	if err := s.Released(ctx, releases); err != nil {
		return err
	}
	_ = s.setKV(ctx, "root_version", strconv.FormatUint(root.Version, 10))
	return s.setKV(ctx, "index_version", strconv.FormatUint(ix.Version, 10))
}

func (p *Poller) protoflix(ctx context.Context) error {
	raw, err := p.get(ctx, p.ReleaseURL, 1<<20)
	if err != nil {
		return err
	}
	sig, err := p.get(ctx, p.ReleaseURL+".sig", 4<<10)
	if err != nil {
		return err
	}
	m, err := updates.Verify(raw, sig, p.ReleaseKeys)
	if err != nil {
		return err
	}
	p.S.manifestDue(ctx, m.Expires)
	var seq uint64
	var old string
	_ = p.S.db.Reader().QueryRowContext(ctx, `SELECT version FROM catalog WHERE module = ?`, ProtoFlix).Scan(&old)
	if old == "" || updates.Newer(m.Version, old) {
		seq = uint64(p.S.o.Now().Unix())
	}
	if seq == 0 {
		return nil
	}
	return p.S.Released(ctx, []Release{{Target: ProtoFlix, Name: "ProtoFlix", Version: m.Version, Sequence: seq}})
}

// Release is a version seen in a signed source.
type Release struct {
	Target   string
	Name     string
	Version  string
	Sequence uint64
}

// Released records versions seen, and tells the followers of each newer one.
// The first sight of a module is not news: it fills the catalogue.
func (s *Service) Released(ctx context.Context, list []Release) error {
	now := ms(s.o.Now())
	var news []Release
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		for _, r := range list {
			if !moduleID.MatchString(r.Target) {
				continue
			}
			var seq int64
			var version string
			err := tx.QueryRowContext(ctx, `SELECT sequence, version FROM catalog WHERE module = ?`, r.Target).Scan(&seq, &version)
			known := err == nil
			if err != nil && err != sql.ErrNoRows {
				return err
			}
			if known && uint64(seq) >= r.Sequence {
				continue
			}
			if known && version != "" && version != r.Version {
				news = append(news, r)
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO catalog (module, name, version, sequence, updated_at) VALUES (?, ?, ?, ?, ?)
				ON CONFLICT (module) DO UPDATE SET name = excluded.name, version = excluded.version, sequence = excluded.sequence, updated_at = excluded.updated_at`,
				r.Target, r.Name, r.Version, int64(r.Sequence), now); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, r := range news {
		if err := s.release(ctx, r.Target, r.Name, r.Version); err != nil {
			return err
		}
	}
	return nil
}

// manifestWarn: how long before its expiry the team hears that the release
// manifest was not signed again (audit V1, 8.1). Servers stop believing a newer
// version from it once it expired.
const manifestWarn = 7 * 24 * time.Hour

// manifestDue mails the owners, at most once a day, when the release manifest
// expires within manifestWarn.
func (s *Service) manifestDue(ctx context.Context, expires time.Time) {
	now := s.o.Now()
	if !expires.IsZero() && expires.Sub(now) > manifestWarn {
		return
	}
	s.mu.Lock()
	if now.Sub(s.manifestWarned) < 24*time.Hour {
		s.mu.Unlock()
		return
	}
	s.manifestWarned = now
	s.mu.Unlock()
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT c.email FROM account_roles a JOIN accounts c ON c.id = a.account_id
		WHERE a.role_id = ? AND c.suspended = 0`, OwnerRole)
	if err != nil {
		s.o.Log.WarnContext(ctx, "club: manifest warning", slog.Any("error", err))
		return
	}
	defer rows.Close()
	when := "sans date d'expiration"
	if !expires.IsZero() {
		when = "valable jusqu'au " + expires.UTC().Format("2006-01-02 15:04") + " UTC"
	}
	for rows.Next() {
		var to string
		if rows.Scan(&to) == nil {
			s.Mail(to, "Manifeste des mises à jour à signer de nouveau",
				"Bonjour,\n\nLe manifeste des mises à jour de ProtoFlix est "+when+". Une fois expiré, les serveurs ne croient plus une version plus récente qu'il annoncerait.\n\n"+
					"Le PC qui garde la clé de versions le signe de nouveau chaque semaine (tâche planifiée « ProtoFlix renew-manifest ») ; s'il est resté éteint : sh deploy/package/renew-manifest.sh\n"+signature)
		}
	}
	s.o.Log.WarnContext(ctx, "club: the release manifest expires soon", slog.Time("expires", expires))
}
