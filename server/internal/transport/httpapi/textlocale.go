package httpapi

import (
	"net/http"
	"strings"

	"protoflix/server/internal/identity"
)

// textLocale is the language the server's own words take for p (conventions:
// displayable text follows the account): theirs, else the server's default,
// else what the client asks for, else French, the reference.
func (a *authAPI) textLocale(r *http.Request, p identity.Principal) string {
	l := ""
	if acc, _, _, err := a.svc.Me(r.Context(), p); err == nil {
		l = acc.Locale
	}
	if l == "" {
		l, _ = a.svc.DefaultLocale(r.Context())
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
	return l
}
