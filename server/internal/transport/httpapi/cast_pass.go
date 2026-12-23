package httpapi

import (
	"context"
	"net/http"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/remote"
)

// headerCastPass carries, from a TV, the pass of the title it plays as another person (ADR 0044).
// Only the routes registered with lent read it: everywhere else the TV stays its own account.
const headerCastPass = "X-Cast-Pass"

type lentKey struct{}

// lent is authed for what a player needs: shown a pass, the request is made as the person who sent
// the title, for that work alone. itemOf gives the item the address names, nil when it names none
// (the handler then checks the one of the body, lentItem).
func (a *authAPI) lent(itemOf func(*http.Request, identity.Principal) (id.ID, error), h func(http.ResponseWriter, *http.Request, identity.Principal)) http.HandlerFunc {
	return a.authed(func(w http.ResponseWriter, r *http.Request, p identity.Principal) {
		pass := r.Header.Get(headerCastPass)
		if pass == "" {
			h(w, r, p)
			return
		}
		if a.casts == nil {
			a.writeError(w, r, remote.ErrPassOver)
			return
		}
		l, err := a.casts.OpenPass(r.Context(), p, pass)
		if err != nil {
			a.writeError(w, r, err)
			return
		}
		ctx := context.WithValue(withPrincipalLog(r.Context(), l.As), principalKey{}, l.As)
		r = r.WithContext(context.WithValue(ctx, lentKey{}, l))
		if itemOf != nil {
			item, err := itemOf(r, l.As)
			if err != nil {
				a.writeError(w, r, err)
				return
			}
			if !a.lentItem(w, r, item) {
				return
			}
		}
		h(w, r, l.As)
	})
}

// lentItem answers 404 and false when the request shows a pass that does not open item.
func (a *authAPI) lentItem(w http.ResponseWriter, r *http.Request, item id.ID) bool {
	l, ok := r.Context().Value(lentKey{}).(remote.Lent)
	if !ok {
		return true
	}
	covered, err := a.casts.Covers(r.Context(), l, item)
	if err == nil && !covered {
		err = catalog.ErrNotFound
	}
	if err != nil {
		a.writeError(w, r, err)
		return false
	}
	return true
}

func pathItem(r *http.Request, _ identity.Principal) (id.ID, error) {
	v, err := id.Decode(id.Item, r.PathValue("itemId"))
	if err != nil {
		return id.ID{}, catalog.ErrNotFound
	}
	return v, nil
}
