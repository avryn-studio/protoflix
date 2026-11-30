// Package catalog turns indexed files into a catalogue of works (ADR 0014):
// films, series › seasons › episodes, personal videos, each with editions
// and technical versions. It identifies files locally (names and NFO
// files: docs/media/naming.md) and serves the browsing views, filtered by
// the caller's libraries and age limit.
//
// Metadata is kept per field with its source; the value shown is the locked
// one, else the one from the most trusted source (manual › NFO › provider ›
// file name).
package catalog

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"time"

	"protoflix/server/internal/catalog/naming"
	"protoflix/server/internal/catalog/rating"
	"protoflix/server/internal/platform/id"
)

// Kind of item.
type Kind string

// Item kinds.
const (
	Movie         Kind = "movie"
	Series        Kind = "series"
	Season        Kind = "season"
	Episode       Kind = "episode"
	PersonalVideo Kind = "personal_video"
)

// MatchState says how an item was identified.
type MatchState string

// Match states.
const (
	Unmatched     MatchState = "unmatched" // named from the file only
	Auto          MatchState = "auto"      // NFO or provider
	PendingReview MatchState = "pending_review"
	Manual        MatchState = "manual"
)

// Metadata sources.
const (
	SourceFilename = "filename"
	SourceNFO      = "nfo"
	SourceManual   = "manual"
)

// Metadata fields.
const (
	FieldTitle         = "title"
	FieldOriginalTitle = "original_title"
	FieldSortTitle     = "sort_title"
	FieldYear          = "year"
	FieldSynopsis      = "synopsis"
	FieldAgeMin        = "age_min"
	FieldGenres        = "genres"
)

// Value is one field from one source; Value is JSON.
type Value struct {
	Field       string
	Source      string
	Value       json.RawMessage
	Locked      bool
	CollectedAt time.Time
}

// V builds a value, skipping empty ones (nil result).
func V(field, source string, v any) *Value {
	switch x := v.(type) {
	case string:
		if strings.TrimSpace(x) == "" {
			return nil
		}
	case int:
		if x <= 0 && field != FieldAgeMin {
			return nil
		}
	case *int:
		if x == nil {
			return nil
		}
	case []string:
		if len(x) == 0 {
			return nil
		}
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return &Value{Field: field, Source: source, Value: b}
}

func priority(source string) int {
	switch {
	case source == SourceManual:
		return 100
	case source == SourceNFO:
		return 80
	case source == SourceTags:
		return 40
	case strings.HasPrefix(source, "provider:"):
		return 60
	case source == SourceFilename:
		return 20
	}
	return 0
}

// Resolved is the metadata shown for an item.
type Resolved struct {
	Title, SortTitle, OriginalTitle, Synopsis string
	Year, AgeMin                              *int
	Genres                                    []string
	State                                     MatchState
}

// Resolve picks, per field, the locked value, else the one from the most
// trusted source (the most recent on a tie). fallbackTitle is used when no
// source gave a title. hasIDs: the item has provider identifiers.
func Resolve(values []Value, fallbackTitle string, hasIDs bool) Resolved {
	best := map[string]Value{}
	for _, v := range values {
		cur, ok := best[v.Field]
		switch {
		case !ok:
		case v.Locked != cur.Locked:
			if !v.Locked {
				continue
			}
		case priority(v.Source) < priority(cur.Source):
			continue
		case priority(v.Source) == priority(cur.Source) && !v.CollectedAt.After(cur.CollectedAt):
			continue
		}
		best[v.Field] = v
	}
	var r Resolved
	str := func(f string) string {
		var s string
		if v, ok := best[f]; ok {
			_ = json.Unmarshal(v.Value, &s)
		}
		return s
	}
	num := func(f string) *int {
		v, ok := best[f]
		if !ok {
			return nil
		}
		var n int
		if json.Unmarshal(v.Value, &n) != nil {
			return nil
		}
		return &n
	}
	r.Title, r.OriginalTitle, r.Synopsis = str(FieldTitle), str(FieldOriginalTitle), str(FieldSynopsis)
	if r.Title == "" {
		r.Title = fallbackTitle
	}
	r.SortTitle = SortKey(r.Title)
	if s := str(FieldSortTitle); s != "" {
		r.SortTitle = SortKey(s)
	}
	r.Year, r.AgeMin = num(FieldYear), num(FieldAgeMin)
	if r.Year != nil && (*r.Year < 1880 || *r.Year > 2200) {
		r.Year = nil
	}
	if v, ok := best[FieldGenres]; ok {
		_ = json.Unmarshal(v.Value, &r.Genres)
	}
	r.State = Unmatched
	if hasIDs {
		r.State = Auto
	}
	for _, v := range best {
		if v.Source != SourceFilename {
			r.State = Auto
		}
		if v.Source == SourceManual {
			r.State = Manual
			break
		}
	}
	return r
}

// An article is a whole word ("Alien" keeps its A), or an elided L'.
var leadingArticle = regexp.MustCompile(`(?i)^((the|a|an|le|la|les|un|une|des|der|die|das|el|los|las)\s+|l['’]\s*)`)

// SortKey orders titles without their leading article and accents:
// "The Matrix" sorts as "matrix", "L'Été" as "ete".
func SortKey(title string) string {
	t := strings.TrimSpace(title)
	if s := leadingArticle.ReplaceAllString(t, ""); naming.Key(s) != "" {
		t = s
	}
	return naming.Key(t)
}

// Age ratings: the account limits of identity (all, 10, 12, 16, none) and
// the minimum age of items (0, 10, 12, 16, 18).

// NormalizeRating maps a certification to a minimum age (see package
// rating). nil: unknown.
func NormalizeRating(s string) *int { return rating.Normalize(s) }

// AgeLimitValue converts an account limit ("all", "10", "12", "16",
// "none") to the highest visible minimum age; 99 means no limit.
func AgeLimitValue(limit string) int64 {
	switch limit {
	case "all":
		return 0
	case "10", "12", "16":
		n, _ := strconv.Atoi(limit)
		return int64(n)
	}
	return 99
}

// AgeRatingLabel is the API form of a minimum age.
func AgeRatingLabel(ageMin *int) *string {
	if ageMin == nil {
		return nil
	}
	s := "all"
	if *ageMin > 0 {
		s = strconv.Itoa(*ageMin)
	}
	return &s
}

// Error is a catalogue error with a stable API code.
type Error struct {
	Code   string
	Status int
	Msg    string
}

func (e *Error) Error() string { return e.Msg }

// ErrorCode is the API error code.
func (e *Error) ErrorCode() string { return e.Code }

// HTTPStatus is the HTTP status of the error.
func (e *Error) HTTPStatus() int { return e.Status }

// Errors. An item the caller may not see is reported as not found.
var (
	ErrNotFound = &Error{"not_found", 404, "item not found"}
	ErrBadQuery = &Error{"bad_request", 400, "invalid query"}
)

// Level is one item of the chain a file is linked to, from the top-level
// item down (film; or series › season › episode).
type Level struct {
	Kind   Kind
	Key    string // grouping key, top level only
	Index  int    // season or episode number, child levels only
	Title  string // fallback title when no value gives one
	Values []Value
	IDs    map[string]string // provider → id (tmdb, imdb, tvdb)
}

// LinkRequest attaches a file to the catalogue.
type LinkRequest struct {
	FileID      id.ID
	LibraryID   id.ID
	Chain       []Level
	Edition     string
	Size        int64
	Fingerprint []byte
	Now         time.Time
	Music       *MusicLink // a track
}

// FileRef is a file waiting for identification.
type FileRef struct {
	ID          id.ID
	RelPath     string
	Size        int64
	Fingerprint []byte
	Tags        map[string]string
	// Name and TMDB: a file still downloading (ADR 0048) is identified by its
	// download's name, and the TMDB id its owner gave, not by its .part path.
	Name string
	TMDB int64
}

// IdentifyState of a file.
type IdentifyState string

// Identify states.
const (
	StatePending      IdentifyState = "pending"
	StateLinked       IdentifyState = "linked"
	StateExtra        IdentifyState = "extra"
	StateUnrecognized IdentifyState = "unrecognized"
)
