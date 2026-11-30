package httpapi

import (
	"net/http"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// handleTrailerFile serves a local trailer, with the rights of its work.
func (a *catalogAPI) handleTrailerFile(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	itemID, ok := pathID(w, r, "itemId", id.Item)
	if !ok {
		return
	}
	trailerID, ok := pathID(w, r, "trailerId", id.Trailer)
	if !ok {
		return
	}
	f, err := a.svc.OpenTrailer(r.Context(), p, itemID, trailerID)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	defer f.File.Close()
	h := w.Header()
	h.Set("Content-Type", f.ContentType)
	h.Set("ETag", f.ETag)
	h.Set("Cache-Control", "private, no-store")
	h.Set("Content-Security-Policy", "default-src 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, "", f.ModTime, f.File) // Range, If-Range, 206/416
}
