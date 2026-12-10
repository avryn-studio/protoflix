package livetv

import (
	"bytes"
	"strings"
	"testing"
)

// FuzzParseXMLTV: a guide comes from any address an administrator gives, so
// whatever bytes it holds, the reader returns or fails without panicking, and
// every programme it hands on keeps the bounds the guide store relies on.
func FuzzParseXMLTV(f *testing.F) {
	for _, s := range []string{
		`<?xml version="1.0" encoding="UTF-8"?>
<tv><channel id="France2.fr"><display-name>France 2</display-name><display-name> F2 </display-name><lcn>2</lcn></channel>
<programme start="20240101120000 +0100" stop="20240101130000 +0100" channel="France2.fr">
<title>Journal</title><sub-title>13 h</sub-title><desc>Les titres.</desc><category>Info</category><icon src="https://example.org/i.png"/></programme>
<programme start="2024010114" stop="20240101150000" channel="x"><title>Court</title><icon src="javascript:alert(1)"/></programme>
</tv>`,
		"<?xml version=\"1.0\" encoding=\"ISO-8859-1\"?><tv><channel id=\"a\"><display-name>T\xe9l\xe9</display-name></channel></tv>",
		`<?xml version="1.0" encoding="windows-1252"?><tv><programme start="20240101120000" stop="20240101110000"><title>À l'envers</title></programme></tv>`,
		`<?xml version="1.0" encoding="koi8-r"?><tv/>`,
		`<tv><programme start="2024" stop="x"><title/></programme><channel><lcn>-7</lcn></channel>`,
		`<tv><programme start="20240101120000 +9999" stop="20240101130000 junk"><title>z</title></programme></tv>`,
		"",
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		_ = ParseXMLTV(bytes.NewReader(data), func(c XMLTVChannel) {
			for _, n := range c.Names {
				if n == "" || n != strings.TrimSpace(n) {
					t.Fatalf("channel name %q", n)
				}
			}
		}, func(p XMLTVProgramme) {
			if !p.Stop.After(p.Start) {
				t.Fatalf("programme from %v to %v", p.Start, p.Stop)
			}
			for _, f := range []struct {
				s   string
				max int
			}{{p.Title, 300}, {p.SubTitle, 300}, {p.Desc, 4000}, {p.Category, 80}, {p.Icon, 1000}} {
				if len(f.s) > f.max {
					t.Fatalf("%d bytes over %d: %.40q", len(f.s), f.max, f.s)
				}
			}
			if p.Icon != "" && !strings.HasPrefix(p.Icon, "https://") && !strings.HasPrefix(p.Icon, "http://") {
				t.Fatalf("icon %q", p.Icon)
			}
		})
	})
}
