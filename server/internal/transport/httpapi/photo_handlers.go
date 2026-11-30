package httpapi

import (
	"net/http"
	"strconv"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/privatespace"
)

func (a *privateAPI) registerPhotos(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/me/library/photos", a.authed(a.handlePhotos))
	mux.HandleFunc("GET /api/v1/me/library/photos/{photoId}/file", a.authed(a.handlePhotoFile))
	mux.HandleFunc("GET /api/v1/me/library/photos/{photoId}/thumbnail", a.authed(a.handlePhotoThumbnail))
	mux.HandleFunc("DELETE /api/v1/me/library/photos/{photoId}", a.authed(a.handleDeletePhoto))
}

func (a *privateAPI) handlePhotos(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	limit := 0
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			writeProblem(w, r, badRequest("limit: a positive number is expected"))
			return
		}
		limit = n
	}
	page, err := a.svc.Photos(r.Context(), p, r.URL.Query().Get("cursor"), limit)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func servePhoto(w http.ResponseWriter, r *http.Request, f privatespace.PhotoFile) {
	defer f.File.Close()
	h := w.Header()
	h.Set("Content-Type", f.ContentType)
	h.Set("ETag", f.ETag)
	h.Set("Cache-Control", "private, max-age=86400")
	h.Set("Content-Security-Policy", "default-src 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, "", f.ModTime, f.File)
}

func (a *privateAPI) handlePhotoFile(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	pid, ok := pathID(w, r, "photoId", id.Photo)
	if !ok {
		return
	}
	f, err := a.svc.OpenPhoto(r.Context(), p, pid)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	servePhoto(w, r, f)
}

func (a *privateAPI) handlePhotoThumbnail(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	pid, ok := pathID(w, r, "photoId", id.Photo)
	if !ok {
		return
	}
	width := privatespace.ThumbnailWidths[0]
	if v := r.URL.Query().Get("width"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			writeProblem(w, r, badRequest("width: a number is expected"))
			return
		}
		width = n
	}
	f, err := a.svc.Thumbnail(r.Context(), p, pid, width)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	servePhoto(w, r, f)
}

func (a *privateAPI) handleDeletePhoto(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	pid, ok := pathID(w, r, "photoId", id.Photo)
	if !ok {
		return
	}
	if err := a.svc.DeletePhoto(r.Context(), p, pid, r.Header.Get("X-Confirm-Delete")); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
