package club

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"protoflix/server/internal/modules/repo"
)

// Watch checks the project's services every few minutes, and keeps when each
// went up or down, for the status page of the site. Each check is what a
// ProtoFlix server would do: the module index must verify, the relay must
// answer its health route. The accounts service is up while it runs; a gap in
// its own checks is recorded as a time it was down.
type Watch struct {
	S *Service
	// IndexURL and Key: the module repository, as the Poller reads it.
	IndexURL string
	Key      ed25519.PublicKey
	// RelayURL: the push relay (ADR 0034). Optional.
	RelayURL string
	// FFmpegWatch: the state file of the FFmpeg watch on this machine
	// (engine/ffmpeg/watch-run.sh, audit V1 12.3). Optional.
	FFmpegWatch string
	Every       time.Duration
	HTTP        *http.Client
}

// The services, in the order of the page.
const (
	ServiceAccounts = "comptes"
	ServiceRepo     = "depot"
	ServiceRelay    = "relais"
	ServiceWatch    = "veille"
)

// ffmpegWatchLate: the watch runs every day; past this, it is said not to have looked.
const ffmpegWatchLate = 36 * time.Hour

// Run checks until ctx ends.
func (w *Watch) Run(ctx context.Context) {
	if w.Every <= 0 {
		w.Every = 5 * time.Minute
	}
	if err := w.restarted(ctx); err != nil {
		w.S.o.Log.WarnContext(ctx, "club: watch", slog.Any("error", err))
	}
	t := time.NewTicker(w.Every)
	defer t.Stop()
	for {
		w.Once(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// restarted records the time the accounts service was not running: from its
// last check to now, when that is longer than two rounds.
func (w *Watch) restarted(ctx context.Context) error {
	var checked int64
	err := w.S.db.Reader().QueryRowContext(ctx, `SELECT checked FROM service_state WHERE service = ?`, ServiceAccounts).Scan(&checked)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	now := w.S.o.Now()
	if now.Sub(fromMS(checked)) <= 2*w.Every {
		return nil
	}
	return w.S.db.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO service_events (service, up, at, detail) VALUES (?, 0, ?, 'arrêté')`, ServiceAccounts, checked); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE service_state SET up = 0, since = ? WHERE service = ?`, checked, ServiceAccounts)
		return err
	})
}

// Once checks each service once and records what changed.
func (w *Watch) Once(ctx context.Context) {
	w.record(ctx, ServiceAccounts, true, "")
	if w.IndexURL != "" && w.Key != nil {
		up, detail := w.repo(ctx)
		w.record(ctx, ServiceRepo, up, detail)
	}
	if w.RelayURL != "" {
		up, detail := w.relay(ctx)
		w.record(ctx, ServiceRelay, up, detail)
	}
	if w.FFmpegWatch != "" {
		up, detail := w.ffmpegWatch()
		w.record(ctx, ServiceWatch, up, detail)
	}
}

// ffmpegWatch reads what the daily FFmpeg watch last said: up when all was current, a day and a half
// at most ago; down with its first line otherwise (a release to take, a source it could not read).
func (w *Watch) ffmpegWatch() (bool, string) {
	b, err := os.ReadFile(w.FFmpegWatch)
	if err != nil {
		return false, "pas encore passée"
	}
	var st struct {
		Checked time.Time `json:"checked"`
		Code    int       `json:"code"`
		Lines   []string  `json:"lines"`
	}
	if len(b) > 64<<10 || json.Unmarshal(b, &st) != nil {
		return false, "résultat illisible"
	}
	if w.S.o.Now().Sub(st.Checked) > ffmpegWatchLate {
		return false, "pas passée depuis le " + st.Checked.UTC().Format("2006-01-02")
	}
	first := ""
	for _, l := range st.Lines {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "dpkg:") {
			first = l
			break
		}
	}
	if len([]rune(first)) > 200 {
		first = string([]rune(first)[:200])
	}
	switch st.Code {
	case 0:
		return true, "tout est à jour, vérifié le " + st.Checked.UTC().Format("2006-01-02")
	case 1:
		return false, "à mettre à jour : " + first
	default:
		return false, "une source n'a pas pu être lue"
	}
}

func (w *Watch) client() *http.Client {
	if w.HTTP != nil {
		return w.HTTP
	}
	return &http.Client{Timeout: 20 * time.Second}
}

func (w *Watch) fetch(ctx context.Context, url string, limit int64) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Cache-Control", "no-cache")
	res, err := w.client().Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, limit))
	return res.StatusCode, b, err
}

// repo: the root and the index must verify, and the index must not be expired.
func (w *Watch) repo(ctx context.Context) (bool, string) {
	base := strings.TrimRight(w.IndexURL, "/")
	code, rootDoc, err := w.fetch(ctx, base+"/"+repo.RootFile, repo.MaxRoot)
	if err != nil || code != http.StatusOK {
		return false, unreachable(code, err)
	}
	root, err := repo.OpenRoot(rootDoc, w.Key, 0)
	if err != nil {
		return false, "racine refusée"
	}
	code, indexDoc, err := w.fetch(ctx, base+"/"+repo.IndexFile, repo.MaxIndex)
	if err != nil || code != http.StatusOK {
		return false, unreachable(code, err)
	}
	ix, err := root.OpenIndex(indexDoc, 0, w.S.o.Now())
	if err != nil {
		return false, "index refusé ou expiré"
	}
	w.S.catalog.Store(catalogOf(base, root, ix, w.S.o.Now()))
	return true, fmt.Sprintf("index n° %d, %d modules, valable jusqu'au %s", ix.Version, len(ix.Releases), ix.Expires.UTC().Format("2006-01-02"))
}

// relay: its health route answers 204.
func (w *Watch) relay(ctx context.Context) (bool, string) {
	code, _, err := w.fetch(ctx, strings.TrimRight(w.RelayURL, "/")+"/healthz", 1<<10)
	if err != nil || code != http.StatusNoContent {
		return false, unreachable(code, err)
	}
	return true, ""
}

func unreachable(code int, err error) string {
	if err != nil {
		return "ne répond pas"
	}
	return fmt.Sprintf("répond %d", code)
}

func (w *Watch) record(ctx context.Context, service string, up bool, detail string) {
	now := ms(w.S.o.Now())
	err := w.S.db.WithTx(ctx, func(tx *sql.Tx) error {
		var was int
		err := tx.QueryRowContext(ctx, `SELECT up FROM service_state WHERE service = ?`, service).Scan(&was)
		changed := errors.Is(err, sql.ErrNoRows) || (err == nil && (was == 1) != up)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if changed {
			if _, err := tx.ExecContext(ctx, `INSERT INTO service_events (service, up, at, detail) VALUES (?, ?, ?, ?)`, service, b2i(up), now, detail); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, `INSERT INTO service_state (service, up, since, checked, detail) VALUES (?, ?, ?, ?, ?)
				ON CONFLICT (service) DO UPDATE SET up = excluded.up, since = excluded.since, checked = excluded.checked, detail = excluded.detail`,
				service, b2i(up), now, now, detail)
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE service_state SET checked = ?, detail = ? WHERE service = ?`, now, detail, service)
		return err
	})
	if err != nil && ctx.Err() == nil {
		w.S.o.Log.WarnContext(ctx, "club: watch", slog.String("service", service), slog.Any("error", err))
	}
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// ServiceStatus is one service on the status page.
type ServiceStatus struct {
	ID      string    `json:"id"`
	Up      bool      `json:"up"`
	Since   time.Time `json:"since"`
	Checked time.Time `json:"checked"`
	Detail  string    `json:"detail"`
}

// ServiceEvent is one change.
type ServiceEvent struct {
	ID     string    `json:"id"`
	Up     bool      `json:"up"`
	At     time.Time `json:"at"`
	Detail string    `json:"detail"`
}

// Services returns the state of each service and the last changes.
func (s *Service) Services(ctx context.Context) ([]ServiceStatus, []ServiceEvent, error) {
	order := map[string]int{ServiceAccounts: 0, ServiceRepo: 1, ServiceRelay: 2}
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT service, up, since, checked, detail FROM service_state`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	out := make([]ServiceStatus, 0, 3)
	for rows.Next() {
		var st ServiceStatus
		var up int
		var since, checked int64
		if err := rows.Scan(&st.ID, &up, &since, &checked, &st.Detail); err != nil {
			return nil, nil, err
		}
		st.Up, st.Since, st.Checked = up == 1, fromMS(since), fromMS(checked)
		out = append(out, st)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && order[out[j].ID] < order[out[j-1].ID]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	ev, err := s.db.Reader().QueryContext(ctx, `SELECT service, up, at, detail FROM service_events ORDER BY at DESC, id DESC LIMIT 20`)
	if err != nil {
		return nil, nil, err
	}
	defer ev.Close()
	events := make([]ServiceEvent, 0, 20)
	for ev.Next() {
		var e ServiceEvent
		var up int
		var at int64
		if err := ev.Scan(&e.ID, &up, &at, &e.Detail); err != nil {
			return nil, nil, err
		}
		e.Up, e.At = up == 1, fromMS(at)
		events = append(events, e)
	}
	return out, events, ev.Err()
}
