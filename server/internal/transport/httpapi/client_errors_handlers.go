package httpapi

import (
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/apierror"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/logging"
)

// clientErrorsAPI takes the errors the apps (web, TV, phone) saw on their
// side, so the admin finds them with the server's (ADR 0053 § 5): in the
// journal and the recent errors, under the component app.web, app.tv or
// app.mobile. They stay on the server like its own lines; a report built
// from one carries only its kind and level, never its text.
type clientErrorsAPI struct {
	*authAPI

	mu   sync.Mutex
	seen map[string][]time.Time // by session: 30 a minute at most
	// kinds: the different errors an account reported this hour. Each makes a group in the recent
	// errors, which keep 200: past a few, an account would push the server's own out (audit V1, 7.3).
	kinds map[id.ID]map[string]time.Time
}

// clientKindsPerHour bounds the different errors one account reports in an hour.
const clientKindsPerHour = 20

// allowKind says whether this account may report one more kind of error now.
func (a *clientErrorsAPI) allowKind(account id.ID, kind string, now time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.kinds == nil || len(a.kinds) > 10_000 {
		a.kinds = map[id.ID]map[string]time.Time{}
	}
	ks := a.kinds[account]
	if ks == nil {
		ks = map[string]time.Time{}
		a.kinds[account] = ks
	}
	for k, at := range ks {
		if now.Sub(at) >= time.Hour {
			delete(ks, k)
		}
	}
	if _, ok := ks[kind]; ok {
		return true
	}
	if len(ks) >= clientKindsPerHour {
		return false
	}
	ks[kind] = now
	return true
}

func (a *clientErrorsAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/me/client-errors", a.authed(a.handleReport))
}

var (
	clientNames = map[string]bool{"web": true, "tv": true, "mobile": true}
	// kindRe: an exception's type or an error's name: one word, dots allowed.
	kindRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.$]{0,80}$`)
	// whereRe: a screen or a route pattern, not an address with its values.
	whereRe = regexp.MustCompile(`^[A-Za-z0-9_./:{}\- ]{0,120}$`)
	// frameRe: where the app's code failed, a place in its own code: a
	// built web script ("assets/index-abc.js:1:2345", mapped back with its
	// source map) or a Kotlin or Java file ("PlayerScreen.kt:812").
	frameRe = regexp.MustCompile(`^(assets/[A-Za-z0-9._-]{1,100}\.js:[0-9]{1,7}|[A-Za-z0-9_$]{1,80}\.(kt|java)):([0-9]{1,7})$`)
)

const (
	clientErrorsPerMinute = 30
	maxClientMessage      = 500
	maxClientStack        = 8 << 10
)

func (a *clientErrorsAPI) allow(session string, now time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.seen == nil {
		a.seen = map[string][]time.Time{}
	}
	recent := a.seen[session][:0]
	for _, t := range a.seen[session] {
		if now.Sub(t) < time.Minute {
			recent = append(recent, t)
		}
	}
	if len(recent) >= clientErrorsPerMinute {
		a.seen[session] = recent
		return false
	}
	a.seen[session] = append(recent, now)
	if len(a.seen) > 10_000 { // a forgotten map is not a leak
		a.seen = map[string][]time.Time{session: a.seen[session]}
	}
	return true
}

func (a *clientErrorsAPI) handleReport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		Client  string `json:"client"`
		Version string `json:"version"`
		Kind    string `json:"kind"`
		Message string `json:"message"`
		Where   string `json:"where"`
		Stack   string `json:"stack"`
		Frame   string `json:"frame"`
		// Fatal: the app stopped (a crash, a page that could not draw), else a
		// problem it got past.
		Fatal bool `json:"fatal"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	switch {
	case !clientNames[in.Client]:
		writeProblem(w, r, badRequest("client must be web, tv or mobile"))
		return
	case !kindRe.MatchString(in.Kind):
		writeProblem(w, r, badRequest("kind: a type name"))
		return
	case !whereRe.MatchString(in.Where):
		writeProblem(w, r, badRequest("where: a screen or a route pattern"))
		return
	case in.Frame != "" && !frameRe.MatchString(in.Frame):
		writeProblem(w, r, badRequest("frame: a place in the app's code (file:line)"))
		return
	case len(in.Version) > 40:
		writeProblem(w, r, badRequest("version too long"))
		return
	}
	if !a.allow(id.Encode(id.Session, p.SessionID), time.Now()) || !a.allowKind(p.AccountID, in.Kind+"|"+in.Where+"|"+in.Frame, time.Now()) {
		writeProblem(w, r, apierror.New(http.StatusTooManyRequests, "rate_limited", "Too many errors reported"))
		return
	}
	level := slog.LevelWarn
	if in.Fatal {
		level = slog.LevelError
	}
	// The message names the kind: the recent errors group the same failure
	// of an app; the place in the app plays the source's part.
	attrs := []slog.Attr{
		slog.String(logging.KeyComponent, "app."+in.Client),
		slog.String("client_version", in.Version),
		slog.String("message", cutText(hideSecrets(in.Message), maxClientMessage)),
	}
	if in.Stack != "" {
		attrs = append(attrs, slog.String("stack", cutText(hideSecrets(in.Stack), maxClientStack)))
	}
	// The place in the app plays the source's part: the screen, then the file
	// and line of its code when the app gave them ("/titre/{x} (assets/index.js:1:2345)").
	file, line := "app/"+in.Client, 0
	if m := frameRe.FindStringSubmatch(in.Frame); m != nil {
		file, line = m[1], atoiSmall(m[3])
	}
	if in.Where != "" || in.Frame != "" {
		where := in.Where
		if where == "" {
			where = "app"
		}
		attrs = append(attrs, slog.Group(logging.KeySource, slog.String("function", where), slog.String("file", file), slog.Int("line", line)))
	}
	a.log.LogAttrs(r.Context(), level, "app error: "+in.Kind, attrs...)
	w.WriteHeader(http.StatusNoContent)
}

// cutText bounds a text from a client and keeps it valid UTF-8. Both log
// formats quote it: a client cannot forge a line of its own.
// clientSecretRe finds what an app's error may quote of an address or a header: a playback token in
// a media path (OkHttp names the URL it failed on), a token or code in a query, a bearer header.
var clientSecretRe = regexp.MustCompile(`(/media/s/|/files/android-tv/|/files/offline/[A-Za-z0-9_-]+/)[A-Za-z0-9_-]+|([?&](?:token|code|key)=)[^&\s"']+|((?i:bearer)\s+)[A-Za-z0-9._~+/=-]+`)

// hideSecrets masks them before the text reaches the logs, where a playback token would still open
// the file for hours (audit V1, 1.12).
func hideSecrets(s string) string {
	return clientSecretRe.ReplaceAllString(s, "$1$2$3…")
}

func cutText(s string, n int) string {
	if len(s) > n {
		s = s[:n]
	}
	return strings.ToValidUTF8(s, "")
}

// atoiSmall reads the digits the frame's pattern already checked.
func atoiSmall(s string) int {
	n := 0
	for _, c := range s {
		n = n*10 + int(c-'0')
	}
	return n
}
