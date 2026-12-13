// Package sqlstore implements mediaanalysis.Store on the embedded SQLite
// database.
package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/internal/sqlitedb/dbgen"
)

// Store is the SQLite analysis store.
type Store struct {
	db *sqlitedb.DB
	q  *dbgen.Queries
}

// New returns a store on db.
func New(db *sqlitedb.DB) *Store { return &Store{db: db, q: dbgen.New()} }

var _ ma.Store = (*Store)(nil)

// ToAnalyse lists files waiting for analysis.
func (s *Store) ToAnalyse(ctx context.Context, sourceID id.ID, version, limit int) ([]ma.Pending, error) {
	rows, err := s.q.FilesToAnalyse(ctx, s.db.Reader(), dbgen.FilesToAnalyseParams{
		SourceID: sourceID.Bytes(), ParserVersion: int64(version), Now: time.Now().UnixMilli(), Lim: int64(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]ma.Pending, len(rows))
	for i, r := range rows {
		fid, err := id.FromBytes(r.ID)
		if err != nil {
			return nil, fmt.Errorf("analysis store: %w", err)
		}
		out[i] = ma.Pending{FileID: fid, RelPath: r.RelPath, Size: r.SizeBytes, MTime: r.Mtime}
	}
	return out, nil
}

// Pending counts the files of a source waiting for analysis.
func (s *Store) Pending(ctx context.Context, sourceID id.ID) (int, error) {
	n, err := s.q.CountFilesToAnalyse(ctx, s.db.Reader(), dbgen.CountFilesToAnalyseParams{
		SourceID: sourceID.Bytes(), ParserVersion: ma.ParserVersion, Now: time.Now().UnixMilli()})
	return int(n), err
}

var errChanged = errors.New("file changed during analysis")

// retryAfter: when a file that could not be read for now is tried again, the
// first time, the second... Past the last, it is recorded as unreadable.
var retryAfter = []time.Duration{time.Hour, 6 * time.Hour, 24 * time.Hour}

// postpone has a file tried again later. It reports false when it failed enough.
func (s *Store) postpone(ctx context.Context, tx *sql.Tx, r ma.Result) (bool, error) {
	f, fid := r.File, r.File.FileID.Bytes()
	n, err := s.q.AnalysisFailures(ctx, tx, dbgen.AnalysisFailuresParams{FileID: fid, SizeBytes: f.Size, Mtime: f.MTime})
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	if int(n) >= len(retryAfter) {
		return false, nil
	}
	done, err := s.q.PostponeAnalysis(ctx, tx, dbgen.PostponeAnalysisParams{Failures: n + 1,
		RetryAt: r.At.Add(retryAfter[n]).UnixMilli(), FileID: fid, SizeBytes: f.Size, Mtime: f.MTime})
	if err == nil && done == 0 {
		err = errChanged
	}
	return true, err
}

// Save stores a result, replacing any previous analysis of the file.
func (s *Store) Save(ctx context.Context, r ma.Result) (bool, error) {
	f, a := r.File, r.Analysis
	fid := f.FileID.Bytes()
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		if r.Temporary {
			if later, err := s.postpone(ctx, tx, r); later || err != nil {
				return err
			}
		}
		version := a.ParserVersion
		if r.Unreadable != "" {
			version = ma.ParserVersion
		}
		n, err := s.q.MarkFileAnalysed(ctx, tx, dbgen.MarkFileAnalysedParams{ParserVersion: int64(version),
			Now: r.At.UnixMilli(), ID: fid, SizeBytes: f.Size, Mtime: f.MTime})
		if err != nil {
			return err
		}
		if n == 0 {
			return errChanged // rolls back
		}
		if err := s.q.ForgetAnalysisFailures(ctx, tx, fid); err != nil {
			return err
		}
		tags := []byte("{}")
		if len(a.Tags) > 0 {
			if tags, err = json.Marshal(a.Tags); err != nil {
				return err
			}
		}
		if err := s.q.SetFileTags(ctx, tx, dbgen.SetFileTagsParams{Tags: string(tags), ID: fid}); err != nil {
			return err
		}
		if err := s.q.DeleteFileStreams(ctx, tx, fid); err != nil {
			return err
		}
		if err := s.q.DeleteFileChapters(ctx, tx, fid); err != nil {
			return err
		}
		status := "ok"
		if r.Unreadable != "" {
			status = "unreadable"
		}
		if err := s.q.UpsertAnalysis(ctx, tx, dbgen.UpsertAnalysisParams{FileID: fid, Status: status,
			Error: truncate(r.Unreadable, 500), Container: a.Container, DurationMs: a.Duration.Milliseconds(),
			BitRate: a.BitRate, ParserVersion: int64(version), Engine: a.Engine, AnalyzedAt: r.At.UnixMilli()}); err != nil {
			return err
		}
		for _, st := range a.Streams {
			if err := s.q.InsertStream(ctx, tx, dbgen.InsertStreamParams{FileID: fid, StreamIndex: int64(st.Index),
				Kind: string(st.Kind), Codec: st.Codec, Profile: st.Profile, Level: int64(st.Level), BitRate: st.BitRate,
				Width: int64(st.Width), Height: int64(st.Height), FrameRate: st.FrameRate, BitDepth: int64(st.BitDepth),
				PixFmt: st.PixFmt, ColorPrimaries: st.ColorPrimaries, ColorTransfer: st.ColorTransfer,
				ColorSpace: st.ColorSpace, ColorRange: st.ColorRange, Hdr: string(st.HDR), DvProfile: int64(st.DVProfile),
				Channels: int64(st.Channels), ChannelLayout: st.ChannelLayout, SampleRate: int64(st.SampleRate),
				Language: st.Language, Title: st.Title, IsDefault: b(st.Default), IsForced: b(st.Forced),
				HearingImpaired: b(st.HearingImpaired), SubtitleFormat: st.SubtitleFormat, Interlaced: b(st.Interlaced), HdrPeakNits: st.HDRPeakNits, Wpp: b(st.WPP)}); err != nil {
				return fmt.Errorf("stream %d: %w", st.Index, err)
			}
		}
		for i, ch := range a.Chapters {
			if err := s.q.InsertChapter(ctx, tx, dbgen.InsertChapterParams{FileID: fid, Position: int64(i),
				StartMs: ch.Start.Milliseconds(), EndMs: ch.End.Milliseconds(), Title: ch.Title}); err != nil {
				return err
			}
		}
		return nil
	})
	if errors.Is(err, errChanged) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("analysis store: %s: %w", f.RelPath, err)
	}
	return true, nil
}

// Stored is an analysis read back, for the views.
type Stored struct {
	Status     string // ok, unreadable
	Error      string
	AnalyzedAt time.Time
	Analysis   ma.Analysis
}

// Get returns the stored analysis of a file, or sql.ErrNoRows.
func (s *Store) Get(ctx context.Context, fileID id.ID) (Stored, error) {
	db, fid := s.db.Reader(), fileID.Bytes()
	row, err := s.q.GetAnalysis(ctx, db, fid)
	if err != nil {
		return Stored{}, err
	}
	out := Stored{Status: row.Status, Error: row.Error, AnalyzedAt: time.UnixMilli(row.AnalyzedAt).UTC(),
		Analysis: ma.Analysis{Container: row.Container, Duration: time.Duration(row.DurationMs) * time.Millisecond,
			BitRate: row.BitRate, ParserVersion: int(row.ParserVersion), Engine: row.Engine}}
	streams, err := s.q.FileStreams(ctx, db, fid)
	if err != nil {
		return Stored{}, err
	}
	for _, st := range streams {
		out.Analysis.Streams = append(out.Analysis.Streams, ma.Stream{Index: int(st.StreamIndex), Kind: ma.Kind(st.Kind),
			Codec: st.Codec, Profile: st.Profile, Level: int(st.Level), BitRate: st.BitRate, Width: int(st.Width),
			Height: int(st.Height), FrameRate: st.FrameRate, BitDepth: int(st.BitDepth), PixFmt: st.PixFmt,
			ColorPrimaries: st.ColorPrimaries, ColorTransfer: st.ColorTransfer, ColorSpace: st.ColorSpace,
			ColorRange: st.ColorRange, HDR: ma.HDR(st.Hdr), DVProfile: int(st.DvProfile), Channels: int(st.Channels),
			ChannelLayout: st.ChannelLayout, SampleRate: int(st.SampleRate), Language: st.Language, Title: st.Title,
			Default: st.IsDefault == 1, Forced: st.IsForced == 1, HearingImpaired: st.HearingImpaired == 1,
			SubtitleFormat: st.SubtitleFormat, Interlaced: st.Interlaced == 1, HDRPeakNits: st.HdrPeakNits, WPP: st.Wpp == 1})
	}
	chapters, err := s.q.FileChapters(ctx, db, fid)
	if err != nil {
		return Stored{}, err
	}
	for _, ch := range chapters {
		out.Analysis.Chapters = append(out.Analysis.Chapters, ma.Chapter{Start: time.Duration(ch.StartMs) * time.Millisecond,
			End: time.Duration(ch.EndMs) * time.Millisecond, Title: ch.Title})
	}
	return out, nil
}

func b(v bool) int64 {
	if v {
		return 1
	}
	return 0
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "")
}
