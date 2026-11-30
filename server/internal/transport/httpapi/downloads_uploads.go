package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"protoflix/server/internal/downloads"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// Files dropped on the site (ADR 0047): announced, then sent in pieces with
// the protocol of « Ma bibliothèque » (Upload-Offset, HEAD, PATCH).

// maxDropBody bounds an announce: 500 paths of at most 1 KiB, and their sizes.
const maxDropBody = 1 << 20

func (a *downloadsAPI) registerUploads(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/downloads/uploads", a.authed(a.handleAnnounce))
	mux.HandleFunc("GET /api/v1/downloads/{downloadId}/files", a.authed(a.handleDropFiles))
	mux.HandleFunc("HEAD /api/v1/downloads/{downloadId}/files/{index}", a.authed(a.handleDropOffset))
	mux.HandleFunc("PATCH /api/v1/downloads/{downloadId}/files/{index}", a.authed(a.handleDropAppend))
}

func dropHeaders(w http.ResponseWriter, st downloads.UploadState) {
	h := w.Header()
	h.Set("Upload-Offset", strconv.FormatInt(st.Offset, 10))
	h.Set("Upload-Length", strconv.FormatInt(st.Size, 10))
	h.Set("Cache-Control", "no-store")
}

type dropJSON struct {
	Download downloads.View          `json:"download"`
	Files    []downloads.UploadState `json:"files"`
}

func (a *downloadsAPI) handleAnnounce(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		Library     string                 `json:"destination_library_id"`
		Destination string                 `json:"destination"`
		Files       []downloads.UploadFile `json:"files"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxDropBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		writeProblem(w, r, badRequest("invalid JSON body: "+jsonErrorDetail(err)))
		return
	}
	private := in.Destination == "private"
	if in.Destination != "" && !private {
		writeProblem(w, r, badRequest("destination: private, or a destination_library_id"))
		return
	}
	var libID id.ID
	if !private {
		var err error
		if libID, err = id.Decode(id.Library, in.Library); err != nil {
			writeProblem(w, r, badRequest("destination_library_id: invalid id"))
			return
		}
	}
	d, files, err := a.svc.Announce(r.Context(), p, downloads.UploadRequest{Library: libID, Private: private, Files: in.Files})
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/downloads/"+id.Encode(id.Download, d.ID)+"/files")
	writeJSON(w, http.StatusCreated, dropJSON{Download: downloads.ToView(d), Files: files})
}

func (a *downloadsAPI) handleDropFiles(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	dID, ok := pathID(w, r, "downloadId", id.Download)
	if !ok {
		return
	}
	files, err := a.svc.UploadStates(r.Context(), p, dID)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"files": files})
}

func dropIndex(w http.ResponseWriter, r *http.Request) (int, bool) {
	n, err := strconv.Atoi(r.PathValue("index"))
	if err != nil || n < 0 {
		writeProblem(w, r, notFoundProblem())
		return 0, false
	}
	return n, true
}

func (a *downloadsAPI) handleDropOffset(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	dID, ok := pathID(w, r, "downloadId", id.Download)
	if !ok {
		return
	}
	n, ok := dropIndex(w, r)
	if !ok {
		return
	}
	st, err := a.svc.UploadOffset(r.Context(), p, dID, n)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	dropHeaders(w, st)
	w.WriteHeader(http.StatusNoContent)
}

func (a *downloadsAPI) handleDropAppend(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	dID, ok := pathID(w, r, "downloadId", id.Download)
	if !ok {
		return
	}
	n, ok := dropIndex(w, r)
	if !ok {
		return
	}
	if r.Header.Get("Content-Type") != "application/offset+octet-stream" {
		writeProblem(w, r, badRequest("Content-Type: application/offset+octet-stream expected"))
		return
	}
	offset, err := strconv.ParseInt(r.Header.Get("Upload-Offset"), 10, 64)
	if err != nil || offset < 0 {
		writeProblem(w, r, badRequest("Upload-Offset: a number is required"))
		return
	}
	st, whole, err := a.svc.Append(r.Context(), p, dID, n, offset, idleBody{Reader: r.Body, rc: http.NewResponseController(w)})
	dropHeaders(w, st)
	if err != nil {
		var de *downloads.Error
		if !errors.As(err, &de) && st.Offset < st.Size {
			// The connection broke, or the disk said no: the client asks HEAD and resumes.
			a.log.InfoContext(r.Context(), "drop piece cut", "error", err)
		}
		a.writeError(w, r, err)
		return
	}
	if whole {
		w.Header().Set("Upload-Complete", "1")
	}
	w.WriteHeader(http.StatusNoContent)
}
