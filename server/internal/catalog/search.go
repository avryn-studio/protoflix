package catalog

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// Search finds films, series and personal videos by title, original title
// or genre, within the caller's libraries and age limit (ADR 0015); on its
// first page, the people credited on them found by name too.
func (s *Service) Search(ctx context.Context, p identity.Principal, text, cursor string, limit int) (Page, error) {
	text = strings.TrimSpace(text)
	if text == "" || utf8.RuneCountInString(text) > 200 {
		return Page{}, &Error{"bad_request", 400, "q must hold 1 to 200 characters"}
	}
	offset := 0
	if cursor != "" {
		b, err := base64.RawURLEncoding.DecodeString(cursor)
		n, cerr := strconv.Atoi(strings.TrimPrefix(string(b), "o:"))
		if err != nil || cerr != nil || !strings.HasPrefix(string(b), "o:") || n < 0 || n > 10000 {
			return Page{}, ErrBadQuery
		}
		offset = n
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	libs, err := s.visible(ctx, p)
	if err != nil {
		return Page{}, err
	}
	libs = s.withoutOwn(ctx, p, libs)
	if len(libs) == 0 {
		return Page{Items: []Summary{}}, nil
	}
	items, more, err := s.store.Search(ctx, Query{Libraries: libs, AgeLimit: AgeLimitValue(string(p.Policy.AgeLimit)), Limit: limit,
		Hidden: s.hiddenTwins(ctx, libs, "")}, text, offset)
	if err != nil {
		return Page{}, err
	}
	sums, err := s.summaries(ctx, p, items)
	if err != nil {
		return Page{}, err
	}
	page := Page{Items: sums}
	if offset == 0 {
		scope := Query{Libraries: libs, AgeLimit: AgeLimitValue(string(p.Policy.AgeLimit))}
		if page.People, err = s.searchPeople(ctx, scope, text); err != nil {
			return Page{}, err
		}
		if page.Sagas, err = s.searchSagas(ctx, scope, text); err != nil {
			return Page{}, err
		}
		scope.Hidden = s.hiddenTwins(ctx, libs, "")
		if page.Genres, err = s.searchGenres(ctx, scope, text); err != nil {
			return Page{}, err
		}
	}
	if more {
		next := base64.RawURLEncoding.EncodeToString([]byte("o:" + strconv.Itoa(offset+len(items))))
		page.NextCursor = &next
	}
	return page, nil
}

// Correction is a manual change of an item's metadata (admin). A nil
// field is left as is; a JSON null clears the manual value, giving the
// field back to the NFO, provider or file name.
type Correction map[string]json.RawMessage

// correctable fields, as named in the API.
var correctable = map[string]string{
	"title": FieldTitle, "original_title": FieldOriginalTitle, "sort_title": FieldSortTitle, "year": FieldYear,
	"synopsis": FieldSynopsis, "age_rating": FieldAgeMin, "genres": FieldGenres,
}

func invalidField(f, msg string) error { return &Error{"validation_failed", 422, f + ": " + msg} }

// Correct applies manual, locked values to an item (admin).
func (s *Service) Correct(ctx context.Context, p identity.Principal, itemID id.ID, c Correction) (Detail, error) {
	if !p.IsAdmin() {
		return Detail{}, errForbidden
	}
	if _, err := s.adminItem(ctx, p, itemID); err != nil {
		return Detail{}, err
	}
	if len(c) == 0 {
		return Detail{}, invalidField("body", "no field to change")
	}
	values := map[string]json.RawMessage{}
	for name, raw := range c {
		field, ok := correctable[name]
		if !ok {
			return Detail{}, invalidField(name, "not a correctable field")
		}
		if string(raw) == "null" {
			values[field] = nil
			continue
		}
		v, err := checkCorrection(name, raw)
		if err != nil {
			return Detail{}, err
		}
		b, _ := json.Marshal(v)
		values[field] = b
	}
	if err := s.store.SetManual(ctx, itemID, values, time.Now().UTC()); err != nil {
		return Detail{}, err
	}
	s.changed(ctx, itemID)
	return s.Get(ctx, p, itemID)
}

func checkCorrection(name string, raw json.RawMessage) (any, error) {
	text := func(max int, required bool) (any, error) {
		var t string
		if json.Unmarshal(raw, &t) != nil {
			return nil, invalidField(name, "a text is expected")
		}
		t = strings.TrimSpace(strings.ToValidUTF8(t, ""))
		if (required && t == "") || len(t) > max {
			return nil, invalidField(name, "between 1 and "+strconv.Itoa(max)+" bytes")
		}
		return t, nil
	}
	switch name {
	case "title":
		return text(300, true)
	case "original_title", "sort_title":
		return text(300, false)
	case "synopsis":
		return text(10000, false)
	case "year":
		var y int
		if json.Unmarshal(raw, &y) != nil || y < 1880 || y > 2200 {
			return nil, invalidField(name, "a year between 1880 and 2200")
		}
		return y, nil
	case "age_rating":
		var r string
		_ = json.Unmarshal(raw, &r)
		ages := map[string]int{"all": 0, "10": 10, "12": 12, "16": 16, "18": 18}
		a, ok := ages[r]
		if !ok {
			return nil, invalidField(name, "one of all, 10, 12, 16, 18")
		}
		return a, nil
	case "genres":
		var g []string
		if json.Unmarshal(raw, &g) != nil || len(g) > 20 {
			return nil, invalidField(name, "at most 20 genres")
		}
		out := []string{}
		for _, x := range g {
			x = strings.TrimSpace(x)
			if x == "" || len(x) > 64 {
				return nil, invalidField(name, "each genre holds 1 to 64 bytes")
			}
			out = append(out, x)
		}
		return out, nil
	}
	return nil, invalidField(name, "not a correctable field")
}
