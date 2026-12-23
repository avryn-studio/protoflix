package httpapi

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/apierror"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/privatespace"
)

// uploadIdle: a client that sends nothing for this long is gone; what arrived
// is kept, and it resumes.
const uploadIdle = 60 * time.Second

type privateAPI struct {
	*authAPI
	svc *privatespace.Service
}

func (a *privateAPI) register(mux *http.ServeMux) {
	a.registerPhotos(mux)
	mux.HandleFunc("GET /api/v1/me/library", a.authed(a.handleSpace))
	mux.HandleFunc("POST /api/v1/me/library/uploads", a.authed(a.handleCreate))
	mux.HandleFunc("HEAD /api/v1/me/library/uploads/{uploadId}", a.authed(a.handleOffset))
	mux.HandleFunc("PATCH /api/v1/me/library/uploads/{uploadId}", a.authed(a.handleAppend))
	mux.HandleFunc("DELETE /api/v1/me/library/uploads/{uploadId}", a.authed(a.handleAbort))
	mux.HandleFunc("DELETE /api/v1/me/library/items/{itemId}", a.authed(a.handleDeleteItem))
}

func (a *privateAPI) handleSpace(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	sp, err := a.svc.SpaceOf(r.Context(), p)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, sp)
}

func uploadHeaders(w http.ResponseWriter, st privatespace.UploadState) {
	h := w.Header()
	h.Set("Upload-Offset", strconv.FormatInt(st.Offset, 10))
	h.Set("Upload-Length", strconv.FormatInt(st.SizeBytes, 10))
	h.Set("Cache-Control", "no-store")
}

func (a *privateAPI) handleCreate(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		Filename  string `json:"filename"`
		SizeBytes int64  `json:"size_bytes"`
		MediaType string `json:"media_type"` // the bytes decide, not this
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	st, err := a.svc.Create(r.Context(), p, in.Filename, in.SizeBytes)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	uploadHeaders(w, st)
	w.Header().Set("Location", "/api/v1/me/library/uploads/"+st.ID)
	writeJSON(w, http.StatusCreated, st)
}

func (a *privateAPI) handleOffset(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	upload, ok := pathID(w, r, "uploadId", id.Upload)
	if !ok {
		return
	}
	st, err := a.svc.Offset(r.Context(), p, upload)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	uploadHeaders(w, st)
	w.WriteHeader(http.StatusNoContent)
}

// idleBody extends the read deadline before each read: the server's limit on
// reading a request is made for small ones.
type idleBody struct {
	io.Reader
	rc *http.ResponseController
}

func (b idleBody) Read(p []byte) (int, error) {
	_ = b.rc.SetReadDeadline(time.Now().Add(uploadIdle))
	return b.Reader.Read(p)
}

// heardBody keeps why the client stopped being heard: a phone out of reach of
// the Wi-Fi is no fault of the server.
type heardBody struct {
	idleBody
	lost error
}

func (b *heardBody) Read(p []byte) (int, error) {
	n, err := b.idleBody.Read(p)
	if err != nil && err != io.EOF {
		b.lost = err
	}
	return n, err
}

func (a *privateAPI) handleAppend(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	upload, ok := pathID(w, r, "uploadId", id.Upload)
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
	body := &heardBody{idleBody: idleBody{Reader: r.Body, rc: http.NewResponseController(w)}}
	st, done, err := a.svc.Append(r.Context(), p, upload, offset, body)
	if err != nil {
		uploadHeaders(w, st)
		if body.lost != nil && errors.Is(err, body.lost) {
			// What arrived is kept and it resumes: nothing for the admin to look at.
			writeProblem(w, r, apierror.New(http.StatusRequestTimeout, apierror.CodeUnavailable, "The upload stopped before its end; it resumes from Upload-Offset"))
			return
		}
		a.writeError(w, r, err)
		return
	}
	uploadHeaders(w, st)
	if done {
		w.Header().Set("Upload-Complete", "1")
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *privateAPI) handleAbort(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	upload, ok := pathID(w, r, "uploadId", id.Upload)
	if !ok {
		return
	}
	if err := a.svc.Abort(r.Context(), p, upload); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *privateAPI) handleDeleteItem(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	item, ok := pathID(w, r, "itemId", id.Item)
	if !ok {
		return
	}
	if err := a.svc.DeleteItem(r.Context(), p, item, r.Header.Get("X-Confirm-Delete")); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
