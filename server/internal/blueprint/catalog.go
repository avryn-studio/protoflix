package blueprint

import (
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
)

// The cards of version 1 (ADR 0038, « Les cartes »).

func init() {
	addEvents()
	addFlow()
	addData()
	addNetwork()
	addStorage()
	addSettings()
	addInterface()
	addFunctions()
}

// Outputs of the surface events: what the server gives, never the account.
var surfaceOutputs = pins(pin("params", Record), pin("item", Item), pin("position_ms", Number), pin("locale", Text), pin("audience", Text))

func addEvents() {
	add(&Card{Kind: "event.surface_render", Family: FamilyEvent, Event: true, Only: "main",
		Label:  l("À l'affichage d'une surface", "When a surface is shown"),
		Help:   l("Se termine par « Rendre une page ».", "Ends with “Return a page”."),
		Config: []ConfigField{{Name: "surface", Kind: "name", Required: true}}, Outputs: surfaceOutputs, ExecOuts: execs("then")})
	add(&Card{Kind: "event.surface_action", Family: FamilyEvent, Event: true, Only: "main",
		Label:   l("À une action de surface", "When a surface action runs"),
		Help:    l("Se termine par un résultat d'action : message, relecture, page, œuvre ou formulaire.", "Ends with an action result."),
		Config:  []ConfigField{{Name: "surface", Kind: "name", Required: true}, {Name: "action", Kind: "name", Required: true}},
		Outputs: append(append([]Pin{}, surfaceOutputs...), pin("values", Record)), ExecOuts: execs("then")})
	add(&Card{Kind: "event.settings_changed", Family: FamilyEvent, Event: true, Only: "main",
		Label: l("Au changement des réglages", "When the settings change"), ExecOuts: execs("then")})
	add(&Card{Kind: "event.timer", Family: FamilyEvent, Event: true, Only: "main",
		Label:  l("À intervalle régulier", "Every so often"),
		Help:   l("Toutes les 15 minutes au moins.", "Every 15 minutes at least."),
		Config: []ConfigField{{Name: "every_min", Kind: "int", Required: true, Min: 15, Max: 10080}}, ExecOuts: execs("then")})
	add(&Card{Kind: "event.check", Family: FamilyEvent, Event: true, Only: "main",
		Label:    l("À la vérification du module", "When the module is checked"),
		Help:     l("Se termine par « Rendre l'état ». Sans elle, le module est en bon état.", "Ends with “Return the state”."),
		ExecOuts: execs("then")})

	// The roles: the server's own requests, as it makes them to a module in Go.
	add(&Card{Kind: "event.search", Family: FamilyEvent, Event: true, Only: "main",
		Label: l("À une recherche", "When a search is made"),
		Help: l("La recherche de la page des téléchargements : le texte cherché. Se termine par « Rendre des résultats ». En 45 s au plus.",
			"The search of the downloads page: the text searched. Ends with “Return results”. 45 s at most."),
		Outputs: pins(pin("query", Text)), ExecOuts: execs("then")})

	// A download client the administrator runs (Transmission, qBittorrent…).
	add(&Card{Kind: "event.transfer_add", Family: FamilyEvent, Event: true, Only: "main",
		Label: l("À un ajout au client", "When a torrent is added to the client"),
		Help: l("Le serveur confie un lien magnet au client. Se termine par « Rendre l'état du transfert » (avec sa référence), ou par un refus. En 60 s au plus.",
			"The server hands a magnet to the client. Ends with “Return the transfer's state” (with its reference), or a refusal. 60 s at most."),
		Outputs: pins(pin("magnet", Text)), ExecOuts: execs("then")})
	add(&Card{Kind: "event.transfer_status", Family: FamilyEvent, Event: true, Only: "main",
		Label: l("Au suivi d'un transfert", "When a transfer is followed"),
		Help: l("Le serveur demande où en est le transfert de cette référence. Les fichiers sont donnés quand tout est fini.",
			"The server asks how the transfer of this reference stands. The files are given once all is done."),
		Outputs: pins(pin("ref", Text)), ExecOuts: execs("then")})
	// A debrid service: the server keeps the token, the graph never does.
	add(&Card{Kind: "event.debrid_connect", Family: FamilyEvent, Event: true, Only: "main",
		Label: l("À la connexion au débrideur", "When the debrid account is linked"),
		Help: l("L'administrateur relie son compte : identifiant et mot de passe. Se termine par « Rendre le compte » avec le jeton que le serveur gardera, chiffré.",
			"The administrator links an account. Ends with “Return the account” and the token the server keeps, sealed."),
		Outputs: pins(pin("login", Text), pin("password", Secret)), ExecOuts: execs("then")})
	add(&Card{Kind: "event.debrid_unlock", Family: FamilyEvent, Event: true, Only: "main",
		Label: l("À un lien à débrider", "When a link is to be unlocked"),
		Help: l("Un lien d'hébergeur : se termine par « Rendre le lien direct », que le serveur télécharge lui-même.",
			"A host's link: ends with “Return the direct link”, which the server downloads itself."),
		Outputs: pins(pin("token", Secret), pin("link", Text)), ExecOuts: execs("then")})
	add(&Card{Kind: "event.debrid_submit", Family: FamilyEvent, Event: true, Only: "main",
		Label:   l("À un torrent envoyé au débrideur", "When a torrent is sent to the debrid service"),
		Outputs: pins(pin("token", Secret), pin("magnet", Text)), ExecOuts: execs("then")})
	add(&Card{Kind: "event.debrid_torrent", Family: FamilyEvent, Event: true, Only: "main",
		Label:   l("Au suivi d'un torrent débridé", "When a debrid torrent is followed"),
		Outputs: pins(pin("token", Secret), pin("ref", Text)), ExecOuts: execs("then")})

	// A source of subtitles: the server asks for a work, then for one file.
	add(&Card{Kind: "event.subtitles_search", Family: FamilyEvent, Event: true, Only: "main",
		Label: l("À une recherche de sous-titres", "When subtitles are searched"),
		Help: l("Pour un film (kind « movie ») ou un épisode (« episode ») : ses identifiants, son titre, son année, les langues voulues (codes à deux lettres), l'empreinte du fichier. Se termine par « Rendre des sous-titres ». En 45 s au plus.",
			"For a film or an episode: its ids, title, year, the languages wanted, the file's hash. Ends with “Return subtitles”. 45 s at most."),
		Outputs: pins(pin("kind", Text), pin("title", Text), pin("year", Number), pin("imdb_id", Text), pin("tmdb_id", Text), pin("parent_imdb_id", Text),
			pin("parent_tmdb_id", Text), pin("season", Number), pin("episode", Number), pin("languages", ListOf(Text)), pin("moviehash", Text), pin("file_name", Text)),
		ExecOuts: execs("then")})
	add(&Card{Kind: "event.subtitles_fetch", Family: FamilyEvent, Event: true, Only: "main",
		Label: l("À un sous-titre demandé", "When a subtitle is asked for"),
		Help: l("L'identifiant d'un résultat de la recherche. Se termine par « Rendre le fichier de sous-titres » : le serveur le vérifie et le garde.",
			"The id of a search result. Ends with “Return the subtitle file”: the server checks it and keeps it."),
		Outputs: pins(pin("id", Text)), ExecOuts: execs("then")})

	// The source of films and series: TMDB's ids, whatever service is asked.
	work := func(kind, fr, en, help string, out ...Pin) {
		add(&Card{Kind: kind, Family: FamilyEvent, Event: true, Only: "main", Label: l(fr, en),
			Help: l(help+" Les identifiants sont ceux de TMDB, que le catalogue garde. En 45 s au plus.", help), Outputs: out, ExecOuts: execs("then")})
	}
	work("event.metadata_search", "À une recherche de fiche", "When a work is searched",
		"Un film (kind « movie ») ou une série (« series »), par son titre et son année. Se termine par « Rendre des candidats ».",
		pin("kind", Text), pin("title", Text), pin("year", Number))
	work("event.metadata_details", "Au détail d'une fiche", "When a work's details are asked",
		"La fiche complète : titres, résumé, âge, genres, identifiants, images, distribution, saga. Se termine par « Rendre la fiche ».",
		pin("kind", Text), pin("id", Text))
	work("event.metadata_season", "À une saison", "When a season is asked",
		"Une saison d'une série : ses épisodes. Se termine par « Rendre la saison ».", pin("series_id", Text), pin("number", Number))
	work("event.metadata_find", "À une fiche cherchée par un autre identifiant", "When a work is found by another id",
		"Un identifiant IMDb ou TVDB (provider « imdb », « tvdb »), d'un NFO : l'identifiant de la fiche, ou rien. Se termine par « Rendre l'identifiant trouvé ».",
		pin("kind", Text), pin("provider", Text), pin("id", Text))
	work("event.metadata_images", "Aux images d'une fiche", "When a work's images are listed",
		"Affiches, fonds et logos qu'elle pourrait montrer. Se termine par « Rendre des images ».", pin("kind", Text), pin("id", Text))
	work("event.metadata_image", "À une image demandée", "When an image is asked",
		"Une image, par son chemin et sa taille (w500, original…). Se termine par « Rendre l'image » : le serveur vérifie que c'en est une, et la garde en cache.",
		pin("path", Text), pin("size", Text))
	work("event.metadata_videos", "Aux bandes-annonces d'une fiche", "When a work's trailers are asked",
		"Les bandes-annonces et teasers sur YouTube. Se termine par « Rendre des vidéos ».", pin("kind", Text), pin("id", Text))

	// The policy of downloads: the route a link takes, and its first name.
	add(&Card{Kind: "event.downloads_route", Family: FamilyEvent, Event: true, Only: "main",
		Label: l("Au choix d'une route de téléchargement", "When a download's route is chosen"),
		Help: l("Un lien (kind « url ») ou un magnet (« magnet ») ajouté sans route choisie, et ce qui est possible : un débrideur relié, ce que l'administrateur lui confie, un client. « hoster » dit que le débrideur compte la machine du lien parmi les hébergeurs qu'il débride. Se termine par « Rendre la route » : direct, debrid ou client. Le serveur garde toutes ses vérifications, et décide lui-même si le graphe ne répond pas en 10 s.",
			"A link or a magnet added without a route, and what is possible. Ends with “Return the route”."),
		Outputs:  pins(pin("kind", Text), pin("source", Text), pin("debrid", Bool), pin("route_torrents", Bool), pin("route_hosters", Bool), pin("client", Bool), pin("hoster", Bool)),
		ExecOuts: execs("then")})

	// The source of albums: MusicBrainz's ids, which the catalogue keeps.
	add(&Card{Kind: "event.music_search", Family: FamilyEvent, Event: true, Only: "main",
		Label: l("À une recherche d'album", "When an album is searched"),
		Help: l("Un album et son artiste, d'une bibliothèque de musique. Se termine par « Rendre des parutions ». En 45 s au plus.",
			"An album and its artist. Ends with “Return releases”. 45 s at most."),
		Outputs: pins(pin("album", Text), pin("artist", Text)), ExecOuts: execs("then")})
	add(&Card{Kind: "event.music_cover", Family: FamilyEvent, Event: true, Only: "main",
		Label: l("À une pochette demandée", "When a cover is asked"),
		Help: l("Une parution (kind « release ») ou un groupe de parutions (« release-group »), par son identifiant. Se termine par « Rendre la pochette » : le serveur vérifie que c'est une image.",
			"A release or a release group, by its id. Ends with “Return the cover”."),
		Outputs: pins(pin("kind", Text), pin("id", Text)), ExecOuts: execs("then")})

	// A source of TV channels: the server stores them, reads the guide, checks
	// every stream and repackages it itself.
	add(&Card{Kind: "event.tv_channels", Family: FamilyEvent, Event: true, Only: "main",
		Label: l("À la liste des chaînes", "When the channels are asked"),
		Help: l("Au démarrage du module puis régulièrement : les chaînes, leurs flux et l'adresse de leur guide XMLTV. Se termine par « Rendre les chaînes ». En 60 s au plus.",
			"At start and regularly: the channels, their streams and the address of their guide. Ends with “Return the channels”."),
		ExecOuts: execs("then")})
	// Its recordings (a box's), with the channels.
	add(&Card{Kind: "event.tv_recordings", Family: FamilyEvent, Event: true, Only: "main",
		Label: l("À la liste des enregistrements", "When the recordings are asked"),
		Help: l("Quand quelqu'un ouvre les enregistrements de la TV en direct : ceux de la source. Se termine par « Rendre les enregistrements ». En 60 s au plus. Va avec « À la liste des chaînes ».",
			"When someone opens Live TV's recordings: the source's. Ends with “Return the recordings”. Goes with “When the channels are asked”."),
		ExecOuts: execs("then")})
	add(&Card{Kind: "event.tv_recording", Family: FamilyEvent, Event: true, Only: "main",
		Label: l("À un enregistrement à lire", "When a recording is played"),
		Help: l("Un enregistrement, par l'identifiant que vous avez rendu. Se termine par « Rendre l'enregistrement » : son adresse, que le serveur ouvre lui-même et relaie.",
			"A recording, by the id you returned. Ends with “Return the recording”: its address, which the server opens and relays."),
		Outputs: pins(pin("id", Text)), ExecOuts: execs("then")})

	// What ends a thread: the answer to the server.
	add(&Card{Kind: "return.page", Family: FamilyEvent, Only: "main", Label: l("Rendre une page", "Return a page"),
		Inputs: pins(opt("title", Text), pin("blocks", Blocks))})
	add(&Card{Kind: "return.screen", Family: FamilyEvent, Only: "main", Label: l("Donner les valeurs de l'écran", "Give the screen its values"),
		Help:   l("Termine l'affichage d'un écran dessiné dans l'onglet Écrans : ses broches sont les valeurs qu'il attend.", "Ends the showing of a screen drawn in the Screens tab: its pins are the values it expects."),
		Config: []ConfigField{{Name: "surface", Kind: "name", Required: true}},
		pins: func(n *nodeCheck) ([]Pin, []Pin, []string, error) {
			s := n.prog.Screens[n.cfg.Str("surface")]
			if s == nil {
				return nil, nil, nil, fmt.Errorf("no screen %q is drawn: draw it in the Screens tab", n.cfg.Str("surface"))
			}
			var in []Pin
			for _, v := range s.Values {
				in = append(in, pin(v.Name, v.Type))
			}
			return in, nil, nil, nil
		}})
	add(&Card{Kind: "return.toast", Family: FamilyEvent, Only: "main", Label: l("Rendre un message", "Return a message"),
		Inputs: pins(pin("text", Text), opt("tone", Text))})
	add(&Card{Kind: "return.refresh", Family: FamilyEvent, Only: "main", Label: l("Relire la surface", "Refresh the surface")})
	add(&Card{Kind: "return.open_surface", Family: FamilyEvent, Only: "main", Label: l("Ouvrir une page du module", "Open a page of the module"),
		Config: []ConfigField{{Name: "surface", Kind: "name", Required: true}}, Inputs: pins(opt("params", Record))})
	add(&Card{Kind: "return.open_item", Family: FamilyEvent, Only: "main", Label: l("Ouvrir une œuvre", "Open a work"),
		Inputs: pins(pin("item", Item))})
	add(&Card{Kind: "return.form", Family: FamilyEvent, Only: "main", Label: l("Demander un formulaire", "Ask for a form"),
		Inputs: pins(pin("form", Blocks))})
	add(&Card{Kind: "return.results", Family: FamilyEvent, Only: "main", Label: l("Rendre des résultats", "Return results"),
		Help: l("Chaque résultat : title, size (octets), seeders, magnet, source. Seuls les liens magnet valides sont gardés, 100 au plus. « failed » nomme les sources qui n'ont pas répondu.",
			"Each result: title, size (bytes), seeders, magnet, source. Only valid magnets are kept, 100 at most. “failed” names the sources that did not answer."),
		Inputs: pins(pin("results", ListOf(Record)), opt("failed", ListOf(Text)))})
	add(&Card{Kind: "return.transfer", Family: FamilyEvent, Only: "main", Label: l("Rendre l'état du transfert", "Return the transfer's state"),
		Help: l("ratio de 0 à 1 ; « missing » : le client ne le connaît pas ; « done » : tout est sur le disque, et « files » (path, size) dit quoi, relatif au dossier du client.",
			"ratio from 0 to 1; “missing”: the client does not know it; “done”: all is on disk, and “files” (path, size) says what."),
		Inputs: pins(opt("ref", Text), opt("name", Text), opt("size", Number), opt("ratio", Number), opt("peers", Number), opt("rate", Number),
			opt("missing", Bool), opt("done", Bool), opt("files", ListOf(Record)))})
	add(&Card{Kind: "return.debrid_account", Family: FamilyEvent, Only: "main", Label: l("Rendre le compte", "Return the account"),
		Inputs: pins(pin("token", Secret), opt("name", Text), opt("premium_until", Date))})
	add(&Card{Kind: "return.debrid_link", Family: FamilyEvent, Only: "main", Label: l("Rendre le lien direct", "Return the direct link"),
		Help:   l("Une adresse http ou https : le serveur la télécharge lui-même, avec ses contrôles.", "An http or https address: the server downloads it itself."),
		Inputs: pins(pin("link", Text))})
	add(&Card{Kind: "return.debrid_torrent", Family: FamilyEvent, Only: "main", Label: l("Rendre le torrent débridé", "Return the debrid torrent"),
		Help:   l("« link » : le lien direct, une fois le torrent prêt.", "“link”: the direct link, once the torrent is ready."),
		Inputs: pins(opt("ref", Text), opt("name", Text), opt("size", Number), opt("ratio", Number), opt("peers", Number), opt("rate", Number), opt("link", Text))})
	add(&Card{Kind: "return.subtitles", Family: FamilyEvent, Only: "main", Label: l("Rendre des sous-titres", "Return subtitles"),
		Help: l("Chaque résultat : id, language, release, downloads, hearing_impaired, hash_match, machine_made, fps. « quota » : remaining et reset_at (une date), ce qui reste aujourd'hui.",
			"Each result: id, language, release, downloads, hearing_impaired, hash_match, machine_made, fps. “quota”: remaining and reset_at."),
		Inputs: pins(pin("results", ListOf(Record)), opt("credit", Text), opt("quota", Record))})
	add(&Card{Kind: "return.subtitle_file", Family: FamilyEvent, Only: "main", Label: l("Rendre le fichier de sous-titres", "Return the subtitle file"),
		Inputs: pins(opt("name", Text), pin("data", Text), opt("quota", Record))})
	add(&Card{Kind: "return.metadata_candidates", Family: FamilyEvent, Only: "main", Label: l("Rendre des candidats", "Return candidates"),
		Help:   l("Chaque candidat : id, title, original_title, english_title, year, popularity, overview, poster_path.", "Each candidate: id, title, original_title, english_title, year, popularity, overview, poster_path."),
		Inputs: pins(pin("candidates", ListOf(Record)))})
	add(&Card{Kind: "return.metadata_details", Family: FamilyEvent, Only: "main", Label: l("Rendre la fiche", "Return the details"),
		Help: l("images : kind (poster, backdrop, logo), path, language, width, height. credits : id, name, role (actor, director, writer, creator), character, photo_path. collection : id, name, poster_path, backdrop_path. age_min : 0, 10, 12, 16 ou 18.",
			"images, credits, collection and age_min as the catalogue reads them."),
		Inputs: pins(pin("id", Text), opt("title", Text), opt("original_title", Text), opt("year", Number), opt("overview", Text), opt("age_min", Number),
			opt("genres", ListOf(Text)), opt("ids", Record), opt("images", ListOf(Record)), opt("credits", ListOf(Record)), opt("collection", Record))})
	add(&Card{Kind: "return.metadata_season", Family: FamilyEvent, Only: "main", Label: l("Rendre la saison", "Return the season"),
		Help:   l("episodes : number, title, overview, still (un enregistrement path).", "episodes: number, title, overview, still."),
		Inputs: pins(opt("title", Text), opt("overview", Text), opt("poster", Record), opt("episodes", ListOf(Record)))})
	add(&Card{Kind: "return.metadata_found", Family: FamilyEvent, Only: "main", Label: l("Rendre l'identifiant trouvé", "Return the id found"),
		Inputs: pins(opt("id", Text))})
	add(&Card{Kind: "return.metadata_images", Family: FamilyEvent, Only: "main", Label: l("Rendre des images", "Return images"),
		Inputs: pins(pin("images", ListOf(Record)))})
	add(&Card{Kind: "return.metadata_image", Family: FamilyEvent, Only: "main", Label: l("Rendre l'image", "Return the image"),
		Inputs: pins(pin("data", Text), opt("content_type", Text))})
	add(&Card{Kind: "return.metadata_videos", Family: FamilyEvent, Only: "main", Label: l("Rendre des vidéos", "Return videos"),
		Help:   l("Chaque vidéo : key (YouTube), kind (trailer, teaser), name, language, official.", "Each video: key, kind, name, language, official."),
		Inputs: pins(pin("videos", ListOf(Record)))})
	add(&Card{Kind: "return.downloads_route", Family: FamilyEvent, Only: "main", Label: l("Rendre la route", "Return the route"),
		Help:   l("route : direct, debrid ou client ; name : le nom du fichier, vide pour celui du lien.", "route: direct, debrid or client; name: the file's name."),
		Inputs: pins(pin("route", Text), opt("name", Text))})
	add(&Card{Kind: "return.music_releases", Family: FamilyEvent, Only: "main", Label: l("Rendre des parutions", "Return releases"),
		Help:   l("Chaque parution : id, group_id, title, artist, date (AAAA, AAAA-MM ou AAAA-MM-JJ), score (sur 100), tracks.", "Each release: id, group_id, title, artist, date, score, tracks."),
		Inputs: pins(pin("releases", ListOf(Record)))})
	add(&Card{Kind: "return.music_cover", Family: FamilyEvent, Only: "main", Label: l("Rendre la pochette", "Return the cover"),
		Inputs: pins(pin("data", Text))})
	add(&Card{Kind: "return.tv_channels", Family: FamilyEvent, Only: "main", Label: l("Rendre les chaînes", "Return the channels"),
		Help: l("Chaque chaîne : name, number, guide_id (l'identifiant XMLTV), logo, group, url (un flux http ou https). guide_url : le guide XMLTV, que le serveur lit lui-même. Les flux sont vérifiés avant d'être ouverts : sur Internet, ou sur votre réseau local si vous l'avez coché.",
			"Each channel: name, number, guide_id, logo, group, url. guide_url: the XMLTV guide, which the server reads itself."),
		Inputs: pins(pin("channels", ListOf(Record)), opt("guide_url", Text))})
	add(&Card{Kind: "return.tv_recordings", Family: FamilyEvent, Only: "main", Label: l("Rendre les enregistrements", "Return the recordings"),
		Help: l("Chaque enregistrement : id (le vôtre), title, subtitle, channel, start et end (dates), size (en octets), state.",
			"Each recording: id, title, subtitle, channel, start and end, size, state."),
		Inputs: pins(pin("recordings", ListOf(Record)))})
	add(&Card{Kind: "return.tv_recording", Family: FamilyEvent, Only: "main", Label: l("Rendre l'enregistrement", "Return the recording"),
		Help: l("url : l'adresse du fichier (http ou https), sur Internet ou sur votre réseau local si vous l'avez coché ; header et value : un en-tête qui l'ouvre, value restant secrète. Le serveur l'ouvre sans suivre de redirection et le relaie, avec la position demandée.",
			"url: the file's address; header and value: a header that opens it, value staying secret. The server opens it without following redirects and relays it."),
		Inputs: pins(pin("url", Text), opt("header", Text), opt("value", Secret))})
	add(&Card{Kind: "return.refusal", Family: FamilyEvent, Only: "main", Label: l("Refuser la demande", "Refuse the request"),
		Help: l("Répond au serveur par un refus qu'il comprend : refusé, indisponible (réessayer plus tard), identifiants refusés, session expirée, compte non premium ; pour des sous-titres, quota du jour épuisé, trop de demandes, compte refusé, avec l'attente en secondes.",
			"Answers the server with a refusal it understands; for subtitles, the day's quota spent, too many requests, account refused, with the wait in seconds."),
		Config: []ConfigField{{Name: "kind", Kind: "enum", Enum: refusalKinds}},
		Inputs: pins(pin("message", Text), opt("kind", Text), opt("retry_after", Number))})
	add(&Card{Kind: "return.check", Family: FamilyEvent, Only: "main", Label: l("Rendre l'état", "Return the state"),
		Config: []ConfigField{{Name: "state", Kind: "enum", Required: true, Enum: []string{"ok", "setup_needed", "error"}}},
		Inputs: pins(opt("message", Text))})
}

func addFlow() {
	add(&Card{Kind: "flow.sequence", Family: FamilyFlow, Label: l("Séquence", "Sequence"),
		Config: []ConfigField{{Name: "count", Kind: "int", Required: true, Min: 2, Max: 16}},
		pins: func(n *nodeCheck) ([]Pin, []Pin, []string, error) {
			return nil, nil, numbered("then", n.cfg.Int("count")), nil
		}})
	add(&Card{Kind: "flow.if", Family: FamilyFlow, Label: l("Si", "If"), Inputs: pins(pin("condition", Bool)), ExecOuts: execs("true", "false")})
	add(&Card{Kind: "flow.switch", Family: FamilyFlow, Label: l("Selon", "Switch"),
		Config: []ConfigField{{Name: "cases", Kind: "texts", Required: true, Min: 1, Max: 64}},
		pins: func(n *nodeCheck) ([]Pin, []Pin, []string, error) {
			return pins(pin("value", Text)), nil, append(numbered("case", len(n.cfg.List("cases"))), "default"), nil
		}})
	add(&Card{Kind: "flow.for_each", Family: FamilyFlow, Label: l("Pour chaque élément", "For each element"),
		Help:   l("Parcourt une liste, 10 000 éléments au plus.", "Goes through a list, 10,000 elements at most."),
		Config: []ConfigField{{Name: "type", Kind: "type"}},
		Inputs: pins(pin("list", ListOf(Var))), Outputs: pins(pin("item", Var), pin("index", Number)), ExecOuts: execs("body", "done")})
	add(&Card{Kind: "flow.try", Family: FamilyFlow, Label: l("Essayer", "Try"),
		Help:    l("Si une carte de « essai » échoue, « en cas d'erreur » s'exécute. Un budget dépassé ne se rattrape pas.", "Runs “catch” if a card of “body” fails."),
		Outputs: pins(pin("error", Text)), ExecOuts: execs("body", "catch", "then")})
	add(&Card{Kind: "flow.wait", Family: FamilyFlow, Label: l("Attendre", "Wait"),
		Help: l("Attend, 3 secondes au plus : pour espacer des requêtes, ou réessayer après « Retry-After ». Le temps compte dans le budget de l'exécution.",
			"Waits, 3 seconds at most. The time counts in the run's budget."),
		Inputs: pins(pin("ms", Number)), ExecOuts: execs("then")})
	add(&Card{Kind: "flow.fail", Family: FamilyFlow, Label: l("Échouer", "Fail"), Inputs: pins(pin("message", Text))})
}

func addData() {
	pure := func(c *Card) { c.Pure, c.Family = true, FamilyData; add(c) }
	// Text.
	pure(&Card{Kind: "text.format", Label: l("Texte à trous", "Text template"),
		Help:   l("Un texte avec des {trous}, remplis par les broches du même nom. Peut être écrit dans chaque langue.", "A text with {holes}."),
		Config: []ConfigField{{Name: "template", Kind: "i18n", Required: true}},
		pins: func(n *nodeCheck) ([]Pin, []Pin, []string, error) {
			names, err := templateNames(n.cfg.Texts("template"))
			if err != nil {
				return nil, nil, nil, err
			}
			var in []Pin
			for _, name := range names {
				in = append(in, pin(name, Any))
			}
			return in, pins(pin("text", Text)), nil, nil
		}})
	pure(&Card{Kind: "text.join", Label: l("Joindre des textes", "Join texts"), Inputs: pins(pin("list", ListOf(Text)), opt("separator", Text)), Outputs: pins(pin("text", Text))})
	pure(&Card{Kind: "text.split", Label: l("Découper un texte", "Split a text"), Inputs: pins(pin("text", Text), pin("separator", Text)), Outputs: pins(pin("list", ListOf(Text)))})
	pure(&Card{Kind: "text.replace", Label: l("Remplacer dans un texte", "Replace in a text"), Inputs: pins(pin("text", Text), pin("old", Text), opt("new", Text)), Outputs: pins(pin("text", Text))})
	pure(&Card{Kind: "text.transform", Label: l("Transformer un texte", "Transform a text"),
		Help: l("« url » échappe le texte pour une adresse ou un formulaire (les espaces en +) ; « unescape_path » et « unescape_query » font l'inverse, pour un chemin ou une requête (le texte reste tel quel s'il n'est pas bien échappé).",
			"“url” escapes the text for an address or a form; “unescape_path” and “unescape_query” undo it."),
		Config: []ConfigField{{Name: "op", Kind: "enum", Required: true, Enum: []string{"trim", "lower", "upper", "url", "unescape_path", "unescape_query"}}},
		Inputs: pins(pin("text", Text)), Outputs: pins(pin("text", Text))})
	pure(&Card{Kind: "text.contains", Label: l("Le texte contient", "Text contains"), Inputs: pins(pin("text", Text), pin("part", Text)), Outputs: pins(pin("result", Bool))})
	pure(&Card{Kind: "text.equals", Label: l("Textes égaux", "Texts are equal"), Inputs: pins(pin("a", Text), pin("b", Text)), Outputs: pins(pin("result", Bool))})
	pure(&Card{Kind: "text.length", Label: l("Longueur d'un texte", "Length of a text"), Inputs: pins(pin("text", Text)), Outputs: pins(pin("length", Number))})
	pure(&Card{Kind: "text.slice", Label: l("Extraire d'un texte", "Part of a text"), Inputs: pins(pin("text", Text), pin("start", Number), opt("count", Number)), Outputs: pins(pin("text", Text))})
	pure(&Card{Kind: "text.repeat", Label: l("Répéter un texte", "Repeat a text"), Help: l("1000 fois au plus.", "1000 times at most."),
		Inputs: pins(pin("text", Text), pin("count", Number)), Outputs: pins(pin("text", Text))})
	pure(&Card{Kind: "text.regex", Label: l("Expression régulière", "Regular expression"),
		Help: l("Syntaxe RE2 : le temps reste proportionnel au texte, jamais exponentiel.", "RE2 syntax: time stays linear."),
		Config: []ConfigField{{Name: "pattern", Kind: "pattern", Required: true},
			{Name: "op", Kind: "enum", Required: true, Enum: []string{"match", "find", "find_all", "replace"}}},
		pins: func(n *nodeCheck) ([]Pin, []Pin, []string, error) {
			n.extra = regexp.MustCompile(n.cfg.Str("pattern"))
			switch n.cfg.Str("op") {
			case "match":
				return pins(pin("text", Text)), pins(pin("result", Bool)), nil, nil
			case "find":
				return pins(pin("text", Text)), pins(pin("found", Text), pin("ok", Bool)), nil, nil
			case "find_all":
				return pins(pin("text", Text)), pins(pin("list", ListOf(Text))), nil, nil
			}
			return pins(pin("text", Text), opt("replacement", Text)), pins(pin("text", Text)), nil, nil
		}})
	pure(&Card{Kind: "text.unique_id", Label: l("Identifiant nouveau", "New identifier"), Outputs: pins(pin("id", Text))})

	// Numbers and truth.
	pure(&Card{Kind: "number.math", Label: l("Calcul", "Arithmetic"),
		Config: []ConfigField{{Name: "op", Kind: "enum", Required: true, Enum: []string{"add", "sub", "mul", "div", "mod", "min", "max"}}},
		Inputs: pins(pin("a", Number), pin("b", Number)), Outputs: pins(pin("result", Number))})
	pure(&Card{Kind: "number.round", Label: l("Arrondir", "Round"),
		Config: []ConfigField{{Name: "op", Kind: "enum", Required: true, Enum: []string{"round", "floor", "ceil", "abs"}}},
		Inputs: pins(pin("a", Number)), Outputs: pins(pin("result", Number))})
	pure(&Card{Kind: "number.compare", Label: l("Comparer des nombres", "Compare numbers"),
		Config: []ConfigField{{Name: "op", Kind: "enum", Required: true, Enum: []string{"eq", "ne", "lt", "le", "gt", "ge"}}},
		Inputs: pins(pin("a", Number), pin("b", Number)), Outputs: pins(pin("result", Bool))})
	pure(&Card{Kind: "number.parse", Label: l("Lire un nombre", "Read a number"), Inputs: pins(pin("text", Text)), Outputs: pins(pin("number", Number), pin("ok", Bool))})
	pure(&Card{Kind: "number.format", Label: l("Écrire un nombre", "Write a number"),
		Help:   l("« duration » écrit des millisecondes en minutes:secondes.", "“duration” writes milliseconds as minutes:seconds."),
		Config: []ConfigField{{Name: "style", Kind: "enum", Required: true, Enum: []string{"plain", "integer", "fixed1", "fixed2", "percent", "duration"}}},
		Inputs: pins(pin("number", Number)), Outputs: pins(pin("text", Text))})
	pure(&Card{Kind: "bool.logic", Label: l("Et, ou", "And, or"),
		Config: []ConfigField{{Name: "op", Kind: "enum", Required: true, Enum: []string{"and", "or", "xor"}}},
		Inputs: pins(pin("a", Bool), pin("b", Bool)), Outputs: pins(pin("result", Bool))})
	pure(&Card{Kind: "bool.not", Label: l("Non", "Not"), Inputs: pins(pin("a", Bool)), Outputs: pins(pin("result", Bool))})
	pure(&Card{Kind: "value.select", Label: l("Choisir une valeur", "Pick a value"),
		Config: []ConfigField{{Name: "type", Kind: "type"}},
		Inputs: pins(pin("condition", Bool), pin("if_true", Var), pin("if_false", Var)), Outputs: pins(pin("value", Var))})
	pure(&Card{Kind: "value.is_empty", Label: l("Est vide", "Is empty"),
		Help:   l("Un texte vide, une liste vide, zéro, faux, ou rien.", "An empty text or list, zero, false or nothing."),
		Inputs: pins(pin("value", Any)), Outputs: pins(pin("result", Bool))})
	pure(&Card{Kind: "convert.to", Label: l("Convertir", "Convert"),
		Help:   l("Une conversion qui échoue est une erreur, que « Essayer » peut rattraper.", "A failed conversion is an error."),
		Config: []ConfigField{{Name: "to", Kind: "enum", Required: true, Enum: []string{"text", "number", "bool", "item", "date", "json", "record"}}},
		pins: func(n *nodeCheck) ([]Pin, []Pin, []string, error) {
			return pins(pin("value", Any)), pins(pin("value", Type(n.cfg.Str("to")))), nil, nil
		}})

	// Dates.
	pure(&Card{Kind: "date.now", Label: l("Maintenant", "Now"), Outputs: pins(pin("date", Date))})
	pure(&Card{Kind: "date.parse", Label: l("Lire une date", "Read a date"), Help: l("RFC 3339, RFC 1123 ou AAAA-MM-JJ.", "RFC 3339, RFC 1123 or YYYY-MM-DD."),
		Inputs: pins(pin("text", Text)), Outputs: pins(pin("date", Date), pin("ok", Bool))})
	pure(&Card{Kind: "date.format", Label: l("Écrire une date", "Write a date"), Help: l("En temps universel.", "In universal time."),
		Config: []ConfigField{{Name: "format", Kind: "enum", Required: true, Enum: []string{"date", "datetime", "time", "rfc3339", "unix_s", "unix_ms", "unix_ns"}}},
		Inputs: pins(pin("date", Date)), Outputs: pins(pin("text", Text))})
	pure(&Card{Kind: "date.add", Label: l("Décaler une date", "Shift a date"),
		Config: []ConfigField{{Name: "unit", Kind: "enum", Required: true, Enum: []string{"seconds", "minutes", "hours", "days"}}},
		Inputs: pins(pin("date", Date), pin("amount", Number)), Outputs: pins(pin("date", Date))})
	pure(&Card{Kind: "date.diff", Label: l("Écart entre deux dates", "Time between dates"),
		Config: []ConfigField{{Name: "unit", Kind: "enum", Required: true, Enum: []string{"seconds", "minutes", "hours", "days"}}},
		Inputs: pins(pin("from", Date), pin("to", Date)), Outputs: pins(pin("amount", Number))})

	// Lists.
	typ := []ConfigField{{Name: "type", Kind: "type"}}
	pure(&Card{Kind: "list.make", Label: l("Faire une liste", "Make a list"),
		Config: []ConfigField{{Name: "count", Kind: "int", Min: 0, Max: 32}, {Name: "type", Kind: "type"}},
		pins: func(n *nodeCheck) ([]Pin, []Pin, []string, error) {
			var in []Pin
			for _, name := range numbered("item", n.cfg.Int("count")) {
				in = append(in, opt(name, Var))
			}
			return in, pins(pin("list", ListOf(Var))), nil, nil
		}})
	pure(&Card{Kind: "list.count", Label: l("Compter", "Count"), Inputs: pins(pin("list", ListOf(Any))), Outputs: pins(pin("count", Number))})
	pure(&Card{Kind: "list.get", Label: l("Prendre un élément", "Get an element"), Help: l("Un rang négatif compte depuis la fin.", "A negative index counts from the end."),
		Config: typ, Inputs: pins(pin("list", ListOf(Var)), pin("index", Number)), Outputs: pins(pin("item", Var), pin("ok", Bool))})
	pure(&Card{Kind: "list.append", Label: l("Ajouter à une liste", "Append to a list"),
		Config: typ, Inputs: pins(pin("list", ListOf(Var)), pin("item", Var)), Outputs: pins(pin("list", ListOf(Var)))})
	pure(&Card{Kind: "list.concat", Label: l("Mettre bout à bout", "Concatenate lists"),
		Config: typ, Inputs: pins(pin("a", ListOf(Var)), pin("b", ListOf(Var))), Outputs: pins(pin("list", ListOf(Var)))})
	pure(&Card{Kind: "list.slice", Label: l("Prendre une partie", "Take a part"), Help: l("Un début négatif compte depuis la fin.", "A negative start counts from the end."),
		Config: typ, Inputs: pins(pin("list", ListOf(Var)), pin("start", Number), opt("count", Number)), Outputs: pins(pin("list", ListOf(Var)))})
	pure(&Card{Kind: "list.reverse", Label: l("Inverser", "Reverse"), Config: typ, Inputs: pins(pin("list", ListOf(Var))), Outputs: pins(pin("list", ListOf(Var)))})
	pure(&Card{Kind: "list.contains", Label: l("La liste contient", "List contains"),
		Config: typ, Inputs: pins(pin("list", ListOf(Var)), pin("value", Var)), Outputs: pins(pin("result", Bool))})
	pure(&Card{Kind: "list.filter", Label: l("Filtrer", "Filter"),
		Help: l("Garde les éléments, ou le champ nommé d'enregistrements, qui répondent à la condition.", "Keeps the elements that meet the condition."),
		Config: []ConfigField{{Name: "field", Kind: "name"}, {Name: "type", Kind: "type"},
			{Name: "op", Kind: "enum", Required: true, Enum: []string{"eq", "ne", "contains", "lt", "gt", "empty", "not_empty"}}},
		Inputs: pins(pin("list", ListOf(Var)), opt("value", Any)), Outputs: pins(pin("list", ListOf(Var)))})
	pure(&Card{Kind: "text.magnet_hash", Label: l("Empreinte d'un lien magnet", "Hash of a magnet link"),
		Help:   l("L'empreinte btih en hexadécimal minuscule, même écrite en base 32 dans le lien.", "The btih hash in lower-case hex, even written in base 32."),
		Inputs: pins(pin("magnet", Text)), Outputs: pins(pin("hash", Text), pin("ok", Bool))})
	// The catalogue's own rules, as cards: what it compares and what it shows.
	pure(&Card{Kind: "text.title_key", Label: l("Clé d'un titre", "Key of a title"),
		Help:   l("Le titre comme le catalogue le compare : sans accents, sans ponctuation ni articles.", "The title as the catalogue compares it."),
		Inputs: pins(pin("title", Text)), Outputs: pins(pin("key", Text))})
	pure(&Card{Kind: "text.age_min", Label: l("Âge d'une classification", "Age of a rating"),
		Help:   l("Une classification d'un pays (PG-13, 12, TV-MA…) en âge minimum : 0, 10, 12, 16 ou 18 ; « ok » faux quand elle est inconnue.", "A rating as a minimum age."),
		Inputs: pins(pin("rating", Text)), Outputs: pins(pin("age", Number), pin("ok", Bool))})
	pure(&Card{Kind: "list.unique", Label: l("Sans doublons", "Without duplicates"),
		Help:   l("Garde le premier de chaque valeur, ou de chaque valeur du champ nommé d'enregistrements.", "Keeps the first of each value, or of each value of the named field."),
		Config: []ConfigField{{Name: "field", Kind: "name"}, {Name: "type", Kind: "type"}},
		Inputs: pins(pin("list", ListOf(Var))), Outputs: pins(pin("list", ListOf(Var)))})
	pure(&Card{Kind: "list.sort", Label: l("Trier", "Sort"),
		Config: []ConfigField{{Name: "field", Kind: "name"}, {Name: "type", Kind: "type"},
			{Name: "order", Kind: "enum", Required: true, Enum: []string{"asc", "desc"}}},
		Inputs: pins(pin("list", ListOf(Var))), Outputs: pins(pin("list", ListOf(Var)))})

	// Records and documents.
	pure(&Card{Kind: "record.make", Label: l("Faire un enregistrement", "Make a record"),
		Config: []ConfigField{{Name: "fields", Kind: "names", Required: true, Min: 1, Max: 32}},
		pins: func(n *nodeCheck) ([]Pin, []Pin, []string, error) {
			var in []Pin
			for _, f := range n.cfg.List("fields") {
				in = append(in, opt(f, Any))
			}
			return in, pins(pin("record", Record)), nil, nil
		}})
	pure(&Card{Kind: "record.get", Label: l("Lire un champ", "Read a field"),
		Help:   l("Un champ absent donne la valeur vide et « ok » faux ; un champ d'un autre type est une erreur.", "A missing field gives the empty value."),
		Config: []ConfigField{{Name: "field", Kind: "name", Required: true}, {Name: "type", Kind: "type", Required: true}},
		pins: func(n *nodeCheck) ([]Pin, []Pin, []string, error) {
			t := Type(n.cfg.Str("type"))
			if t == Secret || t == Blocks {
				return nil, nil, nil, fmt.Errorf("a record holds no %s", t)
			}
			return pins(pin("record", Record)), pins(pin("value", t), pin("ok", Bool)), nil, nil
		}})
	pure(&Card{Kind: "record.set", Label: l("Écrire un champ", "Set a field"),
		Config: []ConfigField{{Name: "field", Kind: "name", Required: true}},
		Inputs: pins(pin("record", Record), pin("value", Any)), Outputs: pins(pin("record", Record))})
	pure(&Card{Kind: "json.parse", Label: l("Lire du JSON", "Read JSON"), Inputs: pins(pin("text", Text)), Outputs: pins(pin("json", JSON))})
	pure(&Card{Kind: "json.get", Label: l("Lire un chemin JSON", "Read a JSON path"),
		Help:   l("Un chemin comme « data.items.0.title ».", "A path such as “data.items.0.title”."),
		Config: []ConfigField{{Name: "path", Kind: "text"}},
		Inputs: pins(pin("json", JSON)), Outputs: pins(pin("json", JSON), pin("ok", Bool))})
	pure(&Card{Kind: "json.key", Label: l("Lire une clé JSON", "Read a JSON key"),
		Help:   l("La valeur d'un objet JSON à la clé donnée, qui peut venir d'ailleurs : un identifiant, par exemple.", "The value of a JSON object at the given key, which may come from elsewhere: an id, for instance."),
		Inputs: pins(pin("json", JSON), pin("key", Text)), Outputs: pins(pin("json", JSON), pin("ok", Bool))})
	pure(&Card{Kind: "json.text", Label: l("Texte d'une valeur JSON", "Text of a JSON value"),
		Help:   l("Un texte tel quel, un nombre écrit, le « #text » d'un élément XML ; vide sinon.", "A text as it is, a number written out, an XML element's “#text”; empty otherwise."),
		Inputs: pins(pin("json", JSON)), Outputs: pins(pin("text", Text))})
	pure(&Card{Kind: "json.items", Label: l("Éléments d'un tableau JSON", "Elements of a JSON array"),
		Help:   l("Une valeur seule, comme un élément XML unique, donne une liste d'un élément.", "A single value, such as a lone XML element, gives a list of one."),
		Inputs: pins(pin("json", JSON)), Outputs: pins(pin("list", ListOf(JSON)))})
	pure(&Card{Kind: "json.stringify", Label: l("Écrire en JSON", "Write as JSON"),
		Inputs: pins(pin("value", Any)), Outputs: pins(pin("text", Text))})
}

// templateNames gives a template's placeholders, the same in every language.
func templateNames(t I18n) ([]string, error) {
	var first []string
	firstSet := false
	for _, s := range t {
		names, err := placeholders(s)
		if err != nil {
			return nil, err
		}
		if !firstSet {
			first, firstSet = names, true
			continue
		}
		if !sameSet(first, names) {
			return nil, fmt.Errorf("every language has the same {holes}")
		}
	}
	return first, nil
}

func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for _, x := range a {
		found := false
		for _, y := range b {
			found = found || x == y
		}
		if !found {
			return false
		}
	}
	return true
}

// HTTPRequest is a request card once checked. Its host is written in the graph, or
// it is the address the administrator set: the capability follows from it.
type HTTPRequest struct {
	Method  string
	Scheme  string // https, for a host of the graph
	Host    string // "" when Setting gives the address
	Setting string // a text setting, under network_configured
	Parts   []URLPart
	Headers []string
	// SecretParams are query parameters whose values are secrets (an API key
	// some services take only there), added when not empty.
	SecretParams []string
	// Chosen: the address is one of the setting's, given by the "address" pin.
	Chosen bool
}

// URLPart is a piece of the address after the host: written, or a placeholder.
type URLPart struct {
	Literal     string
	Placeholder string
	Query       bool // escaped for the query rather than the path
	// Raw ({+name}) goes as it is: the path and query a service gave, after a
	// host written out. It starts with "/" when it follows the host.
	Raw bool
}

var paramPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,40}$`)

var (
	hostPattern   = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)
	headerPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,63}$`)
	// refusedHeaders are the server's to set (internal/modules/external).
	refusedHeaders = []string{"host", "connection", "content-length", "transfer-encoding", "upgrade", "te", "trailer"}
)

// validHost takes a plain public name, as a manifest's network_hosts.
func validHost(h string) error {
	if len(h) > 253 || !hostPattern.MatchString(h) {
		return fmt.Errorf("host %q: a plain name in lower case, without port", h)
	}
	if _, err := netip.ParseAddr(h); err == nil {
		return fmt.Errorf("host %q is an address, a name is expected", h)
	}
	if h == "localhost" || strings.HasSuffix(h, ".localhost") || strings.HasSuffix(h, ".local") || strings.HasSuffix(h, ".internal") {
		return fmt.Errorf("host %q is not public: use an address set by the administrator", h)
	}
	return nil
}

// parseURLParts reads what follows the host, placeholders included.
func parseURLParts(rest string) ([]URLPart, error) {
	var parts []URLPart
	query := false
	for rest != "" {
		i := strings.IndexByte(rest, '{')
		lit := rest
		if i >= 0 {
			lit = rest[:i]
		}
		if lit != "" {
			if strings.ContainsAny(lit, " \t\r\n#}") {
				return nil, fmt.Errorf("the address has a space, a # or a stray brace")
			}
			parts = append(parts, URLPart{Literal: lit, Query: query})
			query = query || strings.Contains(lit, "?")
		}
		if i < 0 {
			break
		}
		j := strings.IndexByte(rest[i:], '}')
		if j < 0 {
			return nil, fmt.Errorf("a brace without its pair")
		}
		name := rest[i+1 : i+j]
		raw := strings.HasPrefix(name, "+")
		name = strings.TrimPrefix(name, "+")
		if !namePattern.MatchString(name) {
			return nil, fmt.Errorf("placeholder {%s}: a name in lower case", name)
		}
		parts = append(parts, URLPart{Placeholder: name, Query: query, Raw: raw})
		rest = rest[i+j+1:]
	}
	return parts, nil
}

func (r *HTTPRequest) placeholders() []string {
	var out []string
	for _, p := range r.Parts {
		if p.Placeholder != "" && !containsStr(out, p.Placeholder) {
			out = append(out, p.Placeholder)
		}
	}
	return out
}

func containsStr(l []string, s string) bool {
	for _, e := range l {
		if e == s {
			return true
		}
	}
	return false
}

func addNetwork() {
	add(&Card{Kind: "http.request", Family: FamilyNetwork,
		Label: l("Requête HTTP", "HTTP request"),
		Help: l("L'hôte est écrit dans l'adresse, ou c'est l'adresse réglée par l'administrateur. Les {trous} ne vont qu'après l'hôte. Un secret ne peut aller que dans un en-tête ou le corps.",
			"The host is written in the address, or is the address the administrator set."),
		Config: []ConfigField{{Name: "method", Kind: "enum", Required: true, Enum: []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE"}},
			{Name: "url", Kind: "text"}, {Name: "setting", Kind: "name"}, {Name: "path", Kind: "text"},
			{Name: "headers", Kind: "texts", Max: 16}, {Name: "secret_params", Kind: "texts", Max: 4}},
		pins: httpPins})
	add(&Card{Kind: "http.public", Family: FamilyNetwork,
		Label: l("Requête vers une adresse publique", "Request to a public address"),
		Help: l("Une adresse https donnée par une valeur, sur n'importe quel hôte public d'Internet : jamais le réseau local ni ce serveur, et aucun secret n'y va. Les redirections sont suivies entre hôtes publics. Le module le déclare (network_public) et l'administrateur l'accepte.",
			"An https address given by a value, on any public host: never the local network nor this server, and no secret goes there."),
		Config: []ConfigField{{Name: "method", Kind: "enum", Required: true, Enum: []string{"GET", "HEAD"}}, {Name: "headers", Kind: "texts", Max: 8}},
		pins: func(n *nodeCheck) ([]Pin, []Pin, []string, error) {
			in := pins(pin("url", Text))
			for i, h := range n.cfg.List("headers") {
				if !headerPattern.MatchString(h) || containsStr(refusedHeaders, strings.ToLower(h)) || strings.EqualFold(h, "authorization") || strings.HasPrefix(strings.ToLower(h), "proxy-") {
					return nil, nil, nil, fmt.Errorf("header %q is refused", h)
				}
				// Texts only: a secret never goes to a host the module does not name.
				in = append(in, opt(fmt.Sprintf("header_%d", i+1), Text))
			}
			return in, pins(pin("status", Number), pin("ok", Bool), pin("body", Text), pin("headers", Record)), execs("then"), nil
		}})
	add(&Card{Kind: "xml.parse", Family: FamilyNetwork, Pure: true, Label: l("Lire du XML", "Read XML"),
		Help:   l("Donne un document JSON : un élément est un objet, ses attributs « @nom », son texte « #text ».", "Gives a JSON document."),
		Inputs: pins(pin("text", Text)), Outputs: pins(pin("json", JSON))})
	add(&Card{Kind: "m3u.parse", Family: FamilyNetwork, Pure: true, Label: l("Lire une liste M3U", "Read an M3U playlist"),
		Help: l("Une liste IPTV (compressée en gzip ou non), lue comme les listes de la TV en direct : chaque chaîne (name, number, guide_id, logo, group, url), les flux http ou https seulement ; guide_url, le guide qu'elle nomme ; skipped, les entrées écartées.",
			"An IPTV playlist, read as Live TV reads playlists."),
		Inputs: pins(pin("text", Text)), Outputs: pins(pin("channels", ListOf(Record)), pin("guide_url", Text), pin("skipped", Number))})
	add(&Card{Kind: "rss.parse", Family: FamilyNetwork, Pure: true, Label: l("Lire un flux RSS ou Atom", "Read an RSS or Atom feed"),
		Help:   l("Chaque article : title, link, summary (texte sans balises), published (date), id.", "Each entry: title, link, summary, published, id."),
		Inputs: pins(pin("text", Text)), Outputs: pins(pin("title", Text), pin("items", ListOf(Record)))})
}

func httpPins(n *nodeCheck) ([]Pin, []Pin, []string, error) {
	r := &HTTPRequest{Method: n.cfg.Str("method"), Headers: n.cfg.List("headers"), SecretParams: n.cfg.List("secret_params")}
	rawURL, setting, path := n.cfg.Str("url"), n.cfg.Str("setting"), n.cfg.Str("path")
	switch {
	case rawURL != "" && (setting != "" || path != ""):
		return nil, nil, nil, hostError("either an address with its host, or a setting and a path, not both")
	case rawURL != "":
		scheme, rest, ok := strings.Cut(rawURL, "://")
		if !ok || scheme != "https" {
			return nil, nil, nil, hostError("the address starts with https://; plain http only reaches an address the administrator set")
		}
		host := rest
		if i := strings.IndexAny(rest, "/?{"); i >= 0 {
			host, rest = rest[:i], rest[i:]
		} else {
			rest = ""
		}
		if strings.ContainsAny(host, "{}") {
			return nil, nil, nil, hostError("the host must be written out: a {hole} cannot choose it")
		}
		if strings.ContainsAny(host, ":@") {
			return nil, nil, nil, hostError("no port or user in the address: port 443 only")
		}
		if err := validHost(host); err != nil {
			return nil, nil, nil, hostError(err.Error())
		}
		r.Scheme, r.Host = scheme, host
		parts, err := parseURLParts(rest)
		if err != nil {
			return nil, nil, nil, hostError(err.Error())
		}
		r.Parts = parts
	case setting != "":
		if path != "" && !strings.HasPrefix(path, "/") && !strings.HasPrefix(path, "?") {
			return nil, nil, nil, hostError("the path starts with / or ?")
		}
		parts, err := parseURLParts(path)
		if err != nil {
			return nil, nil, nil, hostError(err.Error())
		}
		r.Setting, r.Parts = setting, parts
	default:
		return nil, nil, nil, hostError("an address (url), or a setting holding one, is required")
	}
	// The written parts must make an address once the holes are filled.
	probe := "https://h.example"
	for _, p := range r.Parts {
		if p.Raw {
			probe += "/x"
		} else if p.Placeholder != "" {
			probe += "x"
		} else {
			probe += p.Literal
		}
	}
	if u, err := url.Parse(probe); err != nil || u.Host != "h.example" || u.User != nil {
		return nil, nil, nil, hostError("this is not an address")
	}
	var in []Pin
	for _, name := range r.placeholders() {
		in = append(in, pin(name, Text))
	}
	for i, h := range r.Headers {
		if !headerPattern.MatchString(h) || containsStr(refusedHeaders, strings.ToLower(h)) || strings.HasPrefix(strings.ToLower(h), "proxy-") {
			return nil, nil, nil, fmt.Errorf("header %q is refused", h)
		}
		in = append(in, pin(fmt.Sprintf("header_%d", i+1), Secret))
	}
	for i, p := range r.SecretParams {
		if !paramPattern.MatchString(p) {
			return nil, nil, nil, fmt.Errorf("parameter %q is refused", p)
		}
		in = append(in, opt(fmt.Sprintf("param_%d", i+1), Secret))
	}
	// A setting may hold several addresses: one of them is chosen, never another.
	if r.Setting != "" {
		r.Chosen = true
		in = append(in, opt("address", Text))
	}
	switch r.Method {
	case "POST", "PUT", "PATCH", "DELETE":
		in = append(in, opt("body", Secret))
	}
	n.extra = r
	outs := pins(pin("status", Number), pin("ok", Bool), pin("body", Text), pin("headers", Record))
	return in, outs, execs("then"), nil
}

// hostError marks a refusal about where a request goes.
type hostError string

func (h hostError) Error() string { return string(h) }

func addStorage() {
	scope := ConfigField{Name: "scope", Kind: "enum", Required: true, Enum: []string{ScopeSubject, ScopeModule}}
	add(&Card{Kind: "store.get", Family: FamilyStorage, Pure: true, Label: l("Lire une valeur gardée", "Read a kept value"),
		Help:   l("« subject » : pour la personne qui regarde, sous un pseudonyme ; « module » : pour tous.", "“subject”: for the person; “module”: for everyone."),
		Config: []ConfigField{scope, {Name: "type", Kind: "type", Required: true}},
		pins: func(n *nodeCheck) ([]Pin, []Pin, []string, error) {
			t := Type(n.cfg.Str("type"))
			if t == Secret {
				return nil, nil, nil, secretError("a secret is never kept")
			}
			return pins(pin("key", Text)), pins(pin("value", t), pin("ok", Bool)), nil, nil
		}})
	add(&Card{Kind: "store.set", Family: FamilyStorage, Label: l("Garder une valeur", "Keep a value"),
		Help:   l("Écrit à la fin de l'exécution, si elle réussit.", "Written when the run ends, if it succeeds."),
		Config: []ConfigField{scope}, Inputs: pins(pin("key", Text), pin("value", Any)), ExecOuts: execs("then")})
	add(&Card{Kind: "store.delete", Family: FamilyStorage, Label: l("Effacer une valeur", "Erase a value"),
		Config: []ConfigField{scope}, Inputs: pins(pin("key", Text)), ExecOuts: execs("then")})
	add(&Card{Kind: "store.keys", Family: FamilyStorage, Pure: true, Label: l("Clés gardées", "Kept keys"),
		Config: []ConfigField{scope}, Inputs: pins(opt("prefix", Text)), Outputs: pins(pin("keys", ListOf(Text)))})

	add(&Card{Kind: "var.get", Family: FamilyStorage, Pure: true, Label: l("Lire une variable", "Get a variable"),
		Config: []ConfigField{{Name: "name", Kind: "name", Required: true}},
		pins: func(n *nodeCheck) ([]Pin, []Pin, []string, error) {
			v, err := n.variable()
			if err != nil {
				return nil, nil, nil, err
			}
			return nil, pins(pin("value", v.Type)), nil, nil
		}})
	add(&Card{Kind: "var.set", Family: FamilyStorage, Label: l("Changer une variable", "Set a variable"),
		Config: []ConfigField{{Name: "name", Kind: "name", Required: true}},
		pins: func(n *nodeCheck) ([]Pin, []Pin, []string, error) {
			v, err := n.variable()
			if err != nil {
				return nil, nil, nil, err
			}
			return pins(pin("value", v.Type)), pins(pin("value", v.Type)), execs("then"), nil
		}})
	add(&Card{Kind: "log.write", Family: FamilyLog, Label: l("Écrire au journal", "Write to the log"),
		Help:   l("Pour l'administrateur. 20 lignes par seconde au plus.", "For the administrator."),
		Config: []ConfigField{{Name: "level", Kind: "enum", Required: true, Enum: []string{"debug", "info", "warn", "error"}}},
		Inputs: pins(pin("message", Text)), ExecOuts: execs("then")})
}

// secretError marks a refusal about where a secret goes.
type secretError string

func (s secretError) Error() string { return string(s) }

func addSettings() {
	add(&Card{Kind: "settings.get", Family: FamilySettings, Pure: true, Label: l("Lire un réglage", "Read a setting"),
		Help:   l("Un réglage secret donne un secret, qui ne peut aller que dans un en-tête ou le corps d'une requête.", "A secret setting gives a secret."),
		Config: []ConfigField{{Name: "key", Kind: "name", Required: true}},
		pins: func(n *nodeCheck) ([]Pin, []Pin, []string, error) {
			kind, ok := n.env.Settings[n.cfg.Str("key")]
			if !ok {
				return nil, nil, nil, settingError(fmt.Sprintf("the manifest has no setting %q", n.cfg.Str("key")))
			}
			return nil, pins(pin("value", SettingType(kind))), nil, nil
		}})
	add(&Card{Kind: "secret.matches", Family: FamilySettings, Pure: true, Label: l("Le secret a cette forme", "Secret has this shape"),
		Help: l("Vrai quand tout le secret répond à l'expression (RE2), par exemple une clé de 32 caractères hexadécimaux. Rien d'autre n'en sort.",
			"True when the whole secret matches the expression. Nothing else comes out of it."),
		Config: []ConfigField{{Name: "pattern", Kind: "pattern", Required: true}},
		pins: func(n *nodeCheck) ([]Pin, []Pin, []string, error) {
			n.extra = regexp.MustCompile("^(?:" + n.cfg.Str("pattern") + ")$")
			return pins(pin("secret", Secret)), pins(pin("result", Bool)), nil, nil
		}})
	add(&Card{Kind: "secret.is_set", Family: FamilySettings, Pure: true, Label: l("Secret renseigné", "Secret is set"),
		Help:   l("Vrai quand le secret n'est pas vide. Rien d'autre n'en sort.", "True when the secret is not empty. Nothing else comes out of it."),
		Inputs: pins(pin("secret", Secret)), Outputs: pins(pin("result", Bool))})
	add(&Card{Kind: "secret.if", Family: FamilySettings, Pure: true, Label: l("Secret si", "Secret if"),
		Help:   l("Le secret quand la condition est vraie, rien sinon : un en-tête vide n'est pas envoyé.", "The secret when the condition holds, nothing otherwise: an empty header is not sent."),
		Inputs: pins(pin("condition", Bool), pin("secret", Secret)), Outputs: pins(pin("secret", Secret))})
	add(&Card{Kind: "secret.encode", Family: FamilySettings, Pure: true, Label: l("Encoder un secret", "Encode a secret"),
		Help: l("« base64 » pour une connexion « Basic » (« {identifiant}:{mot de passe} ») ; « url » pour un formulaire ; « json » pour un corps JSON (le texte entre guillemets). Le résultat reste un secret.",
			"“base64” for a “Basic” sign-in; “url” for a form; “json” for a JSON body (quoted). The result stays secret."),
		Config: []ConfigField{{Name: "op", Kind: "enum", Required: true, Enum: []string{"base64", "url", "json"}}},
		Inputs: pins(pin("secret", Secret)), Outputs: pins(pin("secret", Secret))})
	add(&Card{Kind: "secret.hmac", Family: FamilySettings, Pure: true, Label: l("Signer avec un secret", "Sign with a secret"),
		Help: l("L'empreinte HMAC d'un texte, avec le secret pour clé, en hexadécimal : la réponse à un défi de connexion (une Freebox signe en SHA-1). Le résultat reste un secret.",
			"The HMAC of a text keyed by the secret, in hexadecimal: the answer to a sign-in challenge. The result stays secret."),
		Config: []ConfigField{{Name: "algo", Kind: "enum", Required: true, Enum: []string{"sha1", "sha256"}}},
		Inputs: pins(pin("secret", Secret), pin("text", Text)), Outputs: pins(pin("secret", Secret))})
	add(&Card{Kind: "secret.format", Family: FamilySettings, Pure: true, Label: l("Texte secret à trous", "Secret template"),
		Help:   l("Comme « Texte à trous », mais le résultat reste un secret : « Bearer {key} ».", "Like “Text template”, but the result stays secret."),
		Config: []ConfigField{{Name: "template", Kind: "text", Required: true}},
		pins: func(n *nodeCheck) ([]Pin, []Pin, []string, error) {
			names, err := placeholders(n.cfg.Str("template"))
			if err != nil {
				return nil, nil, nil, err
			}
			var in []Pin
			for _, name := range names {
				in = append(in, pin(name, Secret))
			}
			return in, pins(pin("secret", Secret)), nil, nil
		}})
}

// settingError marks a refusal about a setting the manifest lacks.
type settingError string

func (s settingError) Error() string { return string(s) }

// SettingType is the type a setting of the manifest gives in the graph.
func SettingType(kind string) Type {
	switch kind {
	case "bool":
		return Bool
	case "int":
		return Number
	case "secret":
		return Secret
	}
	return Text
}

func addInterface() {
	ui := func(c *Card) { c.Pure, c.Family = true, FamilyUI; add(c) }
	ui(&Card{Kind: "ui.section", Label: l("Section", "Section"), Inputs: pins(opt("title", Text), opt("subtitle", Text), opt("blocks", Blocks)), Outputs: pins(pin("blocks", Blocks))})
	ui(&Card{Kind: "ui.text", Label: l("Paragraphe", "Paragraph"), Inputs: pins(pin("text", Text)), Outputs: pins(pin("blocks", Blocks))})
	ui(&Card{Kind: "ui.notice", Label: l("Avertissement", "Notice"), Inputs: pins(pin("text", Text), opt("tone", Text)), Outputs: pins(pin("blocks", Blocks))})
	ui(&Card{Kind: "ui.empty", Label: l("État vide", "Empty state"), Inputs: pins(pin("title", Text), opt("text", Text)), Outputs: pins(pin("blocks", Blocks))})
	ui(&Card{Kind: "ui.list", Label: l("Liste", "List"), Help: l("Des lignes faites par « Ligne ».", "Rows made by “Row”."),
		Inputs: pins(pin("rows", ListOf(Record))), Outputs: pins(pin("blocks", Blocks))})
	ui(&Card{Kind: "ui.cards", Label: l("Rangée de cartes", "Row of cards"),
		Config: []ConfigField{{Name: "shape", Kind: "enum", Required: true, Enum: []string{"poster", "wide", "square"}}},
		Inputs: pins(pin("cards", ListOf(Record))), Outputs: pins(pin("blocks", Blocks))})
	ui(&Card{Kind: "ui.stats", Label: l("Chiffres", "Figures"), Inputs: pins(pin("stats", ListOf(Record))), Outputs: pins(pin("blocks", Blocks))})
	ui(&Card{Kind: "ui.actions", Label: l("Boutons", "Buttons"), Inputs: pins(pin("buttons", ListOf(Record))), Outputs: pins(pin("blocks", Blocks))})
	ui(&Card{Kind: "ui.form", Label: l("Formulaire", "Form"),
		Config: []ConfigField{{Name: "id", Kind: "name", Required: true}},
		Inputs: pins(pin("fields", ListOf(Record)), pin("submit_label", Text), pin("submit_action", Record)), Outputs: pins(pin("blocks", Blocks))})
	ui(&Card{Kind: "ui.join", Label: l("Assembler des blocs", "Join blocks"),
		Config: []ConfigField{{Name: "count", Kind: "int", Required: true, Min: 2, Max: 16}},
		pins: func(n *nodeCheck) ([]Pin, []Pin, []string, error) {
			var in []Pin
			for _, name := range numbered("blocks", n.cfg.Int("count")) {
				in = append(in, opt(name, Blocks))
			}
			return in, pins(pin("blocks", Blocks)), nil, nil
		}})
	ui(&Card{Kind: "ui.row", Label: l("Ligne", "Row"),
		Inputs: pins(opt("id", Text), pin("title", Text), opt("detail", Text), opt("value", Text), opt("progress", Number), opt("tone", Text),
			opt("image", Record), opt("action", Record)), Outputs: pins(pin("row", Record))})
	ui(&Card{Kind: "ui.card", Label: l("Carte", "Card"),
		Inputs: pins(opt("id", Text), pin("title", Text), opt("subtitle", Text), opt("badge", Text), opt("progress", Number), opt("tone", Text),
			opt("image", Record), opt("action", Record)), Outputs: pins(pin("card", Record))})
	ui(&Card{Kind: "ui.stat", Label: l("Chiffre", "Figure"), Inputs: pins(pin("label", Text), pin("value", Text), opt("tone", Text)), Outputs: pins(pin("stat", Record))})
	ui(&Card{Kind: "ui.button", Label: l("Bouton", "Button"),
		Config: []ConfigField{{Name: "icon", Kind: "enum", Enum: Icons}, {Name: "style", Kind: "enum", Enum: []string{"primary", "secondary", "selected"}}},
		Inputs: pins(pin("label", Text), pin("action", Record)), Outputs: pins(pin("button", Record))})
	ui(&Card{Kind: "ui.field", Label: l("Champ de formulaire", "Form field"),
		Config: []ConfigField{{Name: "key", Kind: "name", Required: true}, {Name: "type", Kind: "enum", Required: true, Enum: []string{"bool", "int", "text", "choice"}},
			{Name: "required", Kind: "bool"}, {Name: "min", Kind: "int", Min: -1 << 30, Max: 1 << 30}, {Name: "max", Kind: "int", Min: -1 << 30, Max: 1 << 30},
			{Name: "max_length", Kind: "int", Min: 1, Max: 600}},
		Inputs:  pins(pin("label", Text), opt("help", Text), opt("value", Any), opt("choices", ListOf(Record))),
		Outputs: pins(pin("field", Record))})
	ui(&Card{Kind: "ui.choice", Label: l("Choix d'un champ", "Choice of a field"), Inputs: pins(pin("value", Text), pin("label", Text)), Outputs: pins(pin("choice", Record))})
	ui(&Card{Kind: "ui.image_asset", Label: l("Image du module", "Image of the module"),
		Config: []ConfigField{{Name: "name", Kind: "asset", Required: true}}, Outputs: pins(pin("image", Record))})
	ui(&Card{Kind: "ui.image_item", Label: l("Image d'une œuvre", "Image of a work"), Inputs: pins(pin("item", Item)), Outputs: pins(pin("image", Record))})
	ui(&Card{Kind: "ui.action_invoke", Label: l("Action du module", "Action of the module"),
		Config: []ConfigField{{Name: "action", Kind: "name", Required: true}, {Name: "destructive", Kind: "bool"}},
		Inputs: pins(opt("params", Record), opt("confirm", Text)), Outputs: pins(pin("action", Record))})
	ui(&Card{Kind: "ui.action_open_surface", Label: l("Ouvrir une page du module", "Open a page of the module"),
		Config: []ConfigField{{Name: "surface", Kind: "name", Required: true}}, Inputs: pins(opt("params", Record)), Outputs: pins(pin("action", Record))})
	ui(&Card{Kind: "ui.action_open_item", Label: l("Ouvrir une œuvre", "Open a work"), Inputs: pins(pin("item", Item)), Outputs: pins(pin("action", Record))})
	ui(&Card{Kind: "ui.action_play", Label: l("Lire une œuvre", "Play a work"), Inputs: pins(pin("item", Item)), Outputs: pins(pin("action", Record))})
}

// Icons are those of the surfaces (api/surfaces/schema.json, x-icons).
var Icons = []string{"alert-triangle", "bell", "book-open", "calendar", "check", "clock", "download", "film", "folder", "heart",
	"history", "image", "info", "list", "music", "pause", "play", "plus", "radio", "refresh-cw", "search", "settings",
	"sparkles", "star", "subtitles", "trash-2", "tv", "upload", "user", "users", "x", "zap"}

// Tones of a block.
var Tones = tones

func addFunctions() {
	add(&Card{Kind: "function.entry", Family: FamilyFunction, Event: true, Only: "function", Label: l("Entrée de la fonction", "Function entry"),
		pins: func(n *nodeCheck) ([]Pin, []Pin, []string, error) {
			var out []Pin
			for _, p := range n.unit.Inputs {
				out = append(out, pin(p.Name, p.Type))
			}
			return nil, out, execs("then"), nil
		}})
	add(&Card{Kind: "function.return", Family: FamilyFunction, Only: "function", Label: l("Retour de la fonction", "Function return"),
		pins: func(n *nodeCheck) ([]Pin, []Pin, []string, error) {
			var in []Pin
			for _, p := range n.unit.Outputs {
				in = append(in, pin(p.Name, p.Type))
			}
			return in, nil, nil, nil
		}})
	add(&Card{Kind: "function.call", Family: FamilyFunction, Label: l("Appeler une fonction", "Call a function"),
		Config: []ConfigField{{Name: "function", Kind: "name", Required: true}},
		pins: func(n *nodeCheck) ([]Pin, []Pin, []string, error) {
			f := n.prog.Functions[n.cfg.Str("function")]
			if f == nil {
				return nil, nil, nil, fmt.Errorf("no function %q", n.cfg.Str("function"))
			}
			var in, out []Pin
			for _, p := range f.Inputs {
				in = append(in, pin(p.Name, p.Type))
			}
			for _, p := range f.Outputs {
				out = append(out, pin(p.Name, p.Type))
			}
			return in, out, execs("then"), nil
		}})
}
