// Package frame gives the pages books are shown in (ADR 0073).
//
// A book is HTML written by a stranger, or a PDF. It is shown inside one of these pages,
// which the browser treats as another site: the sandbox of the policy gives it an origin
// of its own, so nothing there reads the session, the interface around it or its
// storage. The policy also closes the network: no address loads, not even this server's.
// The interface fetches the chapters itself and hands them over in messages. Only the
// script of the page runs, known by its hash.
package frame

import (
	"crypto/sha256"
	_ "embed" // the pages' own files
	"encoding/base64"
	"strings"
)

//go:embed epub.js
var epubJS string

//go:embed epub.css
var epubCSS string

//go:embed pdf.js
var pdfJS string

//go:embed pdf.css
var pdfCSS string

// Page and the policy it must be served with.
type Page struct {
	HTML string
	CSP  string
}

func page(script, style, body, scripts, more string) Page {
	sum := sha256.Sum256([]byte(script))
	return Page{
		HTML: "<!doctype html><html><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width, initial-scale=1\"><title>ProtoFlix</title><style>" +
			style + "</style></head><body>" + body + "<script>" + script + "</script></body></html>",
		CSP: "sandbox allow-scripts; default-src 'none'; script-src 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'" + scripts +
			"; style-src 'unsafe-inline'; img-src blob:; font-src blob:; " + more + "base-uri 'none'; form-action 'none'; frame-ancestors 'self'",
	}
}

// EPUB is the page of a chapter.
var EPUB = page(strings.ReplaceAll(epubJS, "\r\n", "\n"), epubCSS, `<div id="pf-view"><div id="pf"></div></div><button id="pf-next" type="button" hidden></button><div id="pf-ruler" aria-hidden="true" hidden></div>`, "", "")

// PDF is the page of a PDF. The library that draws it comes in a message too: it runs
// from blobs, in this closed page, with neither network nor session.
var PDF = page(strings.ReplaceAll(pdfJS, "\r\n", "\n"), pdfCSS, `<div id="pf-view"></div>`, " blob: 'wasm-unsafe-eval'", "worker-src blob:; ")
