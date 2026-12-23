package httpapi

import (
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// withWeb serves the built web interface from dir, so that a server needs no
// second program for it. A path that is no file gets index.html: the
// interface routes in the browser. What belongs to the server (/api/, health)
// is never answered with a page: its 404 stays structured.
// webCSP allows what the client uses: its own files, images from the server,
// the covers YouTube Music gives (its image hosts only), video from blobs
// (HLS), the trailer player, loaded only after the viewer agrees, and the page books are
// shown in, which its own policy closes (internal/books/frame).
// Programme guide images come through the server (livetv Image): any other
// https image is refused (audit V1, 8.5).
const webCSP = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data: blob: " + ytImageHosts + "; media-src 'self' blob:; worker-src 'self' blob:; " +
	"frame-src 'self' https://www.youtube-nocookie.com; object-src 'none'; base-uri 'self'; " +
	"form-action 'self'; frame-ancestors 'none'"

// ytImageHosts are the hosts of YouTube Music's covers and thumbnails, as the
// module's network guard knows them (downloads/ytmusicwire imageHosts).
const ytImageHosts = "https://i.ytimg.com https://*.ytimg.com https://*.ggpht.com https://*.googleusercontent.com"

func withWeb(dir string, api http.Handler) http.Handler {
	files := http.FileServer(http.Dir(dir))
	index := filepath.Join(dir, "index.html")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := path.Clean("/" + r.URL.Path)
		if (r.Method != http.MethodGet && r.Method != http.MethodHead) || strings.HasPrefix(p, "/api/") || p == "/api" || p == "/livez" || p == "/readyz" {
			api.ServeHTTP(w, r)
			return
		}
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Content-Security-Policy", webCSP)
		// A source map is never served, even if a build left one (ADR 0053).
		if strings.HasSuffix(p, ".map") {
			http.NotFound(w, r)
			return
		}
		if p != "/" {
			if st, err := os.Stat(filepath.Join(dir, filepath.FromSlash(p))); err == nil && !st.IsDir() {
				if strings.HasPrefix(p, "/assets/") { // names carry a content hash
					h.Set("Cache-Control", "public, max-age=31536000, immutable")
				} else {
					h.Set("Cache-Control", "no-cache")
				}
				files.ServeHTTP(w, r)
				return
			}
			if path.Ext(p) != "" { // a missing file is not a page
				http.NotFound(w, r)
				return
			}
		}
		h.Set("Cache-Control", "no-cache")
		h.Set("Content-Type", "text/html; charset=utf-8")
		http.ServeFile(w, r, index)
	})
}
