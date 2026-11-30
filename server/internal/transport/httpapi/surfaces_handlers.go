package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/apierror"
	"protoflix/server/internal/surfaces"
)

// surfacesAPI serves the module surfaces (ADR 0030): the list a client reads
// at start, a surface's data, its actions, a module's images, and the
// administrator's choices.
type surfacesAPI struct {
	*authAPI
	reg *surfaces.Registry

	langs sync.Map // account → lang: their language, read once a minute
}

type lang struct {
	value string
	at    time.Time
}

// maxActionBody holds a file of surfaces.MaxFileBytes, in base64, and the rest.
const maxActionBody = 3 << 20

func (a *surfacesAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/surfaces", a.authed(a.handleList))
	mux.HandleFunc("GET /api/v1/surfaces/{moduleId}/{surface}", a.authed(a.handleRead))
	mux.HandleFunc("GET /api/v1/surfaces/{moduleId}/{surface}/live", a.authed(a.handleLive))
	mux.HandleFunc("POST /api/v1/surfaces/{moduleId}/{surface}/actions/{action}", a.authed(a.handleAction))
	mux.HandleFunc("GET /api/v1/surface-assets/{moduleId}/{asset}", a.authed(a.handleAsset))
	mux.HandleFunc("GET /api/v1/admin/surfaces", a.authed(a.adminOnly(a.handleAdminList)))
	mux.HandleFunc("PATCH /api/v1/admin/surfaces/{moduleId}/{surface}", a.authed(a.adminOnly(a.handleChoose)))
}

func (a *surfacesAPI) adminOnly(h func(http.ResponseWriter, *http.Request, identity.Principal)) func(http.ResponseWriter, *http.Request, identity.Principal) {
	return func(w http.ResponseWriter, r *http.Request, p identity.Principal) {
		if !p.IsAdmin() {
			writeProblem(w, r, apierror.New(http.StatusForbidden, apierror.CodeForbidden, "administrators only"))
			return
		}
		h(w, r, p)
	}
}

// client reads ?client= and ?blocks=.
func client(w http.ResponseWriter, r *http.Request) (string, int, bool) {
	q := r.URL.Query()
	c := q.Get("client")
	if !surfaces.IsClient(c) {
		writeProblem(w, r, badRequest(`client: "tv", "web" or "mobile"`))
		return "", 0, false
	}
	blocks := 1
	if v := q.Get("blocks"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			writeProblem(w, r, badRequest("blocks: a version from 1"))
			return "", 0, false
		}
		blocks = n
	}
	return c, blocks, true
}

// locale is the language a surface speaks to p: theirs, else the server's,
// else what the client asks for, else French.
func (a *surfacesAPI) locale(r *http.Request, p identity.Principal) string {
	if v, ok := a.langs.Load(p.AccountID); ok && time.Since(v.(lang).at) < time.Minute {
		return v.(lang).value
	}
	l := ""
	if acc, _, _, err := a.authAPI.svc.Me(r.Context(), p); err == nil {
		l = acc.Locale
	}
	if l == "" {
		l, _ = a.authAPI.svc.DefaultLocale(r.Context())
	}
	if l == "" {
		l = r.Header.Get("Accept-Language")
		if i := strings.IndexAny(l, ",;"); i >= 0 {
			l = l[:i]
		}
		l = strings.TrimSpace(l)
	}
	if l == "" || len(l) > 16 {
		l = "fr"
	}
	a.langs.Store(p.AccountID, lang{l, time.Now()})
	return l
}

// readContext reads p.*, item_id and position_ms.
func readContext(w http.ResponseWriter, r *http.Request) (map[string]string, surfaces.Context, bool) {
	q := r.URL.Query()
	params := map[string]string{}
	for k, v := range q {
		if name, isParam := strings.CutPrefix(k, "p."); isParam && len(v) > 0 {
			params[name] = v[0]
		}
	}
	ctxt := surfaces.Context{ItemID: q.Get("item_id")}
	if v := q.Get("position_ms"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			writeProblem(w, r, badRequest("position_ms: a whole number of milliseconds"))
			return nil, ctxt, false
		}
		ctxt.PositionMS = n
	}
	return params, ctxt, true
}

func (a *surfacesAPI) handleLive(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	c, blocks, ok := client(w, r)
	if !ok {
		return
	}
	params, ctxt, ok := readContext(w, r)
	if !ok {
		return
	}
	live, etag, err := a.reg.Live(r.Context(), p, c, blocks, r.PathValue("moduleId"), r.PathValue("surface"), params, ctxt, a.locale(r, p))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	h := w.Header()
	h.Set("ETag", etag)
	h.Set("Cache-Control", "private, no-cache")
	if match := r.Header.Get("If-None-Match"); match != "" && match == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	writeJSON(w, http.StatusOK, live)
}

func (a *surfacesAPI) handleList(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	c, blocks, ok := client(w, r)
	if !ok {
		return
	}
	list, err := a.reg.List(r.Context(), p, c, blocks, a.locale(r, p))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"surfaces": list})
}

func (a *surfacesAPI) handleRead(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	c, blocks, ok := client(w, r)
	if !ok {
		return
	}
	params, ctxt, ok := readContext(w, r)
	if !ok {
		return
	}
	page, etag, err := a.reg.Read(r.Context(), p, c, blocks, r.PathValue("moduleId"), r.PathValue("surface"), params, ctxt, a.locale(r, p))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	h := w.Header()
	h.Set("ETag", etag)
	h.Set("Cache-Control", "private, no-cache")
	if match := r.Header.Get("If-None-Match"); match != "" && match == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (a *surfacesAPI) handleAction(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	c, blocks, ok := client(w, r)
	if !ok {
		return
	}
	var in struct {
		Params  map[string]string `json:"params"`
		Values  map[string]any    `json:"values"`
		Context surfaces.Context  `json:"context"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxActionBody))
	if err := dec.Decode(&in); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			writeProblem(w, r, apierror.New(http.StatusRequestEntityTooLarge, "payload_too_large", "at most 3 MiB, a file included"))
			return
		}
		writeProblem(w, r, badRequest("the body is not valid JSON"))
		return
	}
	res, err := a.reg.Act(r.Context(), p, c, blocks, r.PathValue("moduleId"), r.PathValue("surface"), r.PathValue("action"),
		in.Params, in.Values, in.Context, a.locale(r, p))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (a *surfacesAPI) handleAsset(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	body, ct, err := a.reg.Asset(r.Context(), p, r.PathValue("moduleId"), r.PathValue("asset"))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	switch ct { // only pictures, whatever the module says: checked on the bytes
	case "image/png", "image/jpeg", "image/webp":
	default:
		writeProblem(w, r, notFoundProblem())
		return
	}
	if got := http.DetectContentType(body); got != ct {
		writeProblem(w, r, notFoundProblem())
		return
	}
	h := w.Header()
	h.Set("Content-Type", ct)
	h.Set("Cache-Control", "private, max-age=3600")
	h.Set("Content-Security-Policy", "default-src 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(body)
}

func (a *surfacesAPI) handleAdminList(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	list, err := a.reg.Admin(r.Context(), r.URL.Query().Get("module"), a.locale(r, p))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (a *surfacesAPI) handleChoose(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in map[string]json.RawMessage
	if !decodeJSON(w, r, &in) {
		return
	}
	var c string
	if json.Unmarshal(in["client"], &c) != nil || !surfaces.IsClient(c) {
		writeProblem(w, r, badRequest(`client: "tv", "web" or "mobile"`))
		return
	}
	for k := range in {
		if k != "client" && k != "enabled" && k != "audience" {
			writeProblem(w, r, badRequest("unknown field "+strconv.Quote(k)))
			return
		}
	}
	var enabled *bool
	rawEnabled, setEnabled := in["enabled"]
	if setEnabled && json.Unmarshal(rawEnabled, &enabled) != nil {
		writeProblem(w, r, badRequest("enabled: a boolean or null"))
		return
	}
	var audience *string
	rawAudience, setAudience := in["audience"]
	if setAudience && json.Unmarshal(rawAudience, &audience) != nil {
		writeProblem(w, r, badRequest("audience: a string or null"))
		return
	}
	who := p.AccountID
	v, err := a.reg.Choose(r.Context(), r.PathValue("moduleId"), r.PathValue("surface"), c, setEnabled, enabled, setAudience, audience, &who, a.locale(r, p))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	_ = a.authAPI.svc.RecordAdminAction(r.Context(), p, "surface.chosen", "module", map[string]any{
		"module": r.PathValue("moduleId"), "surface": r.PathValue("surface"), "client": c})
	writeJSON(w, http.StatusOK, v)
}
