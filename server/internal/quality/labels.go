package quality

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The languages a track's title may name, in words long enough to mean nothing
// else: "no", "de" or "dan" are not among them. Codes as the analysis stores
// them (ISO 639-2/B).
var languageWords = map[string]string{
	"french": "fre", "français": "fre", "francais": "fre", "truefrench": "fre", "vff": "fre", "vfq": "fre", "vfi": "fre", "vf": "fre",
	"english": "eng", "anglais": "eng", "eng": "eng",
	"spanish": "spa", "espagnol": "spa", "español": "spa", "castellano": "spa",
	"german": "ger", "allemand": "ger", "deutsch": "ger",
	"italian": "ita", "italien": "ita", "italiano": "ita",
	"portuguese": "por", "portugais": "por", "português": "por",
	"dutch": "dut", "néerlandais": "dut", "nederlands": "dut",
	"russian": "rus", "russe": "rus", "русский": "rus",
	"japanese": "jpn", "japonais": "jpn", "日本語": "jpn",
	"chinese": "chi", "chinois": "chi", "mandarin": "chi",
	"korean": "kor", "coréen": "kor",
	"arabic": "ara", "arabe": "ara",
	"polish": "pol", "polonais": "pol", "polski": "pol",
	"swedish": "swe", "suédois": "swe", "danish": "dan", "danois": "dan", "norwegian": "nor", "norvégien": "nor", "finnish": "fin", "finnois": "fin",
	"turkish": "tur", "turc": "tur", "greek": "gre", "hebrew": "heb", "hébreu": "heb",
	"czech": "cze", "tchèque": "cze", "hungarian": "hun", "hongrois": "hun", "romanian": "rum", "roumain": "rum",
}

// The other codes of the same languages (ISO 639-2/T and 639-1).
var sameCode = map[string]string{
	"fra": "fre", "fr": "fre", "en": "eng", "es": "spa", "deu": "ger", "de": "ger", "it": "ita", "pt": "por", "nld": "dut", "nl": "dut",
	"ru": "rus", "ja": "jpn", "zho": "chi", "zh": "chi", "cmn": "chi", "ko": "kor", "ar": "ara", "pl": "pol", "sv": "swe", "da": "dan",
	"no": "nor", "nob": "nor", "nno": "nor", "fi": "fin", "tr": "tur", "ell": "gre", "el": "gre", "he": "heb", "ces": "cze", "cs": "cze",
	"hu": "hun", "ron": "rum", "ro": "rum",
}

var (
	wordBreak = regexp.MustCompile(`[^\p{L}\p{N}]+`)
	// aside: tracks nobody wants to hear first. "AD" alone, in capitals.
	aside = regexp.MustCompile(`(?i)comment(ary|aire)|audio ?-?descri|descriptive|malvoyant|visually impaired|\bvi track\b`)
	adTag = regexp.MustCompile(`(^|[^\p{L}\p{N}])AD([^\p{L}\p{N}]|$)`)
	// forcedWord in a title, unless it says the opposite.
	forcedWord = regexp.MustCompile(`(?i)(^|[^\p{L}])(forced|forc[ée]s?)([^\p{L}]|$)`)
	notForced  = regexp.MustCompile(`(?i)(non|not|un|sans)[ -]?forc`)
)

func isAside(title string) bool { return aside.MatchString(title) || adTag.MatchString(title) }

func languageCode(s string) string {
	s = strings.ToLower(s)
	if s == "und" || s == "unk" || s == "mis" || s == "zxx" || s == "mul" {
		return ""
	}
	if c := sameCode[s]; c != "" {
		return c
	}
	return s
}

// namedLanguage is the one language a title names; "" for none, or several.
func namedLanguage(title string) string {
	found := ""
	for _, w := range wordBreak.Split(strings.ToLower(title), -1) {
		c := languageWords[w]
		if c == "" || c == found {
			continue
		}
		if found != "" {
			return ""
		}
		found = c
	}
	return found
}

func trackRef(f File, index int) *TrackRef {
	n := map[string]int{}
	for _, s := range f.Streams {
		n[s.Kind]++
		if s.Index == index {
			return &TrackRef{Index: index, Kind: s.Kind, Number: n[s.Kind], Language: languageCode(s.Language), Title: s.Title}
		}
	}
	return nil
}

func ofKind(streams []Stream, kind string) []Stream {
	return slices.DeleteFunc(slices.Clone(streams), func(s Stream) bool { return s.Kind != kind })
}

// analysisPrefix is what the analysis puts before FFmpeg's own words: its
// error's name, then the reader's name and address in memory.
var analysisPrefix = regexp.MustCompile(`^mediaanalysis: [^\[]*?(?:: |$)|\[[^\]]* @ [^\]]*\] ?`)

// engineWords keeps what FFmpeg said of a file it could not open.
func engineWords(s string) string { return strings.TrimSpace(analysisPrefix.ReplaceAllString(s, "")) }

// facts applies the rules that need only the analysis.
func facts(f File) []Finding {
	sig := f.Signature()
	if f.Unreadable {
		return []Finding{{FileID: f.ID, Kind: Unreadable, Certainty: Certain, Signature: sig, Evidence: Evidence{Message: engineWords(f.Error)}}}
	}
	if f.Personal {
		return nil
	}
	var out []Finding
	add := func(kind Kind, c Certainty, s Stream, e Evidence) {
		e.Track = trackRef(f, s.Index)
		out = append(out, Finding{FileID: f.ID, Kind: kind, Subject: "track:" + strconv.Itoa(s.Index), Certainty: c, Evidence: e, Signature: sig})
	}
	audio := ofKind(f.Streams, "audio")
	defaults := 0
	for _, s := range audio {
		if s.Default {
			defaults++
		}
		// One soundtrack without a language is played all the same.
		if len(audio) > 1 && languageCode(s.Language) == "" {
			add(TrackLanguage, Certain, s, Evidence{Reason: ReasonNoLanguage, Named: namedLanguage(s.Title)})
		}
	}
	for _, s := range f.Streams {
		if s.Kind != "audio" && s.Kind != "subtitle" {
			continue
		}
		// "Commentary by a French critic" names a person, not the track.
		if said, named := languageCode(s.Language), namedLanguage(s.Title); said != "" && named != "" && said != named && !isAside(s.Title) {
			add(TrackLanguage, Suspected, s, Evidence{Reason: ReasonContradicts, Named: named})
		}
		if s.Kind == "subtitle" && !s.Forced && forcedWord.MatchString(s.Title) && !notForced.MatchString(s.Title) {
			add(DefaultTrack, Suspected, s, Evidence{Reason: ReasonForcedUnsaid})
		}
	}
	first := slices.IndexFunc(audio, func(s Stream) bool { return s.Default })
	switch {
	case first >= 0 && len(audio) > 1 && isAside(audio[first].Title):
		add(DefaultTrack, Suspected, audio[first], Evidence{Reason: ReasonCommentary})
	case defaults > 1 && defaults < len(audio):
		// All of them: how old MP4 files are written, and it says nothing.
		add(DefaultTrack, Certain, audio[first], Evidence{Reason: ReasonManyDefaults, Checked: len(audio), Bad: defaults})
	}
	return out
}
