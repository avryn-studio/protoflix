package httpapi

import (
	"net/http"
	"os"
	"regexp"
	"strings"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/downloads"
	"protoflix/server/internal/downloads/ytmusicwire"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/apierror"
	"protoflix/server/internal/playback"
)

// ytmusicAPI is the YouTube part of the music page (ADR 0051), for the
// accounts that may download. What the module's YouTube account listens to
// drives it for the administrator it belongs to only; each account may link
// its own YouTube account for its own suggestions (ADR 0059). The others
// get a search, the public pages, and suggestions from what they play here.
type ytmusicAPI struct {
	*authAPI
	dl    *downloads.Service
	music *catalog.Service
	play  *playback.Service // optional: a passing song shows among the sessions
}

func (a *ytmusicAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/music/youtube", a.authed(a.allowed(a.handleHome)))
	mux.HandleFunc("GET /api/v1/music/youtube/search", a.authed(a.allowed(a.handleSearch)))
	mux.HandleFunc("GET /api/v1/music/youtube/pages/{pageId}", a.authed(a.allowed(a.handlePage)))
	mux.HandleFunc("POST /api/v1/music/youtube/passing/{videoId}", a.authed(a.allowed(a.handlePassing)))
	mux.HandleFunc("GET /api/v1/music/youtube/passing/{videoId}/audio", a.authed(a.allowed(a.handlePassingAudio)))
	mux.HandleFunc("GET /api/v1/music/youtube/follows", a.authed(a.allowed(a.handleFollows)))
	mux.HandleFunc("PUT /api/v1/music/youtube/follows/{pageId}", a.authed(a.allowed(a.handleFollow)))
	mux.HandleFunc("DELETE /api/v1/music/youtube/follows/{pageId}", a.authed(a.allowed(a.handleUnfollow)))
	mux.HandleFunc("GET /api/v1/music/youtube/lyrics/{videoId}", a.authed(a.allowed(a.handleLyrics)))
	mux.HandleFunc("GET /api/v1/music/youtube/link", a.authed(a.allowed(a.handleLink(ytmusicwire.LinkStatus))))
	mux.HandleFunc("POST /api/v1/music/youtube/link", a.authed(a.allowed(a.handleLink(ytmusicwire.LinkStart))))
	mux.HandleFunc("DELETE /api/v1/music/youtube/link", a.authed(a.allowed(a.handleLink(ytmusicwire.LinkUnlink))))
}

// handleLink: the account's own YouTube account, linked by a code typed on
// google.com/device, for its suggestions only (ADR 0059). Read-only: nothing
// is written to it, and the sound still comes through the module's own.
func (a *ytmusicAPI) handleLink(action string) func(http.ResponseWriter, *http.Request, identity.Principal) {
	return func(w http.ResponseWriter, r *http.Request, p identity.Principal) {
		st, err := a.dl.YouTubeLink(r.Context(), p.AccountID, action)
		if err != nil {
			a.writeError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, st)
	}
}

// allowed: administrators, and the adult accounts that may download (what
// YouTube holds has no age rating, as live TV).
func (a *ytmusicAPI) allowed(h func(http.ResponseWriter, *http.Request, identity.Principal)) func(http.ResponseWriter, *http.Request, identity.Principal) {
	return func(w http.ResponseWriter, r *http.Request, p identity.Principal) {
		if !p.IsAdmin() && (!p.Policy.DownloadsAllowed || p.Role == identity.RoleChild) {
			writeProblem(w, r, apierror.New(http.StatusForbidden, apierror.CodeForbidden, "accounts that may download only"))
			return
		}
		h(w, r, p)
	}
}

func (a *ytmusicAPI) handleHome(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	in := ytmusicwire.HomeRequest{Fresh: r.URL.Query().Get("fresh") == "1", Guest: !p.IsAdmin(),
		Viewer: a.dl.YouTubeViewer(r.Context(), p.AccountID)}
	// The artists this account played here last, as seeds next to YouTube's.
	if a.music != nil {
		if recent, err := a.music.RecentlyPlayed(r.Context(), p, 40); err == nil {
			seen := map[string]bool{}
			for _, al := range recent {
				name := strings.TrimSpace(al.Artist.Name)
				if name != "" && !seen[strings.ToLower(name)] && len(in.Artists) < 20 {
					seen[strings.ToLower(name)] = true
					in.Artists = append(in.Artists, name)
				}
			}
		}
	}
	// The songs already here: suggestions are for others.
	if a.music != nil {
		if have, err := a.music.YouTubeVideosHeld(r.Context(), p, 5000); err == nil {
			in.Have = have
		}
	}
	var out ytmusicwire.Home
	if err := a.dl.YouTubeMusic(r.Context(), ytmusicwire.MethodHome, in, &out); err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *ytmusicAPI) handleSearch(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" || len(q) > 200 {
		writeProblem(w, r, badRequest("q: 1 to 200 characters"))
		return
	}
	var out []ytmusicwire.Shelf
	if err := a.dl.YouTubeMusic(r.Context(), ytmusicwire.MethodSearch, ytmusicwire.SearchRequest{Query: q}, &out); err != nil {
		a.writeError(w, r, err)
		return
	}
	if out == nil {
		out = []ytmusicwire.Shelf{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"shelves": out})
}

func (a *ytmusicAPI) handlePage(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	pid := r.PathValue("pageId")
	if len(pid) > 64 {
		writeProblem(w, r, badRequest("pageId: 64 characters at most"))
		return
	}
	var out ytmusicwire.Page
	if err := a.dl.YouTubeMusic(r.Context(), ytmusicwire.MethodPage, ytmusicwire.PageRequest{ID: pid, Guest: !p.IsAdmin(),
		Viewer: a.dl.YouTubeViewer(r.Context(), p.AccountID)}, &out); err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// handlePassing brings a song the chaining plays here without keeping it
// (ADR 0051), or says how far it is: ask again until "ready".
func (a *ytmusicAPI) handlePassing(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	st, err := a.dl.Passage(r.PathValue("videoId"))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// handleFollows lists the playlists this account follows (V2 plan).
func (a *ytmusicAPI) handleFollows(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	fs, err := a.dl.Follows(r.Context(), p)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	if fs == nil {
		fs = []downloads.Follow{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"follows": fs})
}

// handleFollow follows a playlist: its songs come into the library, then its
// new ones as they appear.
func (a *ytmusicAPI) handleFollow(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	f, err := a.dl.FollowPlaylist(r.Context(), p, r.PathValue("pageId"))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, f)
}

// handleUnfollow stops following; what came stays.
func (a *ytmusicAPI) handleUnfollow(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if err := a.dl.Unfollow(r.Context(), p, r.PathValue("pageId")); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleLyrics: the words YouTube Music shows for a song; 404 without them,
// 501 from a module before 1.0.11.
func (a *ytmusicAPI) handleLyrics(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	v := r.PathValue("videoId")
	if !ytVideo.MatchString(v) {
		writeProblem(w, r, badRequest("videoId: a YouTube video id"))
		return
	}
	var out ytmusicwire.Lyrics
	if err := a.dl.YouTubeMusic(r.Context(), ytmusicwire.MethodLyrics, ytmusicwire.LyricsRequest{Video: v}, &out); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=86400")
	writeJSON(w, http.StatusOK, out)
}

var ytVideo = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

// handlePassingAudio serves a passing song's Ogg Opus file, with ranges.
func (a *ytmusicAPI) handlePassingAudio(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	path, ok := a.dl.PassageFile(r.PathValue("videoId"))
	if !ok {
		writeProblem(w, r, apierror.New(http.StatusNotFound, apierror.CodeNotFound, "not here: ask POST …/passing/{videoId} first"))
		return
	}
	f, err := os.Open(path)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	if a.play != nil {
		id := r.PathValue("videoId")
		if song, ok := a.dl.PassageSongOf(r.Context(), id); ok {
			if a.play.Listen(r.Context(), p, playback.Listening{Key: id, Title: song.Title, Artist: song.Artist, Duration: song.Duration,
				Codec: song.Codec, Channels: song.Channels, Image: "https://i.ytimg.com/vi/" + id + "/hqdefault.jpg"}) {
				// A new listen: the third in a month keeps the song.
				a.dl.PassagePlayed(r.Context(), p, id)
			}
		}
	}
	w.Header().Set("Content-Type", "audio/ogg")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeContent(w, r, "", st.ModTime(), f)
}
