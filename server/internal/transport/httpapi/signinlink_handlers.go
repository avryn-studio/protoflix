package httpapi

import (
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// The routes of signing a phone in by a QR code the web shows.
func (a *authAPI) registerSignInLinks(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/me/sign-in-links", a.authed(a.handleCreateSignInLink))
	mux.HandleFunc("GET /api/v1/me/sign-in-links/{linkId}", a.authed(a.handleSignInLinkState))
	mux.HandleFunc("POST /api/v1/auth/sign-in-links/redeem", a.handleRedeemSignInLink)
}

func (a *authAPI) handleCreateSignInLink(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	l, err := a.svc.CreateSignInLink(r.Context(), p)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"id":         id.Encode(id.SignInLink, l.ID),
		"token":      l.Token,
		"expires_at": l.ExpiresAt.Format(time.RFC3339),
		"lan_urls":   lanURLs(r),
	})
}

func (a *authAPI) handleSignInLinkState(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	linkID, err := id.Decode(id.SignInLink, r.PathValue("linkId"))
	if err != nil {
		a.writeError(w, r, identity.ErrNotFound)
		return
	}
	st, err := a.svc.SignInLinkState(r.Context(), p, linkID)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	out := map[string]any{"state": st.State, "expires_at": st.ExpiresAt.Format(time.RFC3339)}
	if st.DeviceName != "" {
		out["device_name"] = st.DeviceName
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *authAPI) handleRedeemSignInLink(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token  string     `json:"token"`
		Device deviceJSON `json:"device"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	g, err := a.svc.RedeemSignInLink(r.Context(), in.Token, in.Device.info(), a.deviceSecret(r), a.meta(r))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	// Only a phone scans: its session is always a token, never a cookie.
	a.respondSession(w, r, http.StatusCreated, g, "token")
}

// lanURLs gives the server's addresses on the home network, at the port the request came in on, for a
// web opened on the server itself: "localhost" in a QR code would send the phone to itself. Empty when
// the request did not reach the server directly on an address it can tell.
func lanURLs(r *http.Request) []string {
	out := []string{}
	local, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
	if !ok {
		return out
	}
	ap, err := netip.ParseAddrPort(local.String())
	if err != nil {
		return out
	}
	port := strconv.Itoa(int(ap.Port()))
	ifaces, err := net.Interfaces()
	if err != nil {
		return out
	}
	for _, ifi := range ifaces {
		if ifi.Flags&net.FlagUp == 0 || ifi.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := ifi.Addrs()
		if err != nil {
			continue
		}
		for _, ad := range addrs {
			n, ok := ad.(*net.IPNet)
			if !ok {
				continue
			}
			ip, ok := netip.AddrFromSlice(n.IP)
			if ip = ip.Unmap(); ok && ip.Is4() && ip.IsPrivate() {
				out = append(out, "http://"+net.JoinHostPort(ip.String(), port))
			}
		}
	}
	return out
}
