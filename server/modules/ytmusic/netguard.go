package main

// What the module may reach: YouTube and Google, over https (audit V1, zone
// 4). The server holds the module to the hosts of its manifest, refuses this
// machine and the local network once a name is resolved, and judges each
// redirect (net.fetch): the module has no socket. These checks stay on this
// side as a second line, and to fail early, with a clear error, on an address
// taken from YouTube's answers.

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
)

var errForeign = errors.New("adresse refusée : ni YouTube ni Google")

// allowedHosts are the domains the module calls, and their subdomains.
var allowedHosts = []string{
	"youtube.com", "googlevideo.com", "ytimg.com", "ggpht.com",
	"googleusercontent.com", "google.com", "googleapis.com",
}

// allowedURL says whether the module may fetch u.
func allowedURL(u *url.URL) bool {
	if u == nil || u.Scheme != "https" || u.User != nil {
		return false
	}
	if p := u.Port(); p != "" && p != "443" {
		return false
	}
	h := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	for _, d := range allowedHosts {
		if h == d || strings.HasSuffix(h, "."+d) {
			return true
		}
	}
	return false
}

// checkURL parses and judges an address taken from YouTube's answers.
func checkURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || !allowedURL(u) {
		return errForeign
	}
	return nil
}

// checkRedirect follows only to YouTube and Google, over https.
func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("trop de redirections")
	}
	if !allowedURL(req.URL) {
		return errForeign
	}
	return nil
}

// quiet takes the query off the address an HTTP error names: those of the
// sound carry this server's public address and YouTube's signatures, and
// errors reach the module's log and the failure shown to the user.
func quiet(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		if i := strings.IndexByte(ue.URL, '?'); i >= 0 {
			ue.URL = ue.URL[:i]
		}
	}
	return err
}
