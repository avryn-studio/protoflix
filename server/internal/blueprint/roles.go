package blueprint

import "slices"

// The roles a graph may take: the server's own requests, as it makes them to a
// module in Go (docs/design/etude-tout-en-graphe.md). Each request starts one
// event, whose outputs are the request's fields; the server checks the answer
// the same way, whoever gives it.

// Roles.
const (
	RoleSearch    = "search"    // the search of the downloads page (indexsearch)
	RoleTransfer  = "transfer"  // a download client the administrator runs (transfer)
	RoleDebrid    = "debrid"    // a debrid service (debrid/remote)
	RoleSubtitles = "subtitles" // a source of subtitles (subtitles)
	RoleMetadata  = "metadata"  // the source of films and series, by TMDB's ids (metadata/remote)
	RoleDownloads = "downloads" // the routes and names of downloads (downloads.policy)
	RoleMusic     = "music"     // the source of albums, by MusicBrainz's ids (metadata/remote)
	RoleTV        = "tv"        // a source of TV channels (livetv, as a playlist)
	// RoleRecordings: the recordings of that source (a box's), with the role tv.
	RoleRecordings = "recordings"
)

// RoleEvent ties a request of the server to the event that answers it.
type RoleEvent struct {
	Method string // the request, as the protocol names it
	Event  string // the card that starts its run
	Role   string
}

var roleEvents = []RoleEvent{
	{"search.query", "event.search", RoleSearch},
	{"transfer.add", "event.transfer_add", RoleTransfer},
	{"transfer.status", "event.transfer_status", RoleTransfer},
	{"debrid.connect", "event.debrid_connect", RoleDebrid},
	{"debrid.unlock", "event.debrid_unlock", RoleDebrid},
	{"debrid.submit", "event.debrid_submit", RoleDebrid},
	{"debrid.torrent", "event.debrid_torrent", RoleDebrid},
	{"subtitles.search", "event.subtitles_search", RoleSubtitles},
	{"subtitles.fetch", "event.subtitles_fetch", RoleSubtitles},
	{"metadata.search", "event.metadata_search", RoleMetadata},
	{"metadata.details", "event.metadata_details", RoleMetadata},
	{"metadata.season", "event.metadata_season", RoleMetadata},
	{"metadata.find", "event.metadata_find", RoleMetadata},
	{"metadata.images", "event.metadata_images", RoleMetadata},
	{"metadata.image", "event.metadata_image", RoleMetadata},
	{"metadata.videos", "event.metadata_videos", RoleMetadata},
	{"downloads.route", "event.downloads_route", RoleDownloads},
	{"music.search", "event.music_search", RoleMusic},
	{"music.cover", "event.music_cover", RoleMusic},
	{"tv.channels", "event.tv_channels", RoleTV},
	{"tv.recordings", "event.tv_recordings", RoleRecordings},
	{"tv.recording", "event.tv_recording", RoleRecordings},
}

// EventOfMethod gives the event that answers a request of the server.
func EventOfMethod(method string) (string, bool) {
	for _, r := range roleEvents {
		if r.Method == method {
			return r.Event, true
		}
	}
	return "", false
}

// MethodOfEvent gives the request of the server an event answers.
func MethodOfEvent(kind string) (string, bool) {
	for _, r := range roleEvents {
		if r.Event == kind {
			return r.Method, true
		}
	}
	return "", false
}

// RoleOfEvent gives the role an event belongs to, "" for another event.
func RoleOfEvent(kind string) string {
	for _, r := range roleEvents {
		if r.Event == kind {
			return r.Role
		}
	}
	return ""
}

// roleEventsOf lists the events a role must all answer.
func roleEventsOf(role string) []string {
	var out []string
	for _, r := range roleEvents {
		if r.Role == role {
			out = append(out, r.Event)
		}
	}
	return out
}

// RefusalCodes are the refusals a role may give, by role: the server reads
// them as a module in Go gives them ("" when the role has none of its own).
var RefusalCodes = map[string]map[string]string{
	RoleTransfer: {"refused": "client_refused", "unavailable": "client_unavailable"},
	RoleDebrid: {"refused": "debrid_refused", "unavailable": "debrid_unavailable", "bad_credentials": "debrid_bad_credentials",
		"token_expired": "debrid_token_expired", "not_premium": "debrid_not_premium"},
	// The server reads a subtitles refusal by its reason: the day's quota spent,
	// too many requests, the account refused.
	RoleSubtitles: {"refused": "subtitles_refused", "unavailable": "unavailable", "quota": "subtitles_refused", "busy": "subtitles_refused",
		"login": "subtitles_refused"},
	RoleMetadata: {"not_found": "metadata_not_found", "unauthorized": "metadata_unauthorized", "unavailable": "unavailable"},
	RoleMusic:    {"not_found": "metadata_not_found", "unavailable": "unavailable"},
}

// RefusalReasons are the kinds that go to the server as a reason too.
var RefusalReasons = map[string]bool{"quota": true, "busy": true, "login": true}

// refusalKinds are the kinds the refusal card offers.
var refusalKinds = []string{"refused", "unavailable", "bad_credentials", "token_expired", "not_premium", "quota", "busy", "login", "not_found", "unauthorized"}

func isRoleEvent(kind string) bool { return RoleOfEvent(kind) != "" }

func roleEventKinds() []string {
	out := make([]string, 0, len(roleEvents))
	for _, r := range roleEvents {
		if !slices.Contains(out, r.Event) {
			out = append(out, r.Event)
		}
	}
	return out
}
