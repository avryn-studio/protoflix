package sqlstore

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"protoflix/server/internal/catalog"
	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb/dbgen"
)

// streamsLot is how many files one read of their streams names, well under SQLite's 32 766
// variables.
const streamsLot = 4000

// cursor is the position after the last item of a page.
type cursor struct {
	Sort  string `json:"s"`
	Int   int64  `json:"n,omitempty"`
	Str   string `json:"t,omitempty"`
	After []byte `json:"i"`
}

func encodeCursor(c cursor) string {
	b, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeCursor(s, sort string) (*cursor, error) {
	if s == "" {
		return nil, nil
	}
	b, err := base64.RawURLEncoding.DecodeString(s)
	var c cursor
	if err != nil || json.Unmarshal(b, &c) != nil || c.Sort != sort || len(c.After) != 16 {
		return nil, fmt.Errorf("%w: cursor", catalog.ErrBadQuery)
	}
	return &c, nil
}

func narg(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// nyear is an optional bound on the year; 0 means none.
func nyear(y int) any {
	if y == 0 {
		return nil
	}
	return int64(y)
}

// nid is an optional id.
func nid(v *id.ID) any {
	if v == nil {
		return nil
	}
	return v.Bytes()
}

// libsArg is the JSON array of hex ids the list queries take.
func libsArg(libs []id.ID) string {
	hexes := make([]string, len(libs))
	for i, l := range libs {
		hexes[i] = hex.EncodeToString(l.Bytes())
	}
	b, _ := json.Marshal(hexes)
	return string(b)
}

// textArgs are the search terms of a list's text filter, nil without one.
// none: the text holds nothing searchable, so nothing matches.
func textArgs(text string) (words, tri any, none bool) {
	if text == "" {
		return nil, nil, false
	}
	w, t := ftsQuery(text), trigramQuery(text)
	return narg(w), narg(t), w == "" && t == ""
}

// ListTop returns a page of top-level items.
func (s *Store) ListTop(ctx context.Context, q catalog.Query) ([]catalog.Item, string, error) {
	c, err := decodeCursor(q.Cursor, q.Sort)
	if err != nil {
		return nil, "", err
	}
	words, tri, none := textArgs(q.Text)
	if none {
		return nil, "", nil
	}
	libs := libsArg(q.Libraries)
	db, lim := s.db.Reader(), int64(q.Limit+1)
	var rows []dbgen.MediaItem
	switch q.Sort {
	case catalog.SortTitle:
		p := dbgen.ListItemsByTitleParams{Libs: libs, Hidden: libsArg(q.Hidden), Kind: narg(string(q.Kind)), Genre: narg(q.Genre), YearMin: nyear(q.YearMin), YearMax: nyear(q.YearMax),
			Quality: narg(q.Quality), Person: nid(q.Person), Collection: nid(q.Saga), Words: words, Tri: tri, AgeLimit: q.AgeLimit, Lim: lim}
		if c != nil {
			p.AfterTitle, p.AfterID = c.Str, c.After
		}
		rows, err = s.q.ListItemsByTitle(ctx, db, p)
	case catalog.SortYear:
		p := dbgen.ListItemsByYearParams{Libs: libs, Hidden: libsArg(q.Hidden), Kind: narg(string(q.Kind)), Genre: narg(q.Genre), YearMin: nyear(q.YearMin), YearMax: nyear(q.YearMax),
			Quality: narg(q.Quality), Person: nid(q.Person), Collection: nid(q.Saga), Words: words, Tri: tri, AgeLimit: q.AgeLimit, Lim: lim}
		if c != nil {
			p.AfterYear, p.AfterID = c.Int, c.After
		}
		rows, err = s.q.ListItemsByYear(ctx, db, p)
	default:
		p := dbgen.ListItemsByAddedParams{Libs: libs, Hidden: libsArg(q.Hidden), Kind: narg(string(q.Kind)), Genre: narg(q.Genre), YearMin: nyear(q.YearMin), YearMax: nyear(q.YearMax),
			Quality: narg(q.Quality), Person: nid(q.Person), Collection: nid(q.Saga), Words: words, Tri: tri, AgeLimit: q.AgeLimit, Lim: lim}
		if c != nil {
			p.AfterAdded, p.AfterID = c.Int, c.After
		}
		rows, err = s.q.ListItemsByAdded(ctx, db, p)
	}
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(rows) > q.Limit {
		rows = rows[:q.Limit]
		last := rows[len(rows)-1]
		nc := cursor{Sort: q.Sort, After: last.ID}
		switch q.Sort {
		case catalog.SortTitle:
			nc.Str = last.SortTitle
		case catalog.SortYear:
			nc.Int = last.Year.Int64
		default:
			nc.Int = last.AddedAt
		}
		next = encodeCursor(nc)
	}
	items, err := toItems(rows)
	return items, next, err
}

// CountTop counts what ListTop lists, all pages together.
func (s *Store) CountTop(ctx context.Context, q catalog.Query) (int, error) {
	words, tri, none := textArgs(q.Text)
	if none {
		return 0, nil
	}
	n, err := s.q.CountItems(ctx, s.db.Reader(), dbgen.CountItemsParams{Libs: libsArg(q.Libraries), Hidden: libsArg(q.Hidden), Kind: narg(string(q.Kind)), Genre: narg(q.Genre),
		YearMin: nyear(q.YearMin), YearMax: nyear(q.YearMax), Quality: narg(q.Quality), Person: nid(q.Person), Collection: nid(q.Saga), Words: words, Tri: tri, AgeLimit: q.AgeLimit})
	return int(n), err
}

// FacetRows returns what the choices of a list are counted from.
func (s *Store) FacetRows(ctx context.Context, q catalog.Query) ([]catalog.FacetRow, error) {
	words, tri, none := textArgs(q.Text)
	if none {
		return nil, nil
	}
	rows, err := s.q.FacetItems(ctx, s.db.Reader(), dbgen.FacetItemsParams{Libs: libsArg(q.Libraries), Hidden: libsArg(q.Hidden), Kind: narg(string(q.Kind)), Person: nid(q.Person), Collection: nid(q.Saga),
		Words: words, Tri: tri, AgeLimit: q.AgeLimit})
	if err != nil {
		return nil, err
	}
	out := make([]catalog.FacetRow, len(rows))
	for i, r := range rows {
		f := catalog.FacetRow{UHD: r.Uhd != 0, HDR: r.Hdr != 0}
		if r.Year.Valid {
			y := int(r.Year.Int64)
			f.Year = &y
		}
		if err := json.Unmarshal([]byte(r.Genres), &f.Genres); err != nil {
			return nil, err
		}
		out[i] = f
	}
	return out, nil
}

// Chapters of a file, in order.
func (s *Store) Chapters(ctx context.Context, fileID id.ID) ([]catalog.ChapterView, error) {
	rows, err := s.q.FileChapters(ctx, s.db.Reader(), fileID.Bytes())
	if err != nil {
		return nil, err
	}
	out := make([]catalog.ChapterView, len(rows))
	for i, r := range rows {
		out[i] = catalog.ChapterView{StartMs: r.StartMs, EndMs: r.EndMs, Title: r.Title}
	}
	return out, nil
}

// PreviewFiles lists the files of a source previews can be read from.
func (s *Store) PreviewFiles(ctx context.Context, sourceID id.ID) ([]catalog.PreviewFile, error) {
	rows, err := s.q.PreviewFiles(ctx, s.db.Reader(), sourceID.Bytes())
	if err != nil {
		return nil, err
	}
	out := make([]catalog.PreviewFile, len(rows))
	for i, r := range rows {
		fid, err := id.FromBytes(r.ID)
		if err != nil {
			return nil, err
		}
		out[i] = catalog.PreviewFile{FileID: fid, RelPath: r.RelPath, Size: r.SizeBytes, MTime: r.Mtime, DurationMs: r.DurationMs,
			VideoIndex: int(r.StreamIndex), Width: int(r.Width), Height: int(r.Height), HDR: r.Hdr, DVProfile: int(r.DvProfile)}
	}
	return out, nil
}

// PreviewKeys lists every state of a file whose previews are worth keeping.
func (s *Store) PreviewKeys(ctx context.Context) ([]catalog.PreviewFile, error) {
	rows, err := s.q.PreviewKeys(ctx, s.db.Reader())
	if err != nil {
		return nil, err
	}
	out := make([]catalog.PreviewFile, len(rows))
	for i, r := range rows {
		fid, err := id.FromBytes(r.ID)
		if err != nil {
			return nil, err
		}
		out[i] = catalog.PreviewFile{FileID: fid, Size: r.SizeBytes, MTime: r.Mtime}
	}
	return out, nil
}

// MarkerEpisodes lists the episode files of a library that can be compared.
func (s *Store) MarkerEpisodes(ctx context.Context, libraryID id.ID) ([]catalog.MarkerEpisode, error) {
	rows, err := s.q.MarkerEpisodes(ctx, s.db.Reader(), libraryID.Bytes())
	if err != nil {
		return nil, err
	}
	out := make([]catalog.MarkerEpisode, len(rows))
	for i, r := range rows {
		sid, err := id.FromBytes(r.SeasonID)
		if err != nil {
			return nil, err
		}
		fid, err := id.FromBytes(r.FileID)
		if err != nil {
			return nil, err
		}
		out[i] = catalog.MarkerEpisode{SeasonID: sid, FileID: fid, Root: r.RootPath, RelPath: r.RelPath, AudioIndex: int(r.AudioIndex), SubtitleIndex: int(r.SubtitleIndex),
			DurationMs: r.DurationMs, Size: r.SizeBytes, MTime: r.Mtime, Checked: r.Checked != 0}
	}
	return out, nil
}

// SaveMarkers replaces what is known of these files and marks them checked.
func (s *Store) SaveMarkers(ctx context.Context, files []catalog.MarkerEpisode, markers map[id.ID][]catalog.Marker, now time.Time) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		for _, f := range files {
			if err := s.q.DeleteFileMarkers(ctx, tx, f.FileID.Bytes()); err != nil {
				return err
			}
			for _, m := range markers[f.FileID] {
				if err := s.q.InsertFileMarker(ctx, tx, dbgen.InsertFileMarkerParams{FileID: f.FileID.Bytes(), Kind: m.Kind, StartMs: m.StartMs, EndMs: m.EndMs}); err != nil {
					return err
				}
			}
			if err := s.q.SetMarkerCheck(ctx, tx, dbgen.SetMarkerCheckParams{FileID: f.FileID.Bytes(), SizeBytes: f.Size, Mtime: f.MTime, CheckedAt: now.UnixMilli()}); err != nil {
				return err
			}
		}
		return nil
	})
}

// Markers of a file, in order.
func (s *Store) Markers(ctx context.Context, fileID id.ID) ([]catalog.Marker, error) {
	rows, err := s.q.FileMarkers(ctx, s.db.Reader(), fileID.Bytes())
	if err != nil {
		return nil, err
	}
	out := make([]catalog.Marker, len(rows))
	for i, r := range rows {
		out[i] = catalog.Marker{Kind: r.Kind, StartMs: r.StartMs, EndMs: r.EndMs}
	}
	return out, nil
}

// Item returns one item.
func (s *Store) Item(ctx context.Context, itemID id.ID) (catalog.Item, error) {
	r, err := s.q.GetItem(ctx, s.db.Reader(), itemID.Bytes())
	if errors.Is(err, sql.ErrNoRows) {
		return catalog.Item{}, catalog.ErrNotFound
	}
	if err != nil {
		return catalog.Item{}, err
	}
	return toItem(r)
}

// Children returns the children of an item, by number.
func (s *Store) Children(ctx context.Context, parentID id.ID) ([]catalog.Item, error) {
	rows, err := s.q.ChildItems(ctx, s.db.Reader(), parentID.Bytes())
	if err != nil {
		return nil, err
	}
	return toItems(rows)
}

// ChildCounts counts the children of items.
func (s *Store) ChildCounts(ctx context.Context, ids []id.ID) (map[id.ID]int, error) {
	out := map[id.ID]int{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.q.ChildCounts(ctx, s.db.Reader(), idBytes(ids))
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		pid, err := id.FromBytes(r.ParentID)
		if err != nil {
			return nil, err
		}
		out[pid] = int(r.N)
	}
	return out, nil
}

// FilesUnder returns the live files under the roots, with their streams.
func (s *Store) FilesUnder(ctx context.Context, roots []id.ID) ([]catalog.FileInfo, error) {
	if len(roots) == 0 {
		return nil, nil
	}
	db := s.db.Reader()
	rows, err := s.q.FilesUnder(ctx, db, idBytes(roots))
	if err != nil {
		return nil, err
	}
	out := make([]catalog.FileInfo, len(rows))
	fileIDs := make([][]byte, len(rows))
	pos := map[id.ID]int{}
	for i, r := range rows {
		f := catalog.FileInfo{EditionLabel: r.EditionLabel, Presence: r.Presence, Size: r.SizeBytes,
			SourceRoot: r.RootPath, RelPath: r.RelPath, MTime: r.Mtime,
			SourceOnline: r.SourceState == "online", Analysed: r.AnalysisStatus.String == "ok",
			Container: r.Container.String, Duration: time.Duration(r.DurationMs.Int64) * time.Millisecond, BitRate: r.BitRate.Int64}
		// Declared by a download only (the scanner never looks in .protoflix).
		f.Arriving = r.Presence == "settling" && strings.HasPrefix(r.RelPath, ".protoflix/")
		if r.AnalyzedAt.Valid {
			t := time.UnixMilli(r.AnalyzedAt.Int64).UTC()
			f.AnalyzedAt = &t
		}
		for _, p := range []struct {
			dst *id.ID
			src []byte
		}{{&f.RootID, r.RootID}, {&f.ItemID, r.ItemID}, {&f.EditionID, r.EditionID}, {&f.VersionID, r.VersionID}, {&f.FileID, r.FileID}, {&f.SourceID, r.SourceID}} {
			if *p.dst, err = id.FromBytes(p.src); err != nil {
				return nil, err
			}
		}
		out[i], fileIDs[i], pos[f.FileID] = f, r.FileID, i
	}
	// By lots: a page of 200 long series can hold more files than SQLite takes variables
	// (32 766, audit V1 13.1). A file's streams all come in its own lot.
	var streams []dbgen.MediaStream
	for lot := range slices.Chunk(fileIDs, streamsLot) {
		got, err := s.q.StreamsOfFiles(ctx, db, lot)
		if err != nil {
			return nil, err
		}
		streams = append(streams, got...)
	}
	for _, st := range streams {
		fid, err := id.FromBytes(st.FileID)
		if err != nil {
			return nil, err
		}
		i := pos[fid]
		out[i].Streams = append(out[i].Streams, ma.Stream{Index: int(st.StreamIndex), Kind: ma.Kind(st.Kind), Codec: st.Codec,
			Profile: st.Profile, Level: int(st.Level), BitRate: st.BitRate, Width: int(st.Width), Height: int(st.Height),
			FrameRate: st.FrameRate, BitDepth: int(st.BitDepth), PixFmt: st.PixFmt, ColorPrimaries: st.ColorPrimaries,
			ColorTransfer: st.ColorTransfer, ColorSpace: st.ColorSpace, ColorRange: st.ColorRange, HDR: ma.HDR(st.Hdr), HDRPeakNits: st.HdrPeakNits,
			DVProfile: int(st.DvProfile), Channels: int(st.Channels), ChannelLayout: st.ChannelLayout,
			SampleRate: int(st.SampleRate), Language: st.Language, Title: st.Title, Default: st.IsDefault == 1,
			Forced: st.IsForced == 1, HearingImpaired: st.HearingImpaired == 1, SubtitleFormat: st.SubtitleFormat,
			Interlaced: st.Interlaced == 1, WPP: st.Wpp == 1})
	}
	return out, nil
}

func idBytes(ids []id.ID) [][]byte {
	out := make([][]byte, len(ids))
	for i, v := range ids {
		out[i] = v.Bytes()
	}
	return out
}

func toItems(rows []dbgen.MediaItem) ([]catalog.Item, error) {
	out := make([]catalog.Item, len(rows))
	for i, r := range rows {
		it, err := toItem(r)
		if err != nil {
			return nil, err
		}
		out[i] = it
	}
	return out, nil
}

func toItem(r dbgen.MediaItem) (catalog.Item, error) {
	it := catalog.Item{Kind: catalog.Kind(r.Kind), Title: r.Title, OriginalTitle: r.OriginalTitle, Synopsis: r.Synopsis,
		MatchState: catalog.MatchState(r.MatchState), AddedAt: time.UnixMilli(r.AddedAt).UTC()}
	var err error
	if it.ID, err = id.FromBytes(r.ID); err != nil {
		return it, err
	}
	if it.LibraryID, err = id.FromBytes(r.LibraryID); err != nil {
		return it, err
	}
	if it.RootID, err = id.FromBytes(r.RootID); err != nil {
		return it, err
	}
	if len(r.ParentID) > 0 {
		p, err := id.FromBytes(r.ParentID)
		if err != nil {
			return it, err
		}
		it.ParentID = &p
	}
	if r.IndexNumber.Valid {
		n := int(r.IndexNumber.Int64)
		it.Index = &n
	}
	if r.Year.Valid {
		n := int(r.Year.Int64)
		it.Year = &n
	}
	if r.AgeMin.Valid {
		n := int(r.AgeMin.Int64)
		it.AgeMin = &n
	}
	_ = json.Unmarshal([]byte(r.Genres), &it.Genres)
	return it, nil
}

// Artwork returns the images of items.
func (s *Store) Artwork(ctx context.Context, items []id.ID) (map[id.ID][]catalog.ArtworkRef, error) {
	out := map[id.ID][]catalog.ArtworkRef{}
	if len(items) == 0 {
		return out, nil
	}
	rows, err := s.q.ItemsArtwork(ctx, s.db.Reader(), idBytes(items))
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		a, err := toArtwork(r)
		if err != nil {
			return nil, err
		}
		out[a.ItemID] = append(out[a.ItemID], a)
	}
	return out, nil
}

// ArtworkByID returns one image.
func (s *Store) ArtworkByID(ctx context.Context, artID id.ID) (catalog.ArtworkRef, error) {
	r, err := s.q.GetArtwork(ctx, s.db.Reader(), artID.Bytes())
	if errors.Is(err, sql.ErrNoRows) {
		return catalog.ArtworkRef{}, catalog.ErrNotFound
	}
	if err != nil {
		return catalog.ArtworkRef{}, err
	}
	return toArtwork(r)
}

func toArtwork(r dbgen.ArtworkAsset) (catalog.ArtworkRef, error) {
	a := catalog.ArtworkRef{Language: r.Language, Analyzed: r.AnalyzedAt.Valid, DominantColor: r.DominantColor, Locked: r.Locked == 1, Kind: r.Kind, Source: r.Source, Path: r.RemotePath, Width: int(r.Width), Height: int(r.Height)}
	if r.FocusX.Valid {
		focus := r.FocusX.Float64
		a.FocusX = &focus
	}
	var err error
	if a.ID, err = id.FromBytes(r.ID); err != nil {
		return a, err
	}
	a.ItemID, err = id.FromBytes(r.ItemID)
	return a, err
}

// ArtworkToAnalyze returns images without a tone, after an id, in order.
func (s *Store) ArtworkToAnalyze(ctx context.Context, after id.ID, limit int) ([]catalog.ArtworkRef, error) {
	rows, err := s.q.ArtworkToAnalyze(ctx, s.db.Reader(), dbgen.ArtworkToAnalyzeParams{After: after.Bytes(), MaxRows: int64(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]catalog.ArtworkRef, 0, len(rows))
	for _, r := range rows {
		a, err := toArtwork(r)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, nil
}

// SetArtworkTone keeps the tone of an image, if path is still its image.
func (s *Store) SetArtworkTone(ctx context.Context, artID id.ID, path string, tone catalog.ImageTone, at time.Time) error {
	params := dbgen.SetArtworkToneParams{DominantColor: tone.Color, AnalyzedAt: sql.NullInt64{Int64: at.UnixMilli(), Valid: true}, ID: artID.Bytes(), RemotePath: path}
	if tone.Color != "" {
		params.FocusX = sql.NullFloat64{Float64: tone.FocusX, Valid: true}
	}
	return s.db.WithTx(ctx, func(tx *sql.Tx) error { return s.q.SetArtworkTone(ctx, tx, params) })
}
