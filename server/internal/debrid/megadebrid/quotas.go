package megadebrid

import (
	"context"
	"html"
	"regexp"
	"strconv"
	"strings"
	"time"

	"protoflix/server/internal/debrid"
)

// The quotas are on a public page only (index.php?page=hosters, read on
// 2026-12-12): no call of the API gives them. They are an extra: a page that
// changed, or does not answer in time, leaves them unknown, never guessed.

// quotasWait bounds the page: the list of hosts waits for it.
const quotasWait = 3 * time.Second

// quotas are the hosts' quotas by their API name, nil when the page says nothing.
func (c *Client) quotas(ctx context.Context) map[string]*debrid.Quota {
	b := base
	if c.Base != "" {
		b = c.Base
	}
	limited, cancel := context.WithTimeout(ctx, quotasWait)
	defer cancel()
	status, body, err := c.call(limited, strings.TrimSuffix(b, "api.php")+"index.php?page=hosters", nil)
	if err != nil || status != 200 {
		return nil
	}
	return readQuotas(string(body))
}

var (
	tableRE = regexp.MustCompile(`(?is)<table\b.*?</table>`)
	rowRE   = regexp.MustCompile(`(?is)<tr\b.*?</tr>`)
	cellRE  = regexp.MustCompile(`(?is)<t[hd]\b[^>]*>(.*?)</t[hd]>`)
	tagRE   = regexp.MustCompile(`(?s)<[^>]*>`)
	// A row names its host as the API does, in its picture's address.
	hostRE = regexp.MustCompile(`(?i)/hosts/([a-z0-9_-]+)\.[a-z]+["'?]`)
	perDay = regexp.MustCompile(`(?i)^([0-9]+(?:[.,][0-9]+)?) ?([mgt])[bo] ?/ ?(?:day|jour)$`)
)

var units = map[string]float64{"m": 1e6, "g": 1e9, "t": 1e12}

// readQuotas reads the paid accounts' column of the page's tables, in English
// or in French (the site picks). A cell it does not understand is left out.
func readQuotas(page string) map[string]*debrid.Quota {
	out := map[string]*debrid.Quota{}
	for _, table := range tableRE.FindAllString(page, -1) {
		col := -1
		for _, row := range rowRE.FindAllString(table, -1) {
			cells := cellRE.FindAllStringSubmatch(row, -1)
			if col < 0 { // the first row names the columns
				for i, c := range cells {
					if t := strings.ToLower(cellText(c[1])); strings.Contains(t, "premium") || strings.Contains(t, "vip") {
						col = i
					}
				}
				if col < 0 {
					break
				}
				continue
			}
			name := hostRE.FindStringSubmatch(row)
			if name == nil || col >= len(cells) {
				continue
			}
			if q := readQuota(cellText(cells[col][1])); q != nil {
				out[strings.ToLower(name[1])] = q
			}
		}
	}
	return out
}

func readQuota(t string) *debrid.Quota {
	switch strings.ToLower(t) {
	case "unlimited", "illimité":
		return &debrid.Quota{Unlimited: true}
	}
	m := perDay.FindStringSubmatch(t)
	if m == nil {
		return nil
	}
	n, err := strconv.ParseFloat(strings.ReplaceAll(m[1], ",", "."), 64)
	if n *= units[strings.ToLower(m[2])]; err != nil || n < 1 || n > 1e15 {
		return nil
	}
	return &debrid.Quota{BytesPerDay: int64(n)}
}

func cellText(s string) string {
	return strings.Join(strings.Fields(html.UnescapeString(tagRE.ReplaceAllString(s, " "))), " ")
}
