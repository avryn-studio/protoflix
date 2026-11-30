package livetv

import (
	"encoding/xml"
	"errors"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// XMLTVChannel is a <channel> of an XMLTV guide.
type XMLTVChannel struct {
	ID    string
	Names []string
	LCN   int // logical channel number, when the guide gives one
}

// XMLTVProgramme is a <programme> of an XMLTV guide.
type XMLTVProgramme struct {
	Channel     string
	Start, Stop time.Time
	Title       string
	SubTitle    string
	Desc        string
	Category    string
	Icon        string
}

// ParseXMLTV streams an XMLTV document, calling onChannel and onProgramme
// as elements arrive (guides run to tens of megabytes; nothing is kept).
// Programmes with unparsable times are skipped.
func ParseXMLTV(r io.Reader, onChannel func(XMLTVChannel), onProgramme func(XMLTVProgramme)) error {
	dec := xml.NewDecoder(r)
	dec.Strict = false
	dec.CharsetReader = func(charset string, in io.Reader) (io.Reader, error) {
		switch strings.ToLower(charset) {
		case "utf-8", "utf8", "us-ascii", "":
			return in, nil
		case "iso-8859-1", "latin1", "iso-8859-15", "windows-1252":
			return latin1Reader{in}, nil
		}
		return nil, errors.New("xmltv: unsupported charset " + charset)
	}
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch se.Name.Local {
		case "channel":
			var c struct {
				ID    string   `xml:"id,attr"`
				Names []string `xml:"display-name"`
				LCN   string   `xml:"lcn"`
			}
			if err := dec.DecodeElement(&c, &se); err != nil {
				return err
			}
			ch := XMLTVChannel{ID: c.ID}
			for _, n := range c.Names {
				if n = strings.TrimSpace(n); n != "" {
					ch.Names = append(ch.Names, n)
				}
			}
			ch.LCN, _ = strconv.Atoi(strings.TrimSpace(c.LCN))
			onChannel(ch)
		case "programme":
			var p struct {
				Start    string   `xml:"start,attr"`
				Stop     string   `xml:"stop,attr"`
				Channel  string   `xml:"channel,attr"`
				Title    []string `xml:"title"`
				SubTitle []string `xml:"sub-title"`
				Desc     []string `xml:"desc"`
				Category []string `xml:"category"`
				Icon     []struct {
					Src string `xml:"src,attr"`
				} `xml:"icon"`
			}
			if err := dec.DecodeElement(&p, &se); err != nil {
				return err
			}
			start, err1 := ParseXMLTVTime(p.Start)
			stop, err2 := ParseXMLTVTime(p.Stop)
			if err1 != nil || err2 != nil || !stop.After(start) || len(p.Title) == 0 {
				continue
			}
			prog := XMLTVProgramme{Channel: p.Channel, Start: start, Stop: stop, Title: clip(p.Title[0], 300)}
			if len(p.SubTitle) > 0 {
				prog.SubTitle = clip(p.SubTitle[0], 300)
			}
			if len(p.Desc) > 0 {
				prog.Desc = clip(p.Desc[0], 4000)
			}
			if len(p.Category) > 0 {
				prog.Category = clip(p.Category[0], 80)
			}
			if len(p.Icon) > 0 && (strings.HasPrefix(p.Icon[0].Src, "https://") || strings.HasPrefix(p.Icon[0].Src, "http://")) {
				prog.Icon = clip(p.Icon[0].Src, 1000)
			}
			onProgramme(prog)
		}
	}
}

// ParseXMLTVTime parses "20240101120000 +0100" (offset optional, then UTC;
// shorter forms like "202401011200" are accepted).
func ParseXMLTVTime(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	stamp, zone, _ := strings.Cut(s, " ")
	if len(stamp) < 12 {
		return time.Time{}, errors.New("xmltv: short time")
	}
	for len(stamp) < 14 {
		stamp += "0"
	}
	layout := "20060102150405"
	if zone != "" {
		t, err := time.Parse(layout+" -0700", stamp[:14]+" "+strings.TrimSpace(zone))
		return t.UTC(), err
	}
	return time.Parse(layout, stamp[:14])
}

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && !utf8Start(s[cut]) {
		cut--
	}
	return s[:cut]
}

func utf8Start(b byte) bool { return b&0xC0 != 0x80 }

// NormalizeName folds a channel name for matching: "France 2 HD" and
// "france2" both give "france2"; accents and punctuation are dropped.
func NormalizeName(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if f, ok := fold[r]; ok {
			r = f
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	out := b.String()
	for _, suffix := range []string{"uhd", "4k", "hd", "sd"} {
		if len(out) > len(suffix)+1 && strings.HasSuffix(out, suffix) {
			out = strings.TrimSuffix(out, suffix)
			break
		}
	}
	return out
}

// latin1Reader converts ISO-8859-1 bytes to UTF-8.
type latin1Reader struct{ r io.Reader }

func (l latin1Reader) Read(p []byte) (int, error) {
	// Each input byte may become two output bytes: read half.
	if len(p) < 2 {
		return 0, io.ErrShortBuffer
	}
	buf := make([]byte, len(p)/2)
	n, err := l.r.Read(buf)
	j := 0
	for _, c := range buf[:n] {
		if c < 0x80 {
			p[j] = c
			j++
		} else {
			p[j] = 0xC0 | c>>6
			p[j+1] = 0x80 | c&0x3F
			j += 2
		}
	}
	return j, err
}

// fold strips the accents found in French channel names (no x/text needed).
var fold = map[rune]rune{
	'à': 'a', 'â': 'a', 'ä': 'a', 'ç': 'c', 'é': 'e', 'è': 'e', 'ê': 'e', 'ë': 'e',
	'î': 'i', 'ï': 'i', 'ô': 'o', 'ö': 'o', 'ù': 'u', 'û': 'u', 'ü': 'u', 'ÿ': 'y',
}
