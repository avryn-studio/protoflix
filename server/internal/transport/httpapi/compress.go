package httpapi

import (
	"bufio"
	"compress/gzip"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
)

// Compression (audit V1, 13.4): the web's files and the catalogue's lists went
// out raw, 692 kB for a first load that gzip makes 214 kB, and the JSON of a
// grid several times its compressed size, on a phone's 4G as on the TV's Wi-Fi.
//
// Only what carries no secret is compressed: a compressed answer whose size
// moves with a secret beside text the client chose can give the secret away
// (BREACH). So the web's static files, and the JSON of a GET on the listings
// below, which hold neither token nor key; never a playback, an account or a
// sign-in answer.

// compressedPrefixes are the API listings compressed.
var compressedPrefixes = []string{
	"/api/v1/items", "/api/v1/music/", "/api/v1/libraries", "/api/v1/search", "/api/v1/people",
	"/api/v1/collections", "/api/v1/me/continue", "/api/v1/me/history", "/api/v1/me/list",
}

// compressible says whether a request's answer may be compressed.
func compressible(r *http.Request) bool {
	if r.Method != http.MethodGet || !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") || r.Header.Get("Range") != "" {
		return false
	}
	p := r.URL.Path
	if strings.HasPrefix(p, "/assets/") || p == "/" || !strings.HasPrefix(p, "/api/") && !strings.Contains(path0(p), ".") {
		return true // the web: its files and its pages
	}
	if strings.Contains(p, "/youtube") { // a sign-in code to YouTube can be there
		return false
	}
	if strings.Contains(p, "/artwork") || strings.Contains(p, "/previews/") || strings.Contains(p, "/file") || strings.HasSuffix(p, "/cover") {
		return false // images and files are compressed already
	}
	for _, x := range compressedPrefixes {
		if strings.HasPrefix(p, x) {
			return true
		}
	}
	return false
}

// path0 is the last element of a path.
func path0(p string) string { return p[strings.LastIndexByte(p, '/')+1:] }

// compressedTypes are the types worth compressing.
func compressedType(ct string) bool {
	ct, _, _ = strings.Cut(ct, ";")
	switch strings.TrimSpace(ct) {
	case "application/json", "application/problem+json", "text/html", "text/css", "text/javascript", "application/javascript",
		"image/svg+xml", "application/manifest+json", "text/plain":
		return true
	}
	return false
}

var gzipWriters = sync.Pool{New: func() any { w, _ := gzip.NewWriterLevel(nil, gzip.DefaultCompression); return w }}

// withCompression compresses what compressible allows, when the answer's type is worth it.
func withCompression(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !compressible(r) {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Add("Vary", "Accept-Encoding")
		cw := &compressWriter{ResponseWriter: w}
		defer cw.close()
		next.ServeHTTP(cw, r)
	})
}

type compressWriter struct {
	http.ResponseWriter
	gz      *gzip.Writer
	decided bool
}

func (c *compressWriter) decide(status int) {
	if c.decided {
		return
	}
	c.decided = true
	h := c.Header()
	// Not for an empty, partial, already encoded or cookie-setting answer, nor a small one.
	if status < 200 || status == http.StatusNoContent || status == http.StatusNotModified || status == http.StatusPartialContent ||
		h.Get("Content-Encoding") != "" || h.Get("Set-Cookie") != "" || !compressedType(h.Get("Content-Type")) {
		return
	}
	if n := h.Get("Content-Length"); n != "" && len(n) < 4 { // under 1,000 bytes
		return
	}
	h.Del("Content-Length")
	h.Set("Content-Encoding", "gzip")
	c.gz = gzipWriters.Get().(*gzip.Writer)
	c.gz.Reset(c.ResponseWriter)
}

func (c *compressWriter) WriteHeader(status int) {
	c.decide(status)
	c.ResponseWriter.WriteHeader(status)
}

func (c *compressWriter) Write(b []byte) (int, error) {
	if !c.decided {
		if c.Header().Get("Content-Type") == "" {
			c.Header().Set("Content-Type", http.DetectContentType(b))
		}
		c.WriteHeader(http.StatusOK)
	}
	if c.gz != nil {
		return c.gz.Write(b)
	}
	return c.ResponseWriter.Write(b)
}

func (c *compressWriter) close() {
	if c.gz != nil {
		_ = c.gz.Close()
		c.gz.Reset(nil)
		gzipWriters.Put(c.gz)
		c.gz = nil
	}
}

// Flush passes on what was written: compressed so far, then the client's buffer.
func (c *compressWriter) Flush() {
	if c.gz != nil {
		_ = c.gz.Flush()
	}
	if f, ok := c.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap lets http.ResponseController reach the connection.
func (c *compressWriter) Unwrap() http.ResponseWriter { return c.ResponseWriter }

// Hijack is refused once compressing: nothing here upgrades a listing.
func (c *compressWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if h, ok := c.ResponseWriter.(http.Hijacker); ok && c.gz == nil {
		return h.Hijack()
	}
	return nil, nil, errors.New("httpapi: no hijacking a compressed answer")
}
