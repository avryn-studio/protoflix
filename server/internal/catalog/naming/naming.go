// Package naming reads what a file name and its folders say about a media
// file: title, year, edition, season and episode numbers, or that the file
// is an extra (trailer, sample…). It never touches the disk.
//
// Conventions supported (docs/media/naming.md):
//
//	Films/Dune (2021)/Dune (2021) - 2160p.mkv
//	Films/Dune.Part.Two.2024.MULTi.2160p.WEB-DL.x265.mkv
//	Films/Blade Runner (1982) {edition-Final Cut}.mkv
//	Séries/The Expanse (2015)/Season 02/The Expanse - S02E03 - Static.mkv
//	Séries/Kaamelott/Livre 1/Kaamelott.1x03.mkv
//	Films/Dune (2021)/Dune-trailer.mkv  → extra, not a version of the film
package naming

import (
	"html"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// Movie is what the path says about a film (or a personal video).
type Movie struct {
	Title   string
	Year    int    // 0 when absent
	Edition string // "" for the default edition
}

// Episode is what the path says about an episode.
type Episode struct {
	Series     string
	SeriesYear int
	Season     int
	Episode    int
	EpisodeEnd int // last episode of a multi-episode file (S01E01E02), else 0
	Title      string
	SeriesDir  string // folder of the series, relative to the source ("" when none)
}

// extraSuffixes and extraFolders mark extras (Plex and Jellyfin conventions).
var (
	extraSuffixes = []string{"-trailer", "-teaser", "-sample", "-featurette", "-behindthescenes", "-deleted",
		"-deletedscene", "-interview", "-scene", "-short", "-other", "-extra", ".sample", " sample"}
	extraFolders = map[string]bool{"trailers": true, "extras": true, "featurettes": true, "samples": true, "sample": true,
		"behind the scenes": true, "deleted scenes": true, "interviews": true, "scenes": true, "shorts": true,
		"other": true, "bonus": true, "bonus features": true, "bandes-annonces": true, "bande-annonce": true}
)

// IsExtra reports whether rel (slash-separated, relative to the source) is
// an extra rather than a film or an episode.
func IsExtra(rel string) bool {
	dir, file := path.Split(rel)
	base := strings.ToLower(strings.TrimSuffix(file, path.Ext(file)))
	for _, s := range extraSuffixes {
		if strings.HasSuffix(base, s) {
			return true
		}
	}
	if base == "sample" || base == "trailer" {
		return true
	}
	for _, seg := range strings.Split(strings.Trim(dir, "/"), "/") {
		if extraFolders[strings.ToLower(seg)] {
			return true
		}
	}
	return false
}

var (
	editionBraces = regexp.MustCompile(`\{edition-([^}]+)\}`)
	braces        = regexp.MustCompile(`\{[^}]*\}|\[[^\]]*\]`)
	yearParen     = regexp.MustCompile(`^\((19\d\d|20\d\d)\)$`)
	yearBare      = regexp.MustCompile(`^(19\d\d|20\d\d)$`)
	// Editions recognised in free text, longest first.
	editions = []struct {
		re    *regexp.Regexp
		label string
	}{
		{regexp.MustCompile(`(?i)\bdirector'?s[ .]cut\b`), "Director's Cut"},
		{regexp.MustCompile(`(?i)\bextended[ .](edition|cut|version)\b`), "Extended"},
		{regexp.MustCompile(`(?i)\bversion[ .]longue\b`), "Extended"},
		{regexp.MustCompile(`(?i)\bultimate[ .](edition|cut)\b`), "Ultimate"},
		{regexp.MustCompile(`(?i)\bfinal[ .]cut\b`), "Final Cut"},
		{regexp.MustCompile(`(?i)\btheatrical[ .](cut|edition|version)\b`), "Theatrical"},
		{regexp.MustCompile(`(?i)\bversion[ .]cin[ée]ma\b`), "Theatrical"},
		{regexp.MustCompile(`(?i)\bspecial[ .]edition\b`), "Special Edition"},
		{regexp.MustCompile(`(?i)\bunrated\b`), "Unrated"},
		{regexp.MustCompile(`(?i)\bextended\b`), "Extended"},
	}
)

// junk tokens start the technical tail of a release name.
var junk = map[string]bool{
	"2160p": true, "1080p": true, "1080i": true, "720p": true, "576p": true, "480p": true, "4k": true, "uhd": true,
	"bluray": true, "blu-ray": true, "bdrip": true, "brrip": true, "bdremux": true, "remux": true, "web-dl": true,
	"webdl": true, "webrip": true, "hdtv": true, "dvdrip": true, "dvd": true, "hdrip": true,
	"x264": true, "x265": true, "h264": true, "h265": true, "h.264": true, "h.265": true, "hevc": true, "avc": true,
	"av1": true, "xvid": true, "divx": true, "10bit": true, "hdr": true, "hdr10": true, "hdr10+": true,
	"dovi": true, "sdr": true, "hlg": true, "multi": true, "multi.vff": true, "vff": true, "vfq": true,
	"vf2": true, "vfi": true, "vostfr": true, "truefrench": true,
	"subfrench": true, "aac": true, "ac3": true, "eac3": true, "dts": true,
	"dts-hd": true, "truehd": true, "atmos": true, "ddp": true, "dd5.1": true, "ddp5.1": true, "5.1": true,
	"7.1": true, "2.0": true, "repack": true, "remastered": true, "amzn": true, "dsnp": true,
	"hmax": true, "atvp": true, "mkv": true, "mp4": true,
	// French release habits.
	"hdlight": true, "mhd": true, "4klight": true, "ultrahd": true, "webmux": true, "bdmux": true, "hdcam": true, "cam": true,
	"vof": true, "vfb": true, "ddp5": true, "dd5": true, "hdr10plus": true,
}

// Tags that are also words of real titles. They only start the technical tail
// when what follows is one too, or for the first ones, at the very end of the
// name: "Intouchables.FRENCH" but "The.French.Connection", "Charlottes.Web".
var (
	tagAtEnd = map[string]bool{"french": true, "vf": true, "vo": true, "vost": true, "english": true, "korean": true, "japanese": true,
		"german": true, "spanish": true, "italian": true}
	tagBeforeTag = map[string]bool{"web": true, "dual": true, "complete": true, "limited": true, "custom": true, "internal": true,
		"proper": true, "hybrid": true, "imax": true, "cr": true, "nf": true, "dv": true, "final": true}
)

var (
	encoded = regexp.MustCompile(`%[0-9A-Fa-f]{2}`)
	// A site's name in front: "www.Torrent9.ph - Inception", "Wawacity.press_Le.Grand.Bleu".
	sitePrefix = regexp.MustCompile(`(?i)^\s*(?:www\.)?[a-z0-9][a-z0-9-]*\.(?:com|net|org|press|ec|io|to|ws|cc|tv|fr|ph|re|is|me|vip|bz|lol|site|xyz|sx|biz|pw|nz|mx|tw|ch|cx|al|ac|li|in|tf|wine|surf|irish|gold|town|energy|skin|futbol)\s*[-_ ]+\s*`)
	// The name of a known site behind, whatever its domain this week.
	siteSuffix = regexp.MustCompile(`(?i)[-_. ]*\b(?:wawacity|zone-telechargement|cpasbien|torrent9|yggtorrent|extreme-down)(?:\.[a-z]{2,8})?\s*$`)
	lettersRun = regexp.MustCompile(`\b[A-Z](?: [A-Z]){2,}\b`)
)

// entity is a character written as a web page does, with its semicolon: without
// one, « Black&not » would lose letters.
var entity = regexp.MustCompile(`&(?:#\d{1,7}|#[xX][0-9a-fA-F]{1,6}|[a-zA-Z]{2,10});`)

// Unescape undoes what a web page did to a name it gave to a file:
// "L&#039;inspecteur Harry" is "L'inspecteur Harry" (seen on 2026-12-17).
func Unescape(name string) string {
	if !strings.Contains(name, "&") {
		return name
	}
	return entity.ReplaceAllStringFunc(name, html.UnescapeString)
}

// clean undoes what a download did to a name: encoded like an address, a site's
// name around it.
func clean(name string) string {
	name = Unescape(name)
	if encoded.MatchString(name) || (strings.Contains(name, "+") && !strings.Contains(name, " ")) {
		if u, err := url.QueryUnescape(name); err == nil {
			name = u
		}
	}
	name = sitePrefix.ReplaceAllString(name, "")
	return siteSuffix.ReplaceAllString(name, "")
}

// tokens splits a name into words. Dots and underscores separate words when
// they outnumber spaces (release style); "Mr. Robot" keeps its dot.
func tokens(name string) []string {
	name = braces.ReplaceAllString(name, " ")
	if strings.Count(name, ".")+strings.Count(name, "_") > strings.Count(name, " ") {
		name = strings.NewReplacer(".", " ", "_", " ").Replace(name)
	} else if !strings.Contains(name, " ") && strings.Count(name, "-") >= 2 {
		// Dashes alone, as in a web address: "interstellar-4k-hdr10". One
		// dash is a word's own: "Spider-Man".
		name = strings.ReplaceAll(name, "-", " ")
	} else {
		name = strings.ReplaceAll(name, "_", " ")
	}
	var out []string
	for _, f := range strings.Fields(name) {
		f = strings.Trim(f, "-–—,;:")
		if f != "" {
			out = append(out, f)
		}
	}
	return out
}

// tailStart is where the technical tail of a name begins: its first certain tag,
// with the ambiguous ones just before it. The first word is always the title's.
func tailStart(toks []string) int {
	end := len(toks)
	for i := 1; i < len(toks); i++ {
		if isJunk(toks[i]) {
			end = i
			break
		}
	}
	for end > 1 {
		t := strings.ToLower(strings.Trim(toks[end-1], "()[]"))
		atEnd := tagAtEnd[t]
		if !atEnd && !(tagBeforeTag[t] && end < len(toks)) {
			break
		}
		end--
	}
	return end
}

func isJunk(tok string) bool {
	t := strings.ToLower(strings.Trim(tok, "()[]"))
	if junk[t] {
		return true
	}
	// Release group suffix glued to a codec: x265-GRP, DTS-HD.MA…
	if i := strings.IndexByte(t, '-'); i > 0 && junk[t[:i]] {
		return true
	}
	return false
}

func yearOf(tok string) int {
	if m := yearParen.FindStringSubmatch(tok); m != nil {
		y, _ := strconv.Atoi(m[1])
		return y
	}
	if yearBare.MatchString(tok) {
		y, _ := strconv.Atoi(tok)
		return y
	}
	return 0
}

// parseTitle extracts title and year from one name (no extension).
func parseTitle(name string) (title string, year int) {
	toks := tokens(clean(name))
	toks = toks[:tailStart(toks)]
	// The year is the last year-looking token with a title before it:
	// "1917 (2019)" → 1917, 2019; "2001 A Space Odyssey 1968" → 1968.
	yi := -1
	for i := len(toks) - 1; i >= 1; i-- {
		if y := yearOf(toks[i]); y != 0 {
			yi, year = i, y
			break
		}
	}
	if yi >= 0 {
		toks = toks[:yi]
	}
	title = strings.TrimSpace(strings.Trim(strings.Join(toks, " "), "-–— "))
	// A season pack's folder, "The.Mandalorian.S01.MULTi": the show, not the pack.
	title = strings.TrimSpace(seasonPack.ReplaceAllString(title, ""))
	// Dots lost by release names: "S H I E L D".
	title = lettersRun.ReplaceAllStringFunc(title, func(s string) string { return strings.ReplaceAll(s, " ", ".") })
	return title, year
}

// Shown gives a title read from a file name, typed all in small letters, its
// capital, as a sentence: "le grand bleu" → "Le grand bleu". Others are kept.
func Shown(s string) string {
	r := []rune(s)
	if len(r) > 0 && strings.ToLower(s) == s {
		r[0] = unicode.ToUpper(r[0])
	}
	return string(r)
}

// edition finds and removes an edition marker.
func edition(name string) (string, string) {
	if m := editionBraces.FindStringSubmatch(name); m != nil {
		return strings.TrimSpace(m[1]), editionBraces.ReplaceAllString(name, " ")
	}
	for _, e := range editions {
		if loc := e.re.FindStringIndex(name); loc != nil {
			return e.label, name[:loc[0]] + " " + name[loc[1]:]
		}
	}
	return "", name
}

var seasonPack = regexp.MustCompile(`(?i)[ .]s\d{1,2}$`)

// ParseMovie reads a film's title, year and edition from its path. A
// folder named "Title (Year)" wins over a release-style file name.
func ParseMovie(rel string) Movie {
	dir, file := path.Split(rel)
	base := strings.TrimSuffix(file, path.Ext(file))
	ed, base := edition(base)
	m := Movie{Edition: ed}
	m.Title, m.Year = parseTitle(base)

	if folder := path.Base(strings.TrimSuffix(dir, "/")); dir != "" && folder != "." {
		fed, fname := edition(folder)
		ft, fy := parseTitle(fname)
		strict := strings.HasSuffix(strings.TrimSpace(braces.ReplaceAllString(fname, "")), ")") && fy != 0
		switch {
		case ft == "":
		case strict && (m.Year == 0 || m.Year == fy):
			m.Title, m.Year = ft, fy
		case m.Title == "" || (m.Year == 0 && fy != 0):
			m.Title, m.Year = ft, fy
		}
		if m.Edition == "" {
			m.Edition = fed
		}
	}
	if m.Title == "" {
		m.Title = strings.TrimSpace(base)
	}
	return m
}

var (
	// What a set of films is called, in a folder's or a release's name. « Intégrale » and
	// « coffret » are said of series as much: they tell a set, not its nature.
	filmSet = regexp.MustCompile(`(?i)(?:^|[^\p{L}0-9])(?:collection|saga|duolog(?:ie|y)|trilog(?:ie|y)|t[ée]tralog(?:ie|y)|quadrilog(?:ie|y)|pentalog(?:ie|y)|hexalog(?:ie|y)|antholog(?:ie|y))(?:$|[^\p{L}])`)
	anySet  = regexp.MustCompile(`(?i)(?:^|[^\p{L}0-9])(?:int[ée]grale|coffret|box[ ._-]?set)(?:$|[^\p{L}])`)
	// A folder of a season, in any name: what it holds is no film.
	ofSeason = regexp.MustCompile(`(?i)(?:^|[^\p{L}0-9])(?:s\d{1,2}|(?:saison|season)s?[ ._-]*\d{1,3})(?:$|[^\p{L}0-9])`)
	// Its place in the set, before a title: « 01 - », « 2. », « [03] ».
	ordinal = regexp.MustCompile(`^[ ._]*(?:\[\d{1,2}\]|\(\d{1,2}\)|\d{1,2}[ _]*[-.)–][ ._]|0\d[ ._])[ ._-]*(\pL.*)$`)
	// Its year, before a title: « 1985 - Retour vers le futur ».
	yearFirst = regexp.MustCompile(`^[ ._]*[\[(]?((?:19|20)\d\d)[\])]?[ ._]*[-–][ ._]*(\pL.*)$`)
)

// InFilmSet says whether a file came in a set of films (« Transformers Collection »,
// « Trilogie … ») rather than a series', from the folders it came in.
func InFilmSet(rel string) bool { return inSet(rel, filmSet) }

func inSet(rel string, names ...*regexp.Regexp) bool {
	dir := path.Dir(strings.ReplaceAll(rel, `\`, "/"))
	found := false
	for _, seg := range strings.Split(dir, "/") {
		if ofSeason.MatchString(seg) || seasonF.MatchString(seg) {
			return false
		}
		for _, n := range names {
			found = found || n.MatchString(seg)
		}
	}
	return found
}

// ParseFilmOf reads a film like ParseMovie. In a set, what comes before its title,
// its place or its year, is no part of it, and the set's own name is never its title.
func ParseFilmOf(rel string) Movie {
	rel = strings.ReplaceAll(rel, `\`, "/")
	if !inSet(rel, filmSet, anySet) {
		return ParseMovie(rel)
	}
	dir, file := path.Split(rel)
	year := 0
	if m := yearFirst.FindStringSubmatch(file); m != nil {
		year, file = atoi(m[1], 0, 4), m[2]
	} else if m := ordinal.FindStringSubmatch(file); m != nil {
		file = m[1]
	}
	if folder := path.Base(path.Clean(dir)); !filmSet.MatchString(folder) && !anySet.MatchString(folder) {
		file = folder + "/" + file // the film's own folder, inside the set's
	}
	m := ParseMovie(file)
	if m.Year == 0 {
		m.Year = year
	}
	return m
}

// ParsePersonal names a personal video after its file name, kept readable.
func ParsePersonal(rel string) Movie {
	file := path.Base(rel)
	base := strings.TrimSuffix(file, path.Ext(file))
	title := strings.Join(tokens(base), " ")
	if title == "" {
		title = base
	}
	return Movie{Title: title}
}

var (
	sxxeyy  = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])s(\d{1,2})[ ._-]?e(\d{1,4})(?:[ ._-]?(?:e|-e?)(\d{1,3}))?(?:[^0-9]|$)`)
	nxnn    = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(\d{1,2})x(\d{2,3})(?:-(\d{2,3}))?(?:[^0-9p]|$)`)
	seasonF = regexp.MustCompile(`(?i)^(?:season|saison|series|s[ée]rie|livre|book|staffel|temporada|partie|part)[ ._-]*(\d{1,3})$|^s(\d{1,3})$`)
	special = regexp.MustCompile(`(?i)^(?:specials?|sp[ée]ciaux|[ée]pisodes? sp[ée]ciaux|hors[ -]saison|extras?)$`)
	// Numbered without a season: the folder tells it, the first one otherwise.
	onlyEpisode = regexp.MustCompile(`(?i)(?:^|[^a-zà-ÿ0-9])(?:[ée]pisode|ep|e|part|partie)[ ._-]*(\d{1,4})(?:[^0-9]|$)`)
	absolute    = regexp.MustCompile(`(?:^|[ ._])-[ ._]+(\d{1,4})(?:[ ._]|$)`)
)

// ParseEpisode reads an episode from its path. ok is false when no season
// and episode numbers can be found.
func ParseEpisode(rel string) (e Episode, ok bool) {
	dir, file := path.Split(rel)
	base := clean(strings.TrimSuffix(file, path.Ext(file)))
	segs := []string{}
	for _, s := range strings.Split(strings.Trim(dir, "/"), "/") {
		if s != "" {
			segs = append(segs, s)
		}
	}

	var rest string // what follows the episode number: its title
	var prefix string
	loc := sxxeyy.FindStringSubmatchIndex(base)
	if loc == nil {
		loc = nxnn.FindStringSubmatchIndex(base)
	}
	if loc == nil {
		return numberedInFolder(segs, base)
	}
	e.Season, e.Episode, e.EpisodeEnd = atoi(base, loc[2], loc[3]), atoi(base, loc[4], loc[5]), atoi(base, loc[6], loc[7])
	// The patterns consume one separator on each side: the title starts at
	// the trailing one, the prefix ends at the leading one.
	prefix, rest = base[:loc[0]], base[max(loc[1]-1, loc[5], loc[7]):]
	if e.EpisodeEnd <= e.Episode {
		e.EpisodeEnd = 0
	}

	// Series folder: the one above a season folder, else the first folder.
	show, seasonDir := -1, false
	for i, s := range segs {
		if seasonF.MatchString(s) || special.MatchString(s) {
			show, seasonDir = i-1, true
			break
		}
	}
	if show < 0 && !seasonDir {
		// No season folder: the folder named like the file's prefix
		// ("Lupin/Partie 1/Lupin.S01E01.mkv"), else the file's own folder.
		if p, _ := parseTitle(prefix); p != "" {
			for i := len(segs) - 1; i >= 0 && show < 0; i-- {
				if t, _ := parseTitle(segs[i]); Key(t) == Key(p) {
					show = i
				}
			}
		}
		if show < 0 && len(segs) > 0 {
			show = len(segs) - 1
		}
	}
	if show >= 0 {
		e.Series, e.SeriesYear = parseTitle(segs[show])
		e.SeriesDir = strings.Join(segs[:show+1], "/")
	}
	if e.Series == "" {
		e.Series, e.SeriesYear = parseTitle(prefix)
		e.SeriesDir = ""
	}
	e.Title = episodeTitle(rest)
	if strings.EqualFold(e.Title, e.Series) {
		e.Title = ""
	}
	return e, e.Series != ""
}

// episodeTitle reads what follows the number. Unlike a film's name, it may be
// nothing but tags: "S03E10.FINAL.FRENCH.1080p".
func episodeTitle(rest string) string {
	toks := tokens(clean(rest))
	if len(toks) == 0 {
		return ""
	}
	first := strings.ToLower(strings.Trim(toks[0], "()[]"))
	if isJunk(toks[0]) || tagAtEnd[first] || tagBeforeTag[first] {
		return ""
	}
	title, _ := parseTitle(rest)
	return strings.Trim(title, "()[] ")
}

// numberedInFolder reads an episode whose name holds a number but no season
// ("Kaamelott - Episode 7", "One Piece - 1071"). Only inside a series' folder: on
// its own, such a name could be anything.
func numberedInFolder(segs []string, base string) (e Episode, ok bool) {
	if len(segs) == 0 {
		return e, false
	}
	loc := onlyEpisode.FindStringSubmatchIndex(base)
	if loc == nil {
		loc = absolute.FindStringSubmatchIndex(braces.ReplaceAllString(base, " "))
		if loc != nil {
			base = braces.ReplaceAllString(base, " ")
		}
	}
	if loc == nil {
		return e, false
	}
	e.Episode, e.Season = atoi(base, loc[2], loc[3]), 1
	show := len(segs) - 1
	if m := seasonF.FindStringSubmatch(segs[show]); m != nil && show > 0 {
		e.Season = max(atoi(m[1], 0, len(m[1])), atoi(m[2], 0, len(m[2])))
		show--
	} else if special.MatchString(segs[show]) && show > 0 {
		e.Season = 0
		show--
	}
	e.Series, e.SeriesYear = parseTitle(segs[show])
	e.SeriesDir = strings.Join(segs[:show+1], "/")
	return e, e.Series != ""
}

func atoi(s string, a, b int) int {
	if a < 0 || b < 0 {
		return 0
	}
	n, _ := strconv.Atoi(s[a:b])
	return n
}

// Key normalises a title for grouping: case, accents, punctuation and
// spacing do not matter ("Amélie" = "amelie", "Mr. Robot" = "Mr Robot").
func Key(title string) string {
	var b strings.Builder
	space := false
	for _, r := range strings.ToLower(title) {
		r = fold(r)
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = false
			b.WriteRune(r)
		case r == '\'' || r == '’':
			// "Director's" = "Directors"
		default:
			space = true
		}
	}
	return b.String()
}

// fold removes the accents of Latin letters (enough for grouping; display
// keeps the original title).
func fold(r rune) rune {
	switch r {
	case '²':
		return '2' // Alien³ is Alien 3
	case '³':
		return '3'
	}
	if r < 0xC0 {
		return r
	}
	if f, ok := accents[r]; ok {
		return f
	}
	return r
}

var accents = func() map[rune]rune {
	m := map[rune]rune{}
	for base, list := range map[rune]string{
		'a': "àáâãäåā", 'c': "çćč", 'e': "èéêëēėę", 'i': "ìíîïī", 'n': "ñń", 'o': "òóôõöøō",
		'u': "ùúûüū", 'y': "ýÿ", 's': "śš", 'z': "źżž", 'l': "ł",
	} {
		for _, r := range list {
			m[r] = base
		}
	}
	m['æ'], m['œ'], m['ß'] = 'a', 'o', 's'
	return m
}()
