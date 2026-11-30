package engine

import (
	"bytes"
	"compress/gzip"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"net/url"
	"protoflix/server/internal/livetv/m3u"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"protoflix/server/internal/blueprint"
	"protoflix/server/internal/modules/protocol"
)

// maxResponse is the most of an answer a graph reads: the server allows more, but
// a graph holds what it reads as text.
const maxResponse = 4 << 20

// request runs an HTTP card. The address is built from what the graph wrote, and
// the holes are escaped: a value read elsewhere cannot change the host, the path's
// shape or the query's.
func (r *run) request(fr *frame, n *blueprint.CNode, set func(string, any)) error {
	req := n.Extra.(*blueprint.HTTPRequest)
	r.requests++
	if r.requests > r.lim.Requests {
		return budget("more than %d requests in one run", r.lim.Requests)
	}
	var base string
	if req.Host != "" {
		base = req.Scheme + "://" + req.Host
	} else {
		v, _ := r.e.setting(req.Setting)
		s, _ := v.(string)
		first := ""
		if f := strings.Fields(s); len(f) > 0 {
			first = f[0]
		}
		// One of the setting's addresses, chosen by the graph: never another.
		if req.Chosen && n.In("address") >= 0 {
			chosen, err := r.text(fr, n, "address")
			if err != nil {
				return err
			}
			if chosen != "" {
				if !slices.Contains(strings.Fields(s), chosen) {
					return fail(n, "this address is not one of setting %s", req.Setting)
				}
				first = chosen
			}
		}
		u, err := url.Parse(first)
		if first == "" || err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fail(n, "the setting %s holds no address", req.Setting)
		}
		base = first
		// A path joins the address without doubling its slash; a query
		// ("?t=search") keeps the address as the administrator wrote it.
		if len(req.Parts) > 0 && strings.HasPrefix(req.Parts[0].Literal, "/") {
			base = strings.TrimRight(first, "/")
		}
	}
	var sb strings.Builder
	sb.WriteString(base)
	for i, p := range req.Parts {
		if p.Placeholder == "" {
			sb.WriteString(p.Literal)
			continue
		}
		v, err := r.text(fr, n, p.Placeholder)
		if err != nil {
			return err
		}
		if p.Raw {
			// After the host written out, a raw tail starts with "/": it can
			// never change the machine reached.
			if strings.ContainsAny(v, " \t\r\n\\#") || strings.ContainsFunc(v, func(c rune) bool { return c < 0x20 || c == 0x7f }) ||
				(i == 0 && !strings.HasPrefix(v, "/")) || strings.HasPrefix(v, "//") {
				return fail(n, "this is not a path of the address")
			}
			sb.WriteString(v)
			continue
		}
		if p.Query {
			sb.WriteString(url.QueryEscape(v))
		} else {
			sb.WriteString(url.PathEscape(v))
		}
	}
	// A path written after an address that has its own query joins it; secret
	// parameters go after the rest, escaped.
	addr := sb.String()
	if i := strings.Index(addr, "?"); i >= 0 {
		if j := strings.Index(addr[i+1:], "?"); j >= 0 {
			addr = addr[:i+1+j] + "&" + addr[i+2+j:]
		}
	}
	for i, name := range req.SecretParams {
		v, err := r.arg(fr, n, fmt.Sprintf("param_%d", i+1))
		if err != nil {
			return err
		}
		s, _ := v.(blueprint.SecretValue)
		if val := s.Reveal(); val != "" {
			sep := "?"
			if strings.Contains(addr, "?") {
				sep = "&"
			}
			addr += sep + url.QueryEscape(name) + "=" + url.QueryEscape(val)
		}
	}
	headers := map[string][]string{}
	for i, name := range req.Headers {
		v, err := r.arg(fr, n, fmt.Sprintf("header_%d", i+1))
		if err != nil {
			return err
		}
		s, _ := v.(blueprint.SecretValue)
		if s.Reveal() != "" {
			headers[name] = append(headers[name], s.Reveal())
		}
	}
	var body []byte
	if n.In("body") >= 0 {
		v, err := r.arg(fr, n, "body")
		if err != nil {
			return err
		}
		if s, ok := v.(blueprint.SecretValue); ok {
			body = []byte(s.Reveal())
		}
	}
	resp, err := r.e.o.Host.Fetch(r.ctx, req.Method, addr, headers, body)
	if err != nil {
		if r.ctx.Err() != nil {
			return budget("out of time")
		}
		// The error never holds the address, which may hold a secret.
		return fail(n, "the request failed: %s", protocol.Text(err.Error()))
	}
	if len(resp.Body) > maxResponse {
		return fail(n, "an answer of more than %d bytes", maxResponse)
	}
	h := blueprint.Rec{}
	for k, vs := range resp.Headers {
		if len(vs) > 0 {
			h[strings.ToLower(k)] = vs[0]
		}
	}
	set("status", float64(resp.Status))
	set("ok", resp.Status >= 200 && resp.Status < 300)
	set("body", string(resp.Body))
	set("headers", h)
	return nil
}

// newDecoder reads XML in UTF-8, or in Latin-1 as many feeds still are. Entities
// are only the predefined ones and those of HTML: a document cannot define its own,
// so none can grow without bound.
func newDecoder(s string) *xml.Decoder {
	d := xml.NewDecoder(strings.NewReader(s))
	d.Strict = false
	d.Entity = xml.HTMLEntity
	d.CharsetReader = func(charset string, in io.Reader) (io.Reader, error) {
		switch strings.ToLower(charset) {
		case "utf-8", "us-ascii", "ascii":
			return in, nil
		case "iso-8859-1", "latin1", "iso-8859-15", "windows-1252":
			b, err := io.ReadAll(in)
			if err != nil {
				return nil, err
			}
			var out bytes.Buffer
			for _, c := range b {
				out.WriteRune(rune(c))
			}
			return &out, nil
		}
		return nil, fmt.Errorf("encoding %s is not read", charset)
	}
	return d
}

const (
	maxXMLDepth    = 64
	maxXMLElements = 50000
)

func xmlParse(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	s, err := r.text(fr, n, "text")
	if err != nil {
		return nil, err
	}
	d := newDecoder(s)
	count := 0
	var element func(start xml.StartElement, depth int) (any, error)
	element = func(start xml.StartElement, depth int) (any, error) {
		if depth > maxXMLDepth {
			return nil, fmt.Errorf("XML nested more than %d deep", maxXMLDepth)
		}
		node := map[string]any{}
		for _, a := range start.Attr {
			node["@"+a.Name.Local] = a.Value
		}
		var text strings.Builder
		for {
			tok, err := d.Token()
			if err != nil {
				return nil, fmt.Errorf("not XML: %v", err)
			}
			switch t := tok.(type) {
			case xml.StartElement:
				if count++; count > maxXMLElements {
					return nil, fmt.Errorf("more than %d XML elements", maxXMLElements)
				}
				child, err := element(t, depth+1)
				if err != nil {
					return nil, err
				}
				name := t.Name.Local
				switch prev := node[name].(type) {
				case nil:
					node[name] = child
				case []any:
					node[name] = append(prev, child)
				default:
					node[name] = []any{prev, child}
				}
			case xml.CharData:
				text.Write(t)
			case xml.EndElement:
				txt := strings.TrimSpace(text.String())
				if len(node) == 0 {
					return txt, nil
				}
				if txt != "" {
					node["#text"] = txt
				}
				return node, nil
			}
		}
	}
	for {
		tok, err := d.Token()
		if err != nil {
			return nil, fmt.Errorf("not XML: no element")
		}
		if start, ok := tok.(xml.StartElement); ok {
			v, err := element(start, 1)
			if err != nil {
				return nil, err
			}
			r.alloc += int64(len(s)) * 2
			return one(blueprint.JSONValue{V: map[string]any{start.Name.Local: v}})
		}
	}
}

// What rss.parse reads: RSS 2.0, RSS 1.0 (RDF) and Atom, by local names.
type feedDoc struct {
	Title   string     `xml:"title"`
	Channel feedChan   `xml:"channel"`
	Items   []feedItem `xml:"item"`  // RSS 1.0
	Entries []feedItem `xml:"entry"` // Atom
}

type feedChan struct {
	Title string     `xml:"title"`
	Items []feedItem `xml:"item"`
}

type feedLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
	Text string `xml:",chardata"`
}

type feedItem struct {
	Title       string     `xml:"title"`
	Links       []feedLink `xml:"link"`
	Description string     `xml:"description"`
	Summary     string     `xml:"summary"`
	Content     string     `xml:"content"`
	PubDate     string     `xml:"pubDate"`
	Date        string     `xml:"date"`
	Published   string     `xml:"published"`
	Updated     string     `xml:"updated"`
	GUID        string     `xml:"guid"`
	ID          string     `xml:"id"`
}

const maxFeedItems = 500

var (
	tagPattern   = regexp.MustCompile(`(?s)<[^>]*>`)
	spacePattern = regexp.MustCompile(`\s+`)
)

// plain turns an article's HTML into a short plain text.
func plain(s string) string {
	s = tagPattern.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	s = strings.TrimSpace(spacePattern.ReplaceAllString(s, " "))
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "")
	}
	return truncate(s, limText)
}

func rssParse(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	s, err := r.text(fr, n, "text")
	if err != nil {
		return nil, err
	}
	var doc feedDoc
	if err := newDecoder(s).Decode(&doc); err != nil {
		return nil, fmt.Errorf("not a feed: %v", err)
	}
	title := doc.Channel.Title
	if title == "" {
		title = doc.Title
	}
	items := doc.Channel.Items
	items = append(items, doc.Items...)
	items = append(items, doc.Entries...)
	if len(items) > maxFeedItems {
		items = items[:maxFeedItems]
	}
	out := make(blueprint.List, 0, len(items))
	for _, it := range items {
		rec := blueprint.Rec{"title": plain(it.Title)}
		link := ""
		for _, l := range it.Links {
			switch {
			case l.Href != "" && (l.Rel == "" || l.Rel == "alternate"):
				link = l.Href
			case l.Href == "" && strings.TrimSpace(l.Text) != "" && link == "":
				link = strings.TrimSpace(l.Text)
			}
		}
		rec["link"] = link
		summary := it.Description
		for _, alt := range []string{it.Summary, it.Content} {
			if summary == "" {
				summary = alt
			}
		}
		rec["summary"] = plain(summary)
		for _, d := range []string{it.PubDate, it.Published, it.Date, it.Updated} {
			if t, ok := parseDate(d); ok {
				rec["published"] = t
				break
			}
		}
		id := strings.TrimSpace(it.GUID)
		if id == "" {
			id = strings.TrimSpace(it.ID)
		}
		if id == "" {
			id = link
		}
		rec["id"] = id
		out = append(out, rec)
	}
	r.alloc += int64(len(s))
	return []any{plain(title), out}, nil
}

// public asks a public address given by a value: https, a host written out
// in it, no user. The server checks again that the host is public.
func (r *run) public(fr *frame, n *blueprint.CNode, set func(string, any)) error {
	r.requests++
	if r.requests > r.lim.Requests {
		return budget("more than %d requests in one run", r.lim.Requests)
	}
	raw, err := r.text(fr, n, "url")
	if err != nil {
		return err
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return fail(n, "an https address is expected")
	}
	headers := map[string][]string{}
	for i, name := range n.Cfg.List("headers") {
		v, err := r.text(fr, n, fmt.Sprintf("header_%d", i+1))
		if err != nil {
			return err
		}
		if v != "" {
			headers[name] = append(headers[name], v)
		}
	}
	resp, err := r.e.o.Host.Fetch(r.ctx, n.Cfg.Str("method"), u.String(), headers, nil)
	if err != nil {
		if r.ctx.Err() != nil {
			return budget("out of time")
		}
		return fail(n, "the request failed: %s", protocol.Text(err.Error()))
	}
	if len(resp.Body) > maxResponse {
		return fail(n, "an answer of more than %d bytes", maxResponse)
	}
	h := blueprint.Rec{}
	for k, vs := range resp.Headers {
		if len(vs) > 0 {
			h[strings.ToLower(k)] = vs[0]
		}
	}
	set("status", float64(resp.Status))
	set("ok", resp.Status >= 200 && resp.Status < 300)
	set("body", string(resp.Body))
	set("headers", h)
	r.alloc += int64(len(resp.Body))
	return nil
}

// m3uParse reads an IPTV playlist with the parser of Live TV (gzip accepted).
func m3uParse(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	t, err := r.text(fr, n, "text")
	if err != nil {
		return nil, err
	}
	var in io.Reader = strings.NewReader(t)
	if len(t) > 2 && t[0] == 0x1f && t[1] == 0x8b {
		gz, err := gzip.NewReader(strings.NewReader(t))
		if err != nil {
			return nil, fail(n, "a compressed playlist that cannot be read")
		}
		defer gz.Close()
		in = io.LimitReader(gz, int64(r.lim.Text))
	}
	pl, err := m3u.Parse(in)
	if err != nil {
		return nil, fail(n, "%v", err)
	}
	if len(pl.Entries) > r.lim.List {
		return nil, budget("a list of more than %d elements, at %s", r.lim.List, n.ID)
	}
	out := make(blueprint.List, 0, len(pl.Entries))
	for _, e := range pl.Entries {
		out = append(out, blueprint.Rec{"name": e.Name, "number": float64(e.Number), "guide_id": e.GuideID, "logo": e.Logo, "group": e.Group, "url": e.URL})
	}
	r.alloc += int64(len(t))
	r.steps += len(out) / 64
	return []any{out, pl.GuideURL, float64(pl.Skipped)}, nil
}
