package livetv

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

const (
	maxProgrammeImageBytes = 4 << 20
	// A guide turns over in about 12 hours: past a day, nothing asks for it.
	programmeImageMaxAge    = 24 * time.Hour
	programmeImageBudget    = 256 << 20
	programmeImageMissFor   = time.Hour
	programmeImageMaxMisses = 4000
)

// What is relayed, as read from the bytes rather than from what the host says.
// Never SVG: it can carry scripts.
var programmeImageExt = map[string]string{"image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp", "image/gif": ".gif"}

// ProgrammeImage returns the image of a programme, fetched by the server so the
// viewer's address does not reach the guide's image host. Public addresses only,
// unless the source allows its local network.
func (s *Service) ProgrammeImage(ctx context.Context, p identity.Principal, programmeID string) ([]byte, string, error) {
	if err := s.viewerOn(p); err != nil {
		return nil, "", err
	}
	pid, err := id.Decode(id.Programme, programmeID)
	if err != nil {
		return nil, "", ErrNotFound
	}
	pg, ok, err := s.cfg.Store.Programme(ctx, pid)
	if err != nil {
		return nil, "", err
	}
	if !ok || !httpURL(pg.Icon) {
		return nil, "", ErrNotFound
	}
	ch, ok, err := s.cfg.Store.Channel(ctx, pg.ChannelID)
	if err != nil {
		return nil, "", err
	}
	if !ok {
		return nil, "", ErrNotFound
	}
	src, ok, err := s.cfg.Store.Source(ctx, ch.SourceID)
	if err != nil || !ok || !s.sourceOn(src) {
		return nil, "", ErrNotFound
	}

	// Many programmes of a series share one image: kept by address.
	sum := sha256.Sum256([]byte(pg.Icon))
	base := hex.EncodeToString(sum[:16])
	if b, ct, ok := s.cachedProgrammeImage(base); ok {
		return b, ct, nil
	}
	if s.programmeImageMissed(pg.Icon) {
		return nil, "", ErrNotFound
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pg.Icon, nil)
	if err != nil {
		return nil, "", ErrNotFound
	}
	req.Header.Set("User-Agent", "ProtoFlix/"+s.cfg.AppVersion)
	resp, err := s.publicFetch(src.AllowLocal).Do(req)
	if err != nil {
		return nil, "", ErrNotFound // not noted: the host may come back
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		s.noteProgrammeImageMiss(pg.Icon)
		return nil, "", ErrNotFound
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxProgrammeImageBytes+1))
	if err != nil {
		return nil, "", ErrNotFound
	}
	ct := http.DetectContentType(b)
	ext, ok := programmeImageExt[ct]
	if !ok || len(b) > maxProgrammeImageBytes {
		s.noteProgrammeImageMiss(pg.Icon)
		return nil, "", ErrNotFound
	}
	s.keepProgrammeImage(base, ext, b)
	return b, ct, nil
}

func (s *Service) cachedProgrammeImage(base string) ([]byte, string, bool) {
	if s.cfg.ProgrammeImageDir == "" {
		return nil, "", false
	}
	for ct, ext := range programmeImageExt {
		path := filepath.Join(s.cfg.ProgrammeImageDir, base+ext)
		st, err := os.Stat(path)
		if err != nil || s.cfg.Now().Sub(st.ModTime()) > programmeImageMaxAge {
			continue
		}
		if b, err := os.ReadFile(path); err == nil {
			return b, ct, true
		}
	}
	return nil, "", false
}

// keepProgrammeImage is best effort: the image is served either way.
func (s *Service) keepProgrammeImage(base, ext string, b []byte) {
	dir := s.cfg.ProgrammeImageDir
	if dir == "" || os.MkdirAll(dir, 0o750) != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return
	}
	_, werr := tmp.Write(b)
	cerr := tmp.Close()
	if werr != nil || cerr != nil || os.Rename(tmp.Name(), filepath.Join(dir, base+ext)) != nil {
		os.Remove(tmp.Name())
		return
	}
	s.trimProgrammeImages(base + ext)
}

// trimProgrammeImages removes what is too old, then the oldest past the budget.
func (s *Service) trimProgrammeImages(keep string) {
	entries, err := os.ReadDir(s.cfg.ProgrammeImageDir)
	if err != nil {
		return
	}
	type file struct {
		name string
		size int64
		at   time.Time
	}
	var files []file
	var total int64
	now := s.cfg.Now()
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || info.IsDir() || e.Name() == keep {
			continue
		}
		// A temporary file left by a crash ages out like the rest.
		if now.Sub(info.ModTime()) > programmeImageMaxAge {
			os.Remove(filepath.Join(s.cfg.ProgrammeImageDir, e.Name()))
			continue
		}
		if !strings.HasPrefix(e.Name(), ".tmp-") {
			files = append(files, file{e.Name(), info.Size(), info.ModTime()})
			total += info.Size()
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].at.Before(files[j].at) })
	for _, f := range files {
		if total <= programmeImageBudget {
			return
		}
		if os.Remove(filepath.Join(s.cfg.ProgrammeImageDir, f.name)) == nil {
			total -= f.size
		}
	}
}

func (s *Service) programmeImageMissed(icon string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	at, ok := s.imageMisses[icon]
	return ok && s.cfg.Now().Sub(at) < programmeImageMissFor
}

func (s *Service) noteProgrammeImageMiss(icon string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.imageMisses == nil || len(s.imageMisses) >= programmeImageMaxMisses {
		s.imageMisses = map[string]time.Time{}
	}
	s.imageMisses[icon] = s.cfg.Now()
}
