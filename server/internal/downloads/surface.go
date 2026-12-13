package downloads

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/surfaces"
)

// QueueSurface is the downloads page of the clients (ADR 0030): where things
// stand, and what can be done of each (pause, resume, cancel, retry). Off by
// default everywhere: the site has its own page, the TV turns it on.
type QueueSurface struct {
	S *Service
	// Accounts names the accounts, for an administrator's view of all.
	Accounts func(ctx context.Context, p identity.Principal) map[id.ID]string
}

var (
	_ surfaces.Provider = (*QueueSurface)(nil)
	_ surfaces.Internal = (*QueueSurface)(nil)
)

// historyDays and historyMax bound the history shown.
const (
	historyDays = 30
	historyMax  = 50
)

// Surfaces declares the page.
func (q *QueueSurface) Surfaces() []surfaces.Decl {
	return []surfaces.Decl{{Module: ModuleID, Name: "queue", Placement: "nav", Clients: map[string]bool{"web": false, "tv": false},
		Audience: surfaces.DownloadsAllowed, RefreshS: 30, Icon: "download",
		Label: map[string]string{"fr": "Téléchargements", "en": "Downloads"}}}
}

// Render, Action and Asset are those of a module outside the core: never
// called for a built-in.
func (q *QueueSurface) Render(context.Context, surfaces.Request) (json.RawMessage, error) {
	return nil, surfaces.ErrNotFound
}

// Action: see Render.
func (q *QueueSurface) Action(context.Context, surfaces.Request, string, map[string]any) (json.RawMessage, error) {
	return nil, surfaces.ErrNotFound
}

// Asset: the page has no file of its own.
func (q *QueueSurface) Asset(context.Context, string) ([]byte, string, error) {
	return nil, "", surfaces.ErrNoAsset
}

// words are the page's texts.
type words struct {
	title, yours, everyone, active, waiting, rate, mine, all, current, history, last30, noneTitle, noneText, emptyHist string
	library, account, size, pauseAll, resumeAll, pause, resume, cancel, retry, forget                                  string
	cancelAsk, forgetAsk, done, failed, unknown, paused, resumed, cancelled, forgotten                                 string
	fileOf, files                                                                                                      string
	slowed                                                                                                             string
	choice, isFilm, isSeries, classified                                                                               string
	withTMDB, tmdbLabel, tmdbHelp, kindLabel, film, series, file                                                       string
	albumChoice, nameAlbum, artistLabel, artistHelp, albumLabel                                                        string
	states                                                                                                             map[State]string
	month                                                                                                              [12]string
}

var fr = words{
	title: "Téléchargements", yours: "Les vôtres", everyone: "Tous les comptes", active: "En cours", waiting: "En attente",
	rate: "Débit", mine: "Les miens", all: "Tous les comptes", current: "En cours", history: "Historique", last30: "30 derniers jours",
	noneTitle: "Aucun téléchargement en cours", noneText: "Ce qui est lancé depuis le site apparaît ici.",
	emptyHist: "Rien ces 30 derniers jours", library: "Bibliothèque", account: "Compte", size: "Taille",
	pauseAll: "Tout mettre en pause", resumeAll: "Tout reprendre", pause: "Pause", resume: "Reprendre", cancel: "Annuler",
	retry: "Relancer", forget: "Effacer de l'historique",
	cancelAsk: "Annuler ce téléchargement ? Ce qui est déjà téléchargé est effacé.",
	forgetAsk: "Effacer cette ligne de l'historique ? Un fichier importé reste dans sa bibliothèque.",
	done:      "Terminé", failed: "Échec", unknown: "erreur inconnue",
	paused: "Mis en pause", resumed: "Repris", cancelled: "Annulé", forgotten: "Effacé de l'historique",
	states: map[State]string{Queued: "En attente", Caching: "Mise en cache chez le débrideur", Downloading: "Téléchargement",
		Paused: "En pause", Importing: "Import dans la bibliothèque", Extracting: "Extraction de l'archive"},
	fileOf: "fichier %d sur %d", files: "%d fichiers",
	slowed: "Ralenti : quelqu'un regarde",
	choice: "Film ou série ? À vous de dire", isFilm: "C'est un film", isSeries: "C'est une série", classified: "Rangé, le téléchargement reprend",
	withTMDB: "Avec l'ID TMDB", tmdbLabel: "ID TMDB (facultatif)", tmdbHelp: "Le numéro de la fiche, ou son lien themoviedb.org. Vide : ProtoFlix cherche seul.",
	kindLabel: "C'est", film: "Un film", series: "Une série", file: "Ranger",
	albumChoice: "Quel album ? À vous de dire", nameAlbum: "Indiquer l'album", artistLabel: "Artiste",
	artistHelp: "Vide : « Artiste inconnu ».", albumLabel: "Album",
	month: [12]string{"janv.", "févr.", "mars", "avr.", "mai", "juin", "juil.", "août", "sept.", "oct.", "nov.", "déc."},
}

var en = words{
	title: "Downloads", yours: "Yours", everyone: "All accounts", active: "Active", waiting: "Waiting", rate: "Speed",
	mine: "Mine", all: "All accounts", current: "Active", history: "History", last30: "Last 30 days",
	noneTitle: "No download in progress", noneText: "What is started from the site shows here.",
	emptyHist: "Nothing in the last 30 days", library: "Library", account: "Account", size: "Size",
	pauseAll: "Pause all", resumeAll: "Resume all", pause: "Pause", resume: "Resume", cancel: "Cancel", retry: "Retry",
	forget: "Remove from history", cancelAsk: "Cancel this download? What was downloaded is erased.",
	forgetAsk: "Remove this line from the history? An imported file stays in its library.",
	done:      "Done", failed: "Failed", unknown: "unknown error",
	paused: "Paused", resumed: "Resumed", cancelled: "Cancelled", forgotten: "Removed from the history",
	states: map[State]string{Queued: "Waiting", Caching: "Caching at the debrid service", Downloading: "Downloading",
		Paused: "Paused", Importing: "Importing into the library", Extracting: "Extracting the archive"},
	fileOf: "file %d of %d", files: "%d files",
	slowed: "Slowed down: someone is watching",
	choice: "Film or series? Your call", isFilm: "It's a film", isSeries: "It's a series", classified: "Filed, the download resumes",
	withTMDB: "With the TMDB id", tmdbLabel: "TMDB id (optional)", tmdbHelp: "The page's number, or its themoviedb.org link. Empty: ProtoFlix searches on its own.",
	kindLabel: "It is", film: "A film", series: "A series", file: "File it",
	albumChoice: "Which album? Your call", nameAlbum: "Name the album", artistLabel: "Artist",
	artistHelp: "Empty: “Artiste inconnu”.", albumLabel: "Album",
	month: [12]string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"},
}

func wordsFor(locale string) *words {
	if isEnglish(locale) {
		return &en
	}
	return &fr
}

type obj = map[string]any

func invoke(action, downloadID, confirm string) obj {
	a := obj{"type": "invoke", "action": action}
	if downloadID != "" {
		a["params"] = obj{"id": downloadID}
	}
	if confirm != "" {
		a["confirm"], a["destructive"] = confirm, true
	}
	return a
}

// RenderFor builds the page for p: their downloads, or every account's for an
// administrator who asks (scope=all). Version 2 blocks; a client of version 1
// still gets the figures and the lists.
func (q *QueueSurface) RenderFor(ctx context.Context, p identity.Principal, r surfaces.Request) (json.RawMessage, error) {
	w := wordsFor(r.Locale)
	list, err := q.S.List(ctx, p)
	if err != nil {
		return nil, err
	}
	all := p.IsAdmin() && r.Params["scope"] == "all"
	var names map[id.ID]string
	if all && q.Accounts != nil {
		names = q.Accounts(ctx, p)
	}
	libs := map[id.ID]string{}
	libName := func(lib id.ID) string {
		if n, ok := libs[lib]; ok {
			return n
		}
		n := ""
		if l, err := q.S.o.Libraries.Get(ctx, p, lib); err == nil {
			n = l.Name
		}
		libs[lib] = n
		return n
	}

	now := q.S.now()
	var current, history []Download
	active, waiting, paused := 0, 0, 0
	var rate int64
	for _, d := range list {
		if !all && d.Owner != p.AccountID {
			continue
		}
		switch d.State {
		case Completed, Failed:
			if d.FinishedAt != nil && now.Sub(*d.FinishedAt) <= historyDays*24*time.Hour {
				history = append(history, d)
			}
		case Queued, Paused:
			waiting++
			if d.State == Paused {
				paused++
			}
			current = append(current, d)
		default:
			active++
			rate += d.RateBps
			current = append(current, d)
		}
	}
	sort.SliceStable(current, func(i, j int) bool { return current[i].CreatedAt.Before(current[j].CreatedAt) })
	sort.SliceStable(history, func(i, j int) bool { return history[i].FinishedAt.After(*history[j].FinishedAt) })
	if len(history) > historyMax {
		history = history[:historyMax]
	}

	sub := w.yours
	if all {
		sub = w.everyone
	}
	header := obj{"type": "header", "title": w.title, "subtitle": sub, "icon": "download", "accent": "teal"}
	var pageActions []any
	if active+waiting-paused > 0 {
		pageActions = append(pageActions, obj{"label": w.pauseAll, "icon": "pause", "action": invoke("pause_all", "", "")})
	}
	if paused > 0 {
		pageActions = append(pageActions, obj{"label": w.resumeAll, "icon": "play", "action": invoke("resume_all", "", "")})
	}
	if pageActions != nil {
		header["actions"] = pageActions
	}
	blocks := []any{header, obj{"type": "stats", "items": []any{
		obj{"id": "st_active", "label": w.active, "value": fmt.Sprint(active), "tone": "progress", "live": true},
		obj{"id": "st_waiting", "label": w.waiting, "value": fmt.Sprint(waiting), "tone": "neutral", "live": true},
		obj{"id": "st_rate", "label": w.rate, "value": speed(rate, r.Locale), "tone": "neutral", "live": true},
	}}}
	if p.IsAdmin() {
		selected := "mine"
		if all {
			selected = "all"
		}
		blocks = append(blocks, obj{"type": "tabs", "param": "scope", "selected": selected, "items": []any{
			obj{"value": "mine", "label": w.mine, "icon": "user"}, obj{"value": "all", "label": w.all, "icon": "users"}}})
	}
	meta := func(d Download) []any {
		var m []any
		if n := libName(d.Library); n != "" {
			m = append(m, obj{"label": w.library, "value": n, "icon": "folder"})
		}
		if all && names[d.Owner] != "" {
			m = append(m, obj{"label": w.account, "value": names[d.Owner], "icon": "user"})
		}
		if (d.State == Downloading || d.State == Extracting) && d.RateBps > 0 {
			m = append(m, obj{"label": w.rate, "value": speed(d.RateBps, r.Locale)})
		}
		if d.BytesTotal != nil {
			m = append(m, obj{"label": w.size, "value": size(*d.BytesTotal, r.Locale)})
		}
		return m
	}
	detail := func(d Download, first string) string { // what a version 1 client reads in one line
		parts := []string{first}
		if n := libName(d.Library); n != "" {
			parts = append(parts, n)
		}
		if all && names[d.Owner] != "" {
			parts = append(parts, names[d.Owner])
		}
		return strings.Join(parts, " · ")
	}

	// picture: the work's, once its file is filed; before, what its name said.
	picture := func(d Download, row obj) {
		url := ""
		if d.State == Completed && q.S.o.WorkOf != nil {
			if w, ok, err := q.S.workOf(ctx, d); err == nil && ok && !w.Gone {
				url = w.Image
			}
		}
		if g := q.S.View(d).Guess; url == "" && g != nil {
			url = g.Backdrop
			if url == "" {
				url = g.Image
			}
		}
		if url != "" {
			row["image"] = obj{"url": url}
		}
	}

	var rows []any
	for _, d := range current {
		did := id.Encode(id.Download, d.ID)
		state := w.states[d.State]
		if d.ErrCode == needsChoiceCode {
			state = w.choice
		}
		if d.ErrCode == needsAlbumCode {
			state = w.albumChoice
		}
		if q.S.slowed(d) {
			state += " · " + w.slowed
		}
		if n, ok := q.S.extracting.Load(d.ID); ok && d.State == Extracting {
			state += " : " + fmt.Sprintf(w.fileOf, min(d.ImportDone+1, n.(int)), n.(int))
		}
		row := obj{"id": did, "title": d.Name, "detail": detail(d, state), "live": true}
		if m := meta(d); m != nil {
			row["meta"] = m
		}
		picture(d, row)
		switch d.State {
		case Paused:
			row["tone"] = "warning"
		case Queued:
			row["tone"] = "neutral"
		default:
			row["tone"] = "progress"
		}
		pct := ""
		if d.BytesTotal != nil && *d.BytesTotal > 0 {
			row["progress"] = ratio(float64(d.BytesDone) / float64(*d.BytesTotal))
			pct = fmt.Sprintf("%d %%", int(math.Round(row["progress"].(float64)*100)))
			if d.RateBps > 0 && (d.State == Downloading || d.State == Extracting) {
				left := remaining((*d.BytesTotal - d.BytesDone) / d.RateBps)
				row["value"], pct = left, pct+" · "+left
			}
		} else if d.CachedRatio != nil {
			row["progress"] = ratio(*d.CachedRatio)
			pct = fmt.Sprintf("%d %%", int(math.Round(row["progress"].(float64)*100)))
		}
		if pct != "" {
			row["progress_label"] = pct
		}
		var acts []any
		switch {
		case d.ErrCode == needsChoiceCode:
			acts = append(acts, obj{"label": w.isFilm, "icon": "film", "action": invoke("classify_movie", did, "")},
				obj{"label": w.isSeries, "icon": "tv", "action": invoke("classify_series", did, "")},
				obj{"label": w.withTMDB, "icon": "search", "action": invoke("classify_ask", did, "")})
		case d.ErrCode == needsAlbumCode:
			acts = append(acts, obj{"label": w.nameAlbum, "icon": "music", "action": invoke("album_ask", did, "")})
		case d.State == Paused:
			acts = append(acts, obj{"label": w.resume, "icon": "play", "action": invoke("resume", did, "")})
		case d.State == Queued || d.State == Caching || d.State == Downloading || d.State == Extracting:
			acts = append(acts, obj{"label": w.pause, "icon": "pause", "action": invoke("pause", did, "")})
		}
		if d.State != Importing {
			acts = append(acts, obj{"label": w.cancel, "icon": "x", "action": invoke("cancel", did, w.cancelAsk)})
		}
		if acts != nil {
			row["actions"] = acts
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		blocks = append(blocks, obj{"type": "section", "title": w.current,
			"blocks": []any{obj{"type": "empty", "title": w.noneTitle, "text": w.noneText}}})
	} else {
		blocks = append(blocks, obj{"type": "section", "title": w.current, "blocks": []any{obj{"type": "list", "items": rows}}})
	}

	rows = nil
	for _, d := range history {
		did := id.Encode(id.Download, d.ID)
		when := fmt.Sprintf("%d %s", d.FinishedAt.Local().Day(), w.month[d.FinishedAt.Local().Month()-1])
		row := obj{"id": did, "title": d.Name}
		acts := []any{obj{"label": w.forget, "icon": "trash-2", "action": invoke("forget", did, w.forgetAsk)}}
		if d.State == Completed {
			first := w.done + " · " + when
			if d.ImportDone > 1 {
				first += " · " + fmt.Sprintf(w.files, d.ImportDone)
			}
			if d.BytesTotal != nil {
				first += " · " + size(*d.BytesTotal, r.Locale)
			}
			row["detail"], row["tone"] = detail(d, first), "ok"
		} else {
			why := d.ErrMsg
			if why == "" {
				why = w.unknown
			}
			row["detail"], row["tone"] = detail(d, w.failed+" · "+when+" : "+why), "error"
			acts = append([]any{obj{"label": w.retry, "icon": "refresh-cw", "action": invoke("retry", did, "")}}, acts...)
		}
		if m := meta(d); m != nil {
			row["meta"] = m
		}
		picture(d, row)
		row["actions"] = acts
		rows = append(rows, row)
	}
	hist := []any{obj{"type": "empty", "title": w.emptyHist}}
	if len(rows) > 0 {
		hist = []any{obj{"type": "list", "items": rows}}
	}
	blocks = append(blocks, obj{"type": "section", "title": w.history, "subtitle": w.last30, "blocks": hist})
	return json.Marshal(obj{"title": w.title, "blocks": blocks})
}

// ActionFor runs what a row or the page offers, with p's own rights: the
// service refuses what p may not do, as from the site.
func (q *QueueSurface) ActionFor(ctx context.Context, p identity.Principal, r surfaces.Request, action string, values map[string]any) (json.RawMessage, error) {
	w := wordsFor(r.Locale)
	toast := func(text string) (json.RawMessage, error) {
		return json.Marshal(obj{"type": "toast", "text": text, "tone": "ok"})
	}
	switch action {
	case "pause_all":
		if err := q.S.PauseAll(ctx, p, p.AccountID); err != nil {
			return nil, err
		}
		return toast(w.paused)
	case "resume_all":
		if err := q.S.ResumeAll(ctx, p, p.AccountID); err != nil {
			return nil, err
		}
		return toast(w.resumed)
	}
	did, err := id.Decode(id.Download, r.Params["id"])
	if err != nil {
		return nil, errNotFound
	}
	switch action {
	case "pause":
		_, err = q.S.Pause(ctx, p, did)
		if err == nil {
			return toast(w.paused)
		}
	case "resume", "retry":
		_, err = q.S.Resume(ctx, p, did)
		if err == nil {
			return toast(w.resumed)
		}
	case "classify_movie", "classify_series":
		_, err = q.S.Classify(ctx, p, did, map[string]string{"classify_movie": "movie", "classify_series": "series"}[action], "")
		if err == nil {
			return toast(w.classified)
		}
	case "classify_ask":
		// Film or series, and the TMDB id if one wants to give it: an empty field is skipped.
		return json.Marshal(obj{"type": "form", "form": obj{"type": "form", "id": "classify", "fields": []any{
			obj{"key": "kind", "label": w.kindLabel, "type": "choice", "value": "movie", "required": true,
				"choices": []any{obj{"value": "movie", "label": w.film}, obj{"value": "series", "label": w.series}}},
			obj{"key": "tmdb", "label": w.tmdbLabel, "help": w.tmdbHelp, "type": "text", "max_length": 120},
		}, "submit": obj{"label": w.file, "action": invoke("classify", r.Params["id"], "")}}})
	case "classify":
		kind, _ := values["kind"].(string)
		tmdb, _ := values["tmdb"].(string)
		_, err = q.S.Classify(ctx, p, did, kind, tmdb)
		if err == nil {
			return toast(w.classified)
		}
	case "album_ask":
		// The artist and the album, proposed from the tracks' tags and the name.
		d, err := q.S.mine(ctx, p, did)
		if err != nil {
			return nil, err
		}
		h := q.S.albumProposal(d)
		artist, album := h.Artist, h.Album
		return json.Marshal(obj{"type": "form", "form": obj{"type": "form", "id": "album", "fields": []any{
			obj{"key": "artist", "label": w.artistLabel, "help": w.artistHelp, "type": "text", "value": artist, "max_length": maxAlbumName},
			obj{"key": "album", "label": w.albumLabel, "type": "text", "value": album, "required": true, "max_length": maxAlbumName},
		}, "submit": obj{"label": w.file, "action": invoke("album", r.Params["id"], "")}}})
	case "album":
		artist, _ := values["artist"].(string)
		album, _ := values["album"].(string)
		_, err = q.S.ClassifyAlbum(ctx, p, did, artist, album)
		if err == nil {
			return toast(w.classified)
		}
	case "cancel", "forget":
		err = q.S.Delete(ctx, p, did)
		if err == nil && action == "cancel" {
			return toast(w.cancelled)
		}
		if err == nil {
			return toast(w.forgotten)
		}
	default:
		return nil, surfaces.ErrNotFound
	}
	return nil, err
}

// ratio is a progress from 0 to 1, to a thousandth: enough for any bar.
func ratio(f float64) float64 { return math.Round(min(1, max(0, f))*1000) / 1000 }

func isEnglish(locale string) bool { return strings.HasPrefix(strings.ToLower(locale), "en") }

// size writes bytes as people read them: "22,5 Go", "740 Mo".
func size(b int64, locale string) string {
	units := []string{"Ko", "Mo", "Go", "To"}
	if isEnglish(locale) {
		units = []string{"KB", "MB", "GB", "TB"}
	}
	f, u := float64(b)/1024, 0
	for f >= 1024 && u < len(units)-1 {
		f, u = f/1024, u+1
	}
	s := fmt.Sprintf("%.1f", f)
	if f >= 100 {
		s = fmt.Sprintf("%.0f", f)
	}
	s = strings.TrimSuffix(s, ".0")
	if !isEnglish(locale) {
		s = strings.Replace(s, ".", ",", 1)
	}
	return s + " " + units[u]
}

func speed(bps int64, locale string) string {
	if bps <= 0 {
		return "—"
	}
	return size(bps, locale) + "/s"
}

func remaining(seconds int64) string {
	switch {
	case seconds < 60:
		return "< 1 min"
	case seconds < 3600:
		return fmt.Sprintf("%d min", seconds/60)
	default:
		return fmt.Sprintf("%d h %02d", seconds/3600, seconds%3600/60)
	}
}
