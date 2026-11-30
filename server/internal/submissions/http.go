package submissions

import (
	"io"
	"net/http"
	"strings"

	"protoflix/server/internal/blueprint/review"
	"protoflix/server/internal/club"
)

// Routes adds the authors' routes, under /api/account/submissions, and the
// reviewers' API, under /api/review/submissions, to the site's handler. The
// reviewers' API is the one pfrepo community calls with a personal token; the
// management pages call it with a session.
func (s *Service) Routes(h *club.Handler) {
	a := &api{s: s, h: h}
	h.Handle("GET /api/account/submissions", h.Member(a.mine))
	h.Handle("POST /api/account/submissions", h.Member(a.submit))
	h.Handle("GET /api/account/submissions/{id}", h.Member(a.one))
	h.Handle("POST /api/account/submissions/{id}/messages", h.Member(a.say))
	h.Handle("GET /api/review/submissions", h.Staff(club.PermReview, a.list))
	h.Handle("GET /api/review/submissions/{id}", h.Staff(club.PermReview, a.get))
	h.Handle("GET /api/review/submissions/{id}/file", h.Staff(club.PermReview, a.file))
	// The decision checks submissions.publish itself, for "published".
	h.Handle("POST /api/review/submissions/{id}/decision", h.Staff("", a.decide))
	h.Handle("POST /api/review/submissions/{id}/messages", h.Staff(club.PermReview, a.reviewerSay))
}

type api struct {
	s *Service
	h *club.Handler
}

// ----- authors -----

func (a *api) mine(w http.ResponseWriter, r *http.Request, who *club.Who) {
	list, err := a.s.Of(r.Context(), who.Account.ID)
	if err != nil {
		a.h.Fail(w, err)
		return
	}
	club.JSON(w, http.StatusOK, list)
}

func (a *api) submit(w http.ResponseWriter, r *http.Request, who *club.Who) {
	r.Body = http.MaxBytesReader(w, r.Body, MaxFile+1<<20)
	f, _, err := r.FormFile("file")
	if err != nil {
		a.h.Fail(w, refuse(400, "file", "Choisissez le fichier du module (.pfmod, %d Mio au plus).", MaxFile>>20))
		return
	}
	defer f.Close()
	sub, err := a.s.Submit(r.Context(), who, f)
	if err != nil {
		a.h.Fail(w, err)
		return
	}
	club.JSON(w, http.StatusCreated, sub)
}

func (a *api) one(w http.ResponseWriter, r *http.Request, who *club.Who) {
	sub, err := a.s.Get(r.Context(), r.PathValue("id"), who.Account.ID)
	if err != nil {
		a.h.Fail(w, err)
		return
	}
	club.JSON(w, http.StatusOK, sub)
}

func (a *api) say(w http.ResponseWriter, r *http.Request, who *club.Who) {
	var in struct{ Text string }
	if err := club.Decode(r, &in); err != nil {
		a.h.Fail(w, err)
		return
	}
	id := r.PathValue("id")
	if err := a.s.Say(r.Context(), id, who, "author", in.Text); err != nil {
		a.h.Fail(w, err)
		return
	}
	a.one(w, r, who)
}

// ----- reviewers -----

func (a *api) list(w http.ResponseWriter, r *http.Request, _ *club.Who) {
	list, err := a.s.List(r.Context(), r.URL.Query().Get("state"))
	if err != nil {
		a.h.Fail(w, err)
		return
	}
	club.JSON(w, http.StatusOK, map[string]any{"submissions": list})
}

func (a *api) get(w http.ResponseWriter, r *http.Request, _ *club.Who) {
	sub, err := a.s.Get(r.Context(), r.PathValue("id"), "")
	if err != nil {
		a.h.Fail(w, err)
		return
	}
	var sheet strings.Builder
	if sub.Report != nil {
		_ = review.Markdown(sub.Report, &sheet)
	}
	club.JSON(w, http.StatusOK, map[string]any{"submission": sub, "sheet": sheet.String(), "author": a.s.AuthorOf(r.Context(), sub.Author)})
}

func (a *api) file(w http.ResponseWriter, r *http.Request, _ *club.Who) {
	f, err := a.s.File(r.Context(), r.PathValue("id"))
	if err != nil {
		a.h.Fail(w, err)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+r.PathValue("id")+`.pfmod"`)
	_, _ = io.Copy(w, f)
}

func (a *api) decide(w http.ResponseWriter, r *http.Request, who *club.Who) {
	var in struct {
		Decision string `json:"decision"`
		Message  string `json:"message"`
	}
	if err := club.Decode(r, &in); err != nil {
		a.h.Fail(w, err)
		return
	}
	if err := a.s.Decide(r.Context(), who, r.PathValue("id"), in.Decision, in.Message); err != nil {
		a.h.Fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) reviewerSay(w http.ResponseWriter, r *http.Request, who *club.Who) {
	var in struct {
		Text string `json:"text"`
	}
	if err := club.Decode(r, &in); err != nil {
		a.h.Fail(w, err)
		return
	}
	if err := a.s.Say(r.Context(), r.PathValue("id"), who, "reviewer", in.Text); err != nil {
		a.h.Fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
