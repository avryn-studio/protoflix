package httpapi

import (
	"net/http"

	"protoflix/server/internal/books/translate"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// bookTranslationsAPI puts books into other languages with a model (ADR 0076). A
// translation done is read as any file of its book: see booksAPI.
type bookTranslationsAPI struct {
	*authAPI
	svc *translate.Service
}

func (a *bookTranslationsAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/books/{bookId}/translations", a.authed(a.handleList))
	mux.HandleFunc("POST /api/v1/books/{bookId}/translations", a.authed(a.handlePrepare))
	mux.HandleFunc("POST /api/v1/books/{bookId}/translations/{translationId}/start", a.authed(a.handleStart))
	mux.HandleFunc("POST /api/v1/books/{bookId}/translations/{translationId}/stop", a.authed(a.handleStop))
	mux.HandleFunc("DELETE /api/v1/books/{bookId}/translations/{translationId}", a.authed(a.handleDelete))
}

func (a *bookTranslationsAPI) reply(w http.ResponseWriter, r *http.Request, status int, v translate.View, err error) {
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, status, v)
}

func (a *bookTranslationsAPI) handleList(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if book, ok := pathID(w, r, "bookId", id.Book); ok {
		v, err := a.svc.View(r.Context(), p, book)
		a.reply(w, r, http.StatusOK, v, err)
	}
}

func (a *bookTranslationsAPI) handlePrepare(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	book, ok := pathID(w, r, "bookId", id.Book)
	if !ok {
		return
	}
	var in struct {
		FileID   string `json:"file_id"`
		Language string `json:"language"`
		Pictures bool   `json:"pictures"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	file, err := id.Decode(id.File, in.FileID)
	if err != nil {
		writeProblem(w, r, badRequest("file_id: malformed identifier"))
		return
	}
	v, err := a.svc.Prepare(r.Context(), p, book, file, in.Language, in.Pictures)
	a.reply(w, r, http.StatusOK, v, err)
}

func (a *bookTranslationsAPI) ids(w http.ResponseWriter, r *http.Request) (book, tr id.ID, ok bool) {
	if book, ok = pathID(w, r, "bookId", id.Book); ok {
		tr, ok = pathID(w, r, "translationId", id.File)
	}
	return book, tr, ok
}

// handleStart is the agreement: from here, the text goes to the model.
func (a *bookTranslationsAPI) handleStart(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	book, tr, ok := a.ids(w, r)
	if !ok {
		return
	}
	var in struct {
		Destination string `json:"destination"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	v, err := a.svc.Start(r.Context(), p, book, tr, in.Destination)
	if err == nil {
		// What leaves the house, and who said so, is on record; not which book by name.
		_ = a.authAPI.svc.RecordAdminAction(r.Context(), p, "book_translation.started", "book",
			map[string]any{"book": id.Encode(id.Book, book), "host": v.Setup.Host, "model": v.Setup.Model})
	}
	a.reply(w, r, http.StatusAccepted, v, err)
}

func (a *bookTranslationsAPI) handleStop(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if book, tr, ok := a.ids(w, r); ok {
		v, err := a.svc.Stop(r.Context(), p, book, tr)
		a.reply(w, r, http.StatusOK, v, err)
	}
}

func (a *bookTranslationsAPI) handleDelete(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	book, tr, ok := a.ids(w, r)
	if !ok {
		return
	}
	if err := a.svc.Delete(r.Context(), p, book, tr); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
