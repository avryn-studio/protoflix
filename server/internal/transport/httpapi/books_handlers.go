package httpapi

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"protoflix/server/internal/books"
	"protoflix/server/internal/books/epub"
	"protoflix/server/internal/books/frame"
	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/apierror"
	"protoflix/server/internal/platform/id"
)

type booksAPI struct {
	*authAPI
	svc *books.Service
}

func (a *booksAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/books", a.authed(a.handleList))
	mux.HandleFunc("GET /api/v1/books/reading", a.authed(a.handleReading))
	mux.HandleFunc("GET /api/v1/books/authors", a.authed(a.handleAuthors))
	mux.HandleFunc("GET /api/v1/books/series", a.authed(a.handleSeries))
	mux.HandleFunc("GET /api/v1/books/frames/epub", handleBookFrame(books.EPUB))
	mux.HandleFunc("GET /api/v1/books/frames/pdf", handleBookFrame(books.PDF))
	mux.HandleFunc("GET /api/v1/books/time", a.authed(a.handleReadingTime))
	mux.HandleFunc("POST /api/v1/books/{bookId}/time", a.authed(a.handleAddTime))
	mux.HandleFunc("PUT /api/v1/books/goal", a.authed(a.handleGoal))
	mux.HandleFunc("GET /api/v1/books/{bookId}", a.authed(a.handleGet))
	mux.HandleFunc("PATCH /api/v1/books/{bookId}", a.authed(a.handleEdit))
	mux.HandleFunc("DELETE /api/v1/books/{bookId}", a.authed(a.handleDelete))
	mux.HandleFunc("GET /api/v1/books/{bookId}/cover", a.authed(a.handleCover))
	mux.HandleFunc("PUT /api/v1/books/{bookId}/cover", a.authed(a.handleSetCover))
	mux.HandleFunc("DELETE /api/v1/books/{bookId}/cover", a.authed(a.handleResetCover))
	mux.HandleFunc("PUT /api/v1/books/{bookId}/progress", a.authed(a.handleProgress))
	mux.HandleFunc("DELETE /api/v1/books/{bookId}/progress", a.authed(a.handleClearProgress))
	mux.HandleFunc("GET /api/v1/books/{bookId}/bookmarks", a.authed(a.handleBookmarks))
	mux.HandleFunc("POST /api/v1/books/{bookId}/bookmarks", a.authed(a.handleAddBookmark))
	mux.HandleFunc("DELETE /api/v1/books/{bookId}/bookmarks/{bookmarkId}", a.authed(a.handleDeleteBookmark))
	mux.HandleFunc("GET /api/v1/books/{bookId}/notes", a.authed(a.handleNotes))
	mux.HandleFunc("POST /api/v1/books/{bookId}/notes", a.authed(a.handleAddNote))
	mux.HandleFunc("PATCH /api/v1/books/{bookId}/notes/{noteId}", a.authed(a.handleEditNote))
	mux.HandleFunc("DELETE /api/v1/books/{bookId}/notes/{noteId}", a.authed(a.handleDeleteNote))
	mux.HandleFunc("GET /api/v1/books/{bookId}/files/{fileId}", a.authed(a.handleFile))
	mux.HandleFunc("GET /api/v1/books/{bookId}/files/{fileId}/content", a.authed(a.handleContent))
	mux.HandleFunc("GET /api/v1/books/{bookId}/files/{fileId}/chapters/{chapter}", a.authed(a.handleChapter))
	mux.HandleFunc("GET /api/v1/books/{bookId}/files/{fileId}/resources/{resource}", a.authed(a.handleResource))
	mux.HandleFunc("GET /api/v1/books/{bookId}/files/{fileId}/search", a.authed(a.handleSearch))
}

type bookAuthorJSON struct {
	Name string `json:"name"`
	Key  string `json:"key"`
}

type bookSeriesJSON struct {
	Name  string   `json:"name"`
	Key   string   `json:"key"`
	Index *float64 `json:"index"`
}

type bookProgressJSON struct {
	FileID    *string   `json:"file_id"`
	Place     int       `json:"place"`
	Offset    int       `json:"offset"`
	Percent   float64   `json:"percent"`
	Finished  bool      `json:"finished"`
	UpdatedAt time.Time `json:"updated_at"`
}

type bookJSON struct {
	ID        string            `json:"id"`
	LibraryID string            `json:"library_id"`
	Title     string            `json:"title"`
	Authors   []bookAuthorJSON  `json:"authors"`
	Series    *bookSeriesJSON   `json:"series"`
	Year      *int              `json:"year"`
	Language  string            `json:"language"`
	CoverURL  *string           `json:"cover_url"`
	Formats   []string          `json:"formats"`
	Progress  *bookProgressJSON `json:"progress"`
	AddedAt   time.Time         `json:"added_at"`
}

type bookFileJSON struct {
	ID        string    `json:"id"`
	Format    string    `json:"format"`
	State     string    `json:"state"`
	Problem   string    `json:"problem"`
	SizeBytes int64     `json:"size_bytes"`
	Pages     int       `json:"pages"`
	UpdatedAt time.Time `json:"updated_at"`
	// Path within the library, for administrators.
	Path string `json:"path,omitempty"`
}

type bookDetailJSON struct {
	bookJSON
	Publisher string         `json:"publisher"`
	Published string         `json:"published"`
	ISBN      string         `json:"isbn"`
	Synopsis  string         `json:"synopsis"`
	Subjects  []string       `json:"subjects"`
	AgeRating *string        `json:"age_rating"`
	Files     []bookFileJSON `json:"files"`
	CanEdit   bool           `json:"can_edit"`
	Own       bool           `json:"own"`
	Corrected []string       `json:"corrected"`
	// CoverSource: manual, page, file or null.
	CoverSource *string `json:"cover_source"`
}

func bookProgress(p *books.Progress) *bookProgressJSON {
	if p == nil {
		return nil
	}
	out := &bookProgressJSON{Place: p.Place, Offset: p.Offset, Percent: p.Percent, Finished: p.Finished, UpdatedAt: p.UpdatedAt}
	if p.File != nil {
		f := id.Encode(id.File, *p.File)
		out.FileID = &f
	}
	return out
}

func bookView(r books.Record) bookJSON {
	bid := id.Encode(id.Book, r.ID)
	out := bookJSON{ID: bid, LibraryID: id.Encode(id.Library, r.Library), Title: r.Title, Authors: []bookAuthorJSON{}, Language: r.Language,
		Formats: []string{}, Progress: bookProgress(r.Progress), AddedAt: r.AddedAt}
	for _, a := range r.Authors {
		out.Authors = append(out.Authors, bookAuthorJSON{a.Name, a.Key})
	}
	if r.Series != "" {
		out.Series = &bookSeriesJSON{r.Series, r.SeriesKey(), r.SeriesIndex}
	}
	if len(r.Published) >= 4 {
		if y, err := strconv.Atoi(r.Published[:4]); err == nil {
			out.Year = &y
		}
	}
	if r.CoverSource != "" {
		u := "/api/v1/books/" + bid + "/cover?v=" + strconv.FormatInt(r.CoverVersion, 36)
		out.CoverURL = &u
	}
	for _, f := range r.Files {
		if f.State == books.Ready && (len(out.Formats) == 0 || out.Formats[len(out.Formats)-1] != f.Format) {
			out.Formats = append(out.Formats, f.Format)
		}
	}
	return out
}

func bookViews(l []books.Record) []bookJSON {
	out := make([]bookJSON, len(l))
	for i, r := range l {
		out[i] = bookView(r)
	}
	return out
}

func (a *booksAPI) detail(r *http.Request, p identity.Principal, b books.Record) bookDetailJSON {
	out := bookDetailJSON{bookJSON: bookView(b), Publisher: b.Publisher, Published: b.Published, ISBN: b.ISBN, Synopsis: b.Synopsis, Subjects: b.Subjects,
		AgeRating: catalog.AgeRatingLabel(b.AgeMin), Files: []bookFileJSON{}, CanEdit: a.svc.MayEdit(r.Context(), p, b), Own: a.svc.IsOwn(r.Context(), p, b), Corrected: []string{}}
	if out.Subjects == nil {
		out.Subjects = []string{}
	}
	if b.CoverSource != "" {
		out.CoverSource = &b.CoverSource
	}
	if out.CanEdit && b.Locked != nil {
		out.Corrected = b.Locked
	}
	for _, f := range b.Files {
		x := bookFileJSON{ID: id.Encode(id.File, f.ID), Format: f.Format, State: f.State, Problem: f.Problem, SizeBytes: f.Size, Pages: f.Pages, UpdatedAt: f.ModTime}
		if out.CanEdit {
			x.Path = f.RelPath
		}
		out.Files = append(out.Files, x)
	}
	return out
}

// bookQuery reads what the lists have in common. The cursor is a place in the list.
func bookQuery(w http.ResponseWriter, r *http.Request) (books.Query, bool) {
	limit, ok := limitOf(w, r)
	if !ok {
		return books.Query{}, false
	}
	v := r.URL.Query()
	q := books.Query{Sort: v.Get("sort"), Author: v.Get("author"), Series: v.Get("series"), Text: v.Get("q"), State: v.Get("state"), Limit: limit}
	if s := v.Get("library_id"); s != "" {
		lib, err := id.Decode(id.Library, s)
		if err != nil {
			writeProblem(w, r, badRequest("library_id: malformed identifier"))
			return q, false
		}
		q.Library = &lib
	}
	if s := v.Get("cursor"); s != "" {
		b, err := base64.RawURLEncoding.DecodeString(s)
		n, err2 := strconv.Atoi(strings.TrimPrefix(string(b), "o"))
		if err != nil || err2 != nil || n < 0 {
			writeProblem(w, r, badRequest("cursor: malformed"))
			return q, false
		}
		q.Offset = n
	}
	return q, true
}

func bookPage(items any, n, total int, q books.Query) map[string]any {
	out := map[string]any{"items": items, "total": total, "next_cursor": nil}
	if q.Offset+n < total && n > 0 {
		out["next_cursor"] = base64.RawURLEncoding.EncodeToString([]byte("o" + strconv.Itoa(q.Offset+n)))
	}
	return out
}

func (a *booksAPI) handleList(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	q, ok := bookQuery(w, r)
	if !ok {
		return
	}
	l, total, err := a.svc.List(r.Context(), p, q)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, bookPage(bookViews(l), len(l), total, q))
}

func (a *booksAPI) handleReading(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	limit, ok := limitOf(w, r)
	if !ok {
		return
	}
	l, err := a.svc.Reading(r.Context(), p, limit)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": bookViews(l)})
}

type bookGroupJSON struct {
	Key      string   `json:"key"`
	Name     string   `json:"name"`
	Author   string   `json:"author,omitempty"`
	Books    int      `json:"books"`
	Finished int      `json:"finished"`
	BookIDs  []string `json:"book_ids"`
}

func (a *booksAPI) groups(w http.ResponseWriter, r *http.Request, q books.Query, l []books.Group, total int, err error) {
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	out := make([]bookGroupJSON, len(l))
	for i, g := range l {
		out[i] = bookGroupJSON{Key: g.Key, Name: g.Name, Author: g.Author, Books: g.Books, Finished: g.Finished, BookIDs: []string{}}
		for _, b := range g.Covers {
			out[i].BookIDs = append(out[i].BookIDs, id.Encode(id.Book, b))
		}
	}
	writeJSON(w, http.StatusOK, bookPage(out, len(out), total, q))
}

func (a *booksAPI) handleAuthors(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if q, ok := bookQuery(w, r); ok {
		l, total, err := a.svc.Authors(r.Context(), p, q)
		a.groups(w, r, q, l, total, err)
	}
}

func (a *booksAPI) handleSeries(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if q, ok := bookQuery(w, r); ok {
		l, total, err := a.svc.Series(r.Context(), p, q)
		a.groups(w, r, q, l, total, err)
	}
}

func (a *booksAPI) reply(w http.ResponseWriter, r *http.Request, p identity.Principal, b books.Record, err error) {
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, a.detail(r, p, b))
}

func (a *booksAPI) handleGet(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if book, ok := pathID(w, r, "bookId", id.Book); ok {
		b, err := a.svc.Get(r.Context(), p, book)
		a.reply(w, r, p, b, err)
	}
}

func (a *booksAPI) handleEdit(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	book, ok := pathID(w, r, "bookId", id.Book)
	if !ok {
		return
	}
	var in books.Edit
	if !decodeJSON(w, r, &in) {
		return
	}
	b, err := a.svc.Edit(r.Context(), p, book, in)
	a.reply(w, r, p, b, err)
}

func (a *booksAPI) handleDelete(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	book, ok := pathID(w, r, "bookId", id.Book)
	if !ok {
		return
	}
	if err := a.svc.Delete(r.Context(), p, book, r.Header.Get("X-Confirm-Delete")); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// closedCSP: what a book holds is data, whoever opens its address.
const closedCSP = "default-src 'none'; sandbox; frame-ancestors 'none'"

func (a *booksAPI) handleCover(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	book, ok := pathID(w, r, "bookId", id.Book)
	if !ok {
		return
	}
	img, err := a.svc.Cover(r.Context(), p, book)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "image/jpeg")
	h.Set("Cache-Control", "private, max-age=604800")
	h.Set("Content-Security-Policy", closedCSP)
	_, _ = w.Write(img)
}

const maxCoverUpload = 16 << 20

func (a *booksAPI) handleSetCover(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	book, ok := pathID(w, r, "bookId", id.Book)
	if !ok {
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxCoverUpload))
	if err != nil {
		writeProblem(w, r, apierror.New(http.StatusRequestEntityTooLarge, apierror.CodeBadRequest, "16 MB at most"))
		return
	}
	source := r.URL.Query().Get("source")
	if source == "" {
		source = "manual"
	}
	b, err := a.svc.SetCover(r.Context(), p, book, source, data)
	a.reply(w, r, p, b, err)
}

func (a *booksAPI) handleResetCover(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if book, ok := pathID(w, r, "bookId", id.Book); ok {
		b, err := a.svc.ResetCover(r.Context(), p, book)
		a.reply(w, r, p, b, err)
	}
}

type bookPlaceJSON struct {
	FileID  *string `json:"file_id"`
	Place   int     `json:"place"`
	Offset  int     `json:"offset"`
	Percent float64 `json:"percent"`
}

func (b bookPlaceJSON) file(w http.ResponseWriter, r *http.Request) (*id.ID, bool) {
	if b.FileID == nil {
		return nil, true
	}
	f, err := id.Decode(id.File, *b.FileID)
	if err != nil {
		writeProblem(w, r, badRequest("file_id: malformed identifier"))
		return nil, false
	}
	return &f, true
}

func (a *booksAPI) handleProgress(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	book, ok := pathID(w, r, "bookId", id.Book)
	if !ok {
		return
	}
	var in struct {
		bookPlaceJSON
		Finished bool `json:"finished"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	file, ok := in.file(w, r)
	if !ok {
		return
	}
	pr := books.Progress{File: file, Place: in.Place, Offset: in.Offset, Percent: in.Percent, Finished: in.Finished}
	var err error
	// The place this device last knew of; a client that does not say has the last word.
	switch known := r.URL.Query().Get("known"); known {
	case "":
		pr, err = a.svc.SetProgress(r.Context(), p, book, pr)
	default:
		var at time.Time
		if known != "none" {
			if at, err = time.Parse(time.RFC3339Nano, known); err != nil {
				writeProblem(w, r, badRequest("known: the updated_at of a place, or none"))
				return
			}
		}
		pr, err = a.svc.MoveProgress(r.Context(), p, book, pr, at)
	}
	if further, ok := errors.AsType[*books.FurtherError](err); ok {
		out := apierror.New(further.HTTPStatus(), apierror.Code(further.ErrorCode()), further.Error())
		out.CorrelationID = CorrelationID(r.Context())
		w.Header().Set("Content-Type", apierror.ContentType)
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(out.Status)
		_ = json.NewEncoder(w).Encode(struct {
			apierror.Problem
			Progress *bookProgressJSON `json:"progress"`
		}{out, bookProgress(&further.At)})
		return
	}
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, bookProgress(&pr))
}

type readDayJSON struct {
	Day     string `json:"day"`
	Seconds int    `json:"seconds"`
}

func (a *booksAPI) handleAddTime(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	book, ok := pathID(w, r, "bookId", id.Book)
	if !ok {
		return
	}
	var in readDayJSON
	if !decodeJSON(w, r, &in) {
		return
	}
	if err := a.svc.AddTime(r.Context(), p, book, books.ReadDay(in)); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *booksAPI) handleReadingTime(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var book *id.ID
	if v := r.URL.Query().Get("book_id"); v != "" {
		b, err := id.Decode(id.Book, v)
		if err != nil {
			writeProblem(w, r, badRequest("book_id: malformed identifier"))
			return
		}
		book = &b
	}
	t, err := a.svc.ReadingTime(r.Context(), p, book)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	days := make([]readDayJSON, len(t.Days))
	for i, d := range t.Days {
		days[i] = readDayJSON(d)
	}
	writeJSON(w, http.StatusOK, map[string]any{"days": days, "finished": t.Finished, "goal": t.Goal})
}

func (a *booksAPI) handleGoal(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		Minutes int `json:"minutes"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	if err := a.svc.SetGoal(r.Context(), p, in.Minutes); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *booksAPI) handleClearProgress(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	book, ok := pathID(w, r, "bookId", id.Book)
	if !ok {
		return
	}
	if err := a.svc.ClearProgress(r.Context(), p, book); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type bookmarkJSON struct {
	ID string `json:"id"`
	bookPlaceJSON
	Label     string    `json:"label"`
	CreatedAt time.Time `json:"created_at"`
}

func bookmarkView(b books.Bookmark) bookmarkJSON {
	out := bookmarkJSON{ID: id.Encode(id.Bookmark, b.ID), bookPlaceJSON: bookPlaceJSON{Place: b.Place, Offset: b.Offset, Percent: b.Percent}, Label: b.Label, CreatedAt: b.CreatedAt}
	if b.File != nil {
		f := id.Encode(id.File, *b.File)
		out.FileID = &f
	}
	return out
}

func (a *booksAPI) handleBookmarks(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	book, ok := pathID(w, r, "bookId", id.Book)
	if !ok {
		return
	}
	l, err := a.svc.Bookmarks(r.Context(), p, book)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	out := make([]bookmarkJSON, len(l))
	for i, b := range l {
		out[i] = bookmarkView(b)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (a *booksAPI) handleAddBookmark(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	book, ok := pathID(w, r, "bookId", id.Book)
	if !ok {
		return
	}
	var in struct {
		bookPlaceJSON
		Label string `json:"label"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	file, ok := in.file(w, r)
	if !ok {
		return
	}
	b, err := a.svc.AddBookmark(r.Context(), p, book, books.Bookmark{File: file, Place: in.Place, Offset: in.Offset, Percent: in.Percent, Label: in.Label})
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, bookmarkView(b))
}

func (a *booksAPI) handleDeleteBookmark(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	book, ok := pathID(w, r, "bookId", id.Book)
	if !ok {
		return
	}
	mark, ok := pathID(w, r, "bookmarkId", id.Bookmark)
	if !ok {
		return
	}
	if err := a.svc.DeleteBookmark(r.Context(), p, book, mark); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type bookNoteJSON struct {
	ID string `json:"id"`
	bookPlaceJSON
	Length    int       `json:"length"`
	Color     string    `json:"color"`
	Quote     string    `json:"quote"`
	Note      string    `json:"note"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func bookNoteView(n books.Note) bookNoteJSON {
	out := bookNoteJSON{ID: id.Encode(id.BookNote, n.ID), bookPlaceJSON: bookPlaceJSON{Place: n.Place, Offset: n.Offset, Percent: n.Percent}, Length: n.Length, Color: n.Color, Quote: n.Quote, Note: n.Text, CreatedAt: n.CreatedAt, UpdatedAt: n.UpdatedAt}
	if n.File != nil {
		f := id.Encode(id.File, *n.File)
		out.FileID = &f
	}
	return out
}

func (a *booksAPI) handleNotes(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	book, ok := pathID(w, r, "bookId", id.Book)
	if !ok {
		return
	}
	l, err := a.svc.Notes(r.Context(), p, book)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	out := make([]bookNoteJSON, len(l))
	for i, n := range l {
		out[i] = bookNoteView(n)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (a *booksAPI) handleAddNote(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	book, ok := pathID(w, r, "bookId", id.Book)
	if !ok {
		return
	}
	var in struct {
		bookPlaceJSON
		Length int    `json:"length"`
		Color  string `json:"color"`
		Quote  string `json:"quote"`
		Note   string `json:"note"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	file, ok := in.file(w, r)
	if !ok {
		return
	}
	n, err := a.svc.AddNote(r.Context(), p, book, books.Note{File: file, Place: in.Place, Offset: in.Offset, Length: in.Length, Percent: in.Percent, Color: in.Color, Quote: in.Quote, Text: in.Note})
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, bookNoteView(n))
}

func bookNote(w http.ResponseWriter, r *http.Request) (book, note id.ID, ok bool) {
	if book, ok = pathID(w, r, "bookId", id.Book); !ok {
		return
	}
	note, ok = pathID(w, r, "noteId", id.BookNote)
	return
}

func (a *booksAPI) handleEditNote(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	book, note, ok := bookNote(w, r)
	if !ok {
		return
	}
	var in struct {
		Color *string `json:"color"`
		Note  *string `json:"note"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	n, err := a.svc.EditNote(r.Context(), p, book, note, in.Color, in.Note)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, bookNoteView(n))
}

func (a *booksAPI) handleDeleteNote(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	book, note, ok := bookNote(w, r)
	if !ok {
		return
	}
	if err := a.svc.DeleteNote(r.Context(), p, book, note); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------- the text itself ----------

func bookFile(w http.ResponseWriter, r *http.Request) (book, file id.ID, ok bool) {
	if book, ok = pathID(w, r, "bookId", id.Book); !ok {
		return
	}
	file, ok = pathID(w, r, "fileId", id.File)
	return
}

var bookTypes = map[string]string{books.EPUB: "application/epub+zip", books.PDF: "application/pdf"}

// handleFile gives the file whole, by ranges: a PDF for the reader, an EPUB for an
// application. Never shown by the browser itself.
func (a *booksAPI) handleFile(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	book, file, ok := bookFile(w, r)
	if !ok {
		return
	}
	f, info, err := a.svc.OpenFile(r.Context(), p, book, file)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	defer f.Close()
	h := w.Header()
	h.Set("Content-Type", bookTypes[info.Format])
	h.Set("Content-Disposition", `attachment; filename="book.`+info.Format+`"`)
	h.Set("Cache-Control", "private, no-cache")
	h.Set("ETag", `"`+strconv.FormatInt(info.ModTime.UnixMilli(), 36)+"-"+strconv.FormatInt(info.Size, 36)+`"`)
	h.Set("Content-Security-Policy", closedCSP)
	http.ServeContent(w, r, "", info.ModTime, f)
}

func (a *booksAPI) handleContent(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	book, file, ok := bookFile(w, r)
	if !ok {
		return
	}
	f, err := a.svc.Content(r.Context(), p, book, file)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	lengths, toc := f.Outline.Lengths, f.Outline.TOC
	if lengths == nil {
		lengths = []int{}
	}
	if toc == nil {
		toc = []epub.Place{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"format": f.Format, "pages": f.Pages, "lengths": lengths, "toc": toc, "rtl": f.Outline.RTL, "fixed": f.Outline.Fixed,
		"password": f.Problem == "password"})
}

func bookNumber(w http.ResponseWriter, r *http.Request, name string) (int, bool) {
	n, err := strconv.Atoi(r.PathValue(name))
	if err != nil || n < 0 {
		writeProblem(w, r, notFoundProblem())
		return 0, false
	}
	return n, true
}

func (a *booksAPI) handleChapter(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	book, file, ok := bookFile(w, r)
	if !ok {
		return
	}
	n, ok := bookNumber(w, r, "chapter")
	if !ok {
		return
	}
	c, err := a.svc.Chapter(r.Context(), p, book, file, n)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (a *booksAPI) handleResource(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	book, file, ok := bookFile(w, r)
	if !ok {
		return
	}
	n, ok := bookNumber(w, r, "resource")
	if !ok {
		return
	}
	data, t, err := a.svc.Resource(r.Context(), p, book, file, n)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", t)
	h.Set("Cache-Control", "private, max-age=3600")
	h.Set("Content-Security-Policy", closedCSP)
	h.Set("Content-Disposition", "attachment")
	_, _ = w.Write(data)
}

func (a *booksAPI) handleSearch(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	book, file, ok := bookFile(w, r)
	if !ok {
		return
	}
	hits, more, err := a.svc.Search(r.Context(), p, book, file, r.URL.Query().Get("q"))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	if hits == nil {
		hits = []epub.Hit{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"hits": hits, "more": more})
}

// handleBookFrame gives the page a book is shown in: the same for everyone, it holds
// nothing of any book (package frame).
func handleBookFrame(format string) http.HandlerFunc {
	page := frame.EPUB
	if format == books.PDF {
		page = frame.PDF
	}
	return func(w http.ResponseWriter, _ *http.Request) {
		h := w.Header()
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Content-Security-Policy", page.CSP)
		h.Set("Cache-Control", "no-cache")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		_, _ = io.WriteString(w, page.HTML)
	}
}
