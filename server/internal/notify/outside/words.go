package outside

import (
	"strings"
	"unicode"
)

// words is a message in the server's language, plain: each service escapes it.
type words struct {
	title, text string
	priority    int // ntfy's: 3 by default, 4 high, 5 urgent
}

type phrases struct {
	guardianCritical, guardianWarning string
	guardian                          map[string]string
	guardianOther                     string
	jobFailed                         string
	jobs                              map[string]string
	jobOther                          string
	errors, errorsText                string
	update, updateText                string
	done, doneText                    string
	failed, failedText                string
	request, season, requestText      string
	test, testText                    string
	other                             string
}

// The same words as the phone's notifications.
var french = phrases{
	guardianCritical: "Alerte grave sur le serveur", guardianWarning: "Alerte sur le serveur",
	guardian: map[string]string{
		"corrupted": "Un fichier est corrompu.", "unreadable": "Un fichier ne se lit plus.", "unstable": "Un fichier change sans raison.",
		"disk_absent": "Un disque a disparu.", "read_only": "Un disque est passé en lecture seule.", "low_space": "Un disque est presque plein.",
		"smart_failing": "Un disque est en train de lâcher.", "smart_degrading": "Un disque se dégrade.",
	},
	guardianOther: "Le gardien de la bibliothèque a vu quelque chose.",
	jobFailed:     "Une tâche a échoué",
	jobs: map[string]string{
		"library.scan": "Scan d’une bibliothèque", "library.scan_all": "Réconciliation des bibliothèques", "media.analyze": "Analyse des fichiers",
		"media.previews": "Images de la barre de lecture", "media.markers": "Génériques", "music.loudness": "Volume de la musique",
		"subtitles.lines": "Répliques à traduire", "subtitles.translate": "Traduction des sous-titres", "books.translate": "Traduction d’un livre", "catalog.identify": "Identification des fichiers",
		"metadata.match": "Fiches TMDB", "metadata.match_all": "Recherche des fiches TMDB", "offline.convert": "Copie pour un téléphone",
		"guardian.checksum": "Sommes de contrôle", "guardian.disks": "Santé des disques", "livetv.channels_refresh": "Chaînes de télévision",
		"livetv.epg_refresh": "Guide des programmes TV",
	},
	jobOther: "Le détail est dans Gestion, Tâches.",
	errors:   "Une erreur se répète", errorsText: "{message} : {count} fois dans la dernière heure.",
	update: "Mise à jour disponible", updateText: "ProtoFlix {version} peut s’installer.",
	done: "Téléchargement terminé", doneText: "Un titre est arrivé.",
	failed: "Téléchargement échoué", failedText: "Un téléchargement n’a pas abouti.",
	request: "Nouvelle demande", season: "saison {n}", requestText: "Un titre est demandé.",
	test: "Essai de ProtoFlix", testText: "Les notifications choisies arriveront ici.",
	other: "Du nouveau sur le serveur",
}

var english = phrases{
	guardianCritical: "Serious alert on the server", guardianWarning: "Alert on the server",
	guardian: map[string]string{
		"corrupted": "A file is corrupted.", "unreadable": "A file can no longer be read.", "unstable": "A file changes for no reason.",
		"disk_absent": "A disk has disappeared.", "read_only": "A disk became read-only.", "low_space": "A disk is almost full.",
		"smart_failing": "A disk is failing.", "smart_degrading": "A disk is wearing out.",
	},
	guardianOther: "The library guardian noticed something.",
	jobFailed:     "A task failed",
	jobs: map[string]string{
		"library.scan": "Library scan", "library.scan_all": "Library reconciliation", "media.analyze": "File analysis",
		"media.previews": "Seek bar images", "media.markers": "Credits", "music.loudness": "Music loudness",
		"subtitles.lines": "Lines to translate", "subtitles.translate": "Subtitle translation", "books.translate": "Translation of a book", "catalog.identify": "File identification",
		"metadata.match": "TMDB details", "metadata.match_all": "TMDB search", "offline.convert": "Copy for a phone",
		"guardian.checksum": "Checksums", "guardian.disks": "Disk health", "livetv.channels_refresh": "TV channels",
		"livetv.epg_refresh": "TV guide",
	},
	jobOther: "Details are in Management, Tasks.",
	errors:   "An error keeps coming back", errorsText: "{message}: {count} times in the last hour.",
	update: "Update available", updateText: "ProtoFlix {version} can be installed.",
	done: "Download finished", doneText: "A title has arrived.",
	failed: "Download failed", failedText: "A download did not finish.",
	request: "New request", season: "season {n}", requestText: "A title is asked for.",
	test: "ProtoFlix test", testText: "The notifications you chose will arrive here.",
	other: "Something new on the server",
}

// maxValue bounds a value put in a sentence (a file's name): with its escapes,
// a message stays far under each service's limit.
const maxValue = 200

// say writes an event in the server's language.
func say(locale string, e Event) words {
	t := english
	if l := strings.ToLower(locale); l == "" || strings.HasPrefix(l, "fr") {
		t = french
	}
	get := func(k string) string { return clean(e.Params[k], maxValue) }
	or := func(v, otherwise string) string {
		if v == "" {
			return otherwise
		}
		return v
	}
	switch e.Kind {
	case "guardian.alert":
		w := words{title: t.guardianWarning, text: or(t.guardian[e.Params["kind"]], t.guardianOther), priority: 4}
		if e.Params["severity"] == "critical" {
			w.title, w.priority = t.guardianCritical, 5
		}
		return w
	case "job.failed":
		return words{title: t.jobFailed, text: or(t.jobs[e.Params["type"]], t.jobOther), priority: 3}
	case "errors.repeated":
		return words{title: t.errors, text: strings.NewReplacer("{message}", get("message"), "{count}", get("count")).Replace(t.errorsText), priority: 4}
	case "update.available":
		return words{title: t.update, text: strings.NewReplacer("{version}", get("version")).Replace(t.updateText), priority: 3}
	case "download.done":
		return words{title: t.done, text: or(get("name"), t.doneText), priority: 3}
	case "download.failed":
		return words{title: t.failed, text: or(get("name"), t.failedText), priority: 3}
	case "request.new":
		text := get("title")
		if y := get("year"); text != "" && y != "" {
			text += " (" + y + ")"
		}
		if n := get("season"); text != "" && n != "" {
			text += ", " + strings.ReplaceAll(t.season, "{n}", n)
		}
		return words{title: t.request, text: or(text, t.requestText), priority: 3}
	case TestKind:
		return words{title: t.test, text: t.testText, priority: 3}
	}
	return words{title: t.other, text: e.Kind, priority: 3}
}

// clean puts a value on one line, without what could hide or reorder text
// (control and direction characters), and cuts it.
func clean(s string, limit int) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r), r == unicode.ReplacementChar, r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069, r == 0x200e, r == 0x200f:
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > limit {
		s = strings.TrimSpace(string(r[:limit-1])) + "…"
	}
	return s
}

// escapeDiscord keeps Markdown, mentions and links as plain text: Discord takes
// a backslash before any ASCII punctuation.
func escapeDiscord(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 0x80 && (unicode.IsPunct(r) || unicode.IsSymbol(r)) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// escapeTelegram writes text for parse_mode HTML. A name after @ would call
// someone: an invisible joiner keeps it as text.
func escapeTelegram(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "@", "@\u2060").Replace(s)
}
