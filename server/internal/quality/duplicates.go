package quality

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"protoflix/server/internal/platform/id"
)

// Copy is a file of a title that has several.
type Copy struct {
	File
	// Work is the title: the same film or episode in two libraries has the same.
	Work    string
	Version id.ID
	Edition string
	Library string
	// Sum is the guardian's sum of this very file, nil when it has none.
	Sum []byte
}

func (c Copy) video() Stream {
	for _, s := range c.Streams {
		if s.Kind == "video" {
			return s
		}
	}
	return Stream{}
}

// Class of a definition: 4 for 4K, 3 for 1080p, 2 for 720p, 1 below, 0 unknown.
func class(w, h int) int {
	switch {
	case w >= 3200 || h >= 1800:
		return 4
	case w >= 1700 || h >= 1000:
		return 3
	case w >= 1100 || h >= 700:
		return 2
	case w > 0 || h > 0:
		return 1
	}
	return 0
}

func languages(c Copy) string {
	var l []string
	for _, s := range ofKind(c.Streams, "audio") {
		if !isAside(s.Title) {
			l = append(l, languageCode(s.Language))
		}
	}
	slices.Sort(l)
	return strings.Join(slices.Compact(l), ",")
}

// partNumber: a film cut in two files, one a disc.
var partNumber = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:cd|dvd|disc|disk|disque|part|partie|pt)[ ._-]?(\d{1,2})(?:[^\d]|$)`)

func part(c Copy) string {
	if m := partNumber.FindAllStringSubmatch(path.Base(c.RelPath), -1); m != nil {
		return m[len(m)-1][1]
	}
	return ""
}

// sameVersion: nothing one can see tells why both would be kept.
func sameVersion(a, b Copy) bool {
	va, vb := a.video(), b.video()
	if a.Unreadable || b.Unreadable || part(a) != part(b) || class(va.Width, va.Height) == 0 {
		return false
	}
	far := (a.Duration - b.Duration).Abs() > max(a.Duration, b.Duration)*3/100
	return strings.EqualFold(a.Edition, b.Edition) && class(va.Width, va.Height) == class(vb.Width, vb.Height) &&
		va.HDR == vb.HDR && !far && languages(a) == languages(b)
}

func identical(a, b Copy) bool {
	return len(a.Sum) > 0 && a.Size == b.Size && bytes.Equal(a.Sum, b.Sum)
}

// duplicates finds, among the files of each title, those that are there twice.
// Two editions, a 4K and a 1080p, two languages: wanted, and not reported.
func duplicates(copies []Copy) []Finding {
	var out []Finding
	works := map[string][]Copy{}
	var order []string
	for _, c := range copies {
		if _, ok := works[c.Work]; !ok {
			order = append(order, c.Work)
		}
		works[c.Work] = append(works[c.Work], c)
	}
	for _, w := range order {
		list := works[w]
		slices.SortFunc(list, func(a, b Copy) int { return bytes.Compare(a.ID.Bytes(), b.ID.Bytes()) })
		for len(list) > 1 {
			group, rest := together(list)
			same := !slices.ContainsFunc(group[1:], func(c Copy) bool { return !identical(group[0], c) })
			list = rest
			if len(group) > 1 {
				out = append(out, duplicate(w, group, same))
			}
		}
	}
	return out
}

// together takes from list the first file and all that go with it, directly or
// through another one, so that the order of the files changes nothing: b may be
// the same bytes as a under another edition, and c the same version as a only.
// Both parts keep the order of list.
func together(list []Copy) (group, rest []Copy) {
	in := make([]bool, len(list))
	in[0] = true
	for todo := []int{0}; len(todo) > 0; todo = todo[1:] {
		for i, c := range list {
			if from := list[todo[0]]; !in[i] && (identical(from, c) || sameVersion(from, c)) {
				in[i] = true
				todo = append(todo, i)
			}
		}
	}
	for i, c := range list {
		if in[i] {
			group = append(group, c)
		} else {
			rest = append(rest, c)
		}
	}
	return group, rest
}

func duplicate(work string, group []Copy, same bool) Finding {
	e := Evidence{Reason: ReasonSameKind}
	certainty := Suspected
	if same {
		e.Reason, certainty = ReasonIdentical, Certain
	}
	h := sha256.New()
	for _, c := range group {
		fmt.Fprintf(h, "%s %s\n", c.ID, c.Signature())
		v := c.video()
		e.Files = append(e.Files, DuplicateFile{FileID: id.Encode(id.File, c.ID), Library: c.Library, RelPath: c.RelPath, Size: c.Size,
			Width: v.Width, Height: v.Height, Codec: v.Codec, DurationMs: c.Duration.Milliseconds()})
	}
	fmt.Fprint(h, e.Reason)
	return Finding{FileID: group[0].ID, Kind: Duplicate, Subject: work, Certainty: certainty, Evidence: e, Signature: hex.EncodeToString(h.Sum(nil)[:16])}
}
