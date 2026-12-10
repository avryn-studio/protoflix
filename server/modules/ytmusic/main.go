// Command ytmusic is the YouTube Music module: it fetches tracks, albums and
// playlists of YouTube Music, and videos' sound from YouTube, as tagged Ogg
// Opus files the server takes into a music library.
//
// It has no socket of its own: every request goes through the server
// (net.fetch), to the hosts and the suffixes of its manifest (*.googlevideo.com
// for the sound, whose machines change at each track).
//
// It speaks to YouTube as its applications for TV and for the web do, without
// an account (Opus at about 128 kb/s, the ads' wait before each track), or
// with one signed in by code (Opus at 256 kb/s for Premium, no wait). The
// challenges of YouTube's player run in QuickJS, with yt-dlp's solver.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"

	"protoflix/server/internal/downloads/ytmusicwire"
	"protoflix/server/internal/modules/protocol"
)

// peerKeeper seals the sign-in through the server, bound to this module.
type peerKeeper struct{ p *protocol.Peer }

func (k peerKeeper) seal(ctx context.Context, b []byte) ([]byte, error) {
	var r protocol.Sealed
	err := k.p.Call(ctx, protocol.MethodSeal, protocol.Sealed{Data: b}, &r)
	return r.Data, err
}

func (k peerKeeper) open(ctx context.Context, b []byte) ([]byte, error) {
	var r protocol.Sealed
	err := k.p.Call(ctx, protocol.MethodOpen, protocol.Sealed{Data: b}, &r)
	return r.Data, err
}

// version is set at build time, from the manifest.
var version = "dev"

type module struct {
	e *engine

	mu   sync.Mutex
	peer *protocol.Peer
}

// Configure has nothing to apply: the module has no setting.
func (m *module) Configure(context.Context, protocol.Configure) error { return nil }

// Check says whether an account is signed in; without one, all still works.
func (m *module) Check(context.Context) protocol.CheckResult {
	if m.e.c.signedIn() {
		return protocol.CheckResult{State: protocol.CheckOK, Message: "Compte YouTube connecté"}
	}
	return protocol.CheckResult{State: protocol.CheckOK, Message: "Sans compte : Opus à 128 kb/s, et l'attente des publicités avant chaque titre"}
}

func (m *module) logLine(level, msg string) {
	m.mu.Lock()
	p := m.peer
	m.mu.Unlock()
	if p != nil {
		_ = p.Notify(protocol.MethodLog, protocol.LogEntry{Level: level, Message: msg})
	}
}

func refusal(err error) error {
	var r *errRefused
	switch {
	case err == nil:
		return nil
	case errors.Is(err, errBadLink):
		return &protocol.Error{Code: ytmusicwire.CodeBadLink, Message: "ce lien ne désigne ni un titre, ni un album, ni une playlist"}
	case errors.Is(err, errUnknown):
		return &protocol.Error{Code: ytmusicwire.CodeUnknown, Message: "ce téléchargement n'est pas en cours"}
	case errors.As(err, &r):
		return &protocol.Error{Code: ytmusicwire.CodeRefused, Message: "YouTube refuse : " + r.reason}
	}
	return &protocol.Error{Code: protocol.CodeUnavailable, Message: err.Error()}
}

// HandleCall answers the server.
func (m *module) HandleCall(ctx context.Context, method string, params json.RawMessage) (any, error) {
	bad := &protocol.Error{Code: protocol.CodeBadRequest, Message: "paramètres illisibles"}
	switch method {
	case ytmusicwire.MethodAdd:
		var in ytmusicwire.AddRequest
		if err := json.Unmarshal(params, &in); err != nil {
			return nil, bad
		}
		st, err := m.e.add(in)
		return st, refusal(err)
	case ytmusicwire.MethodStatus:
		var in ytmusicwire.RefRequest
		if err := json.Unmarshal(params, &in); err != nil {
			return nil, bad
		}
		st, err := m.e.status(in.Ref)
		return st, refusal(err)
	case ytmusicwire.MethodStop:
		var in ytmusicwire.RefRequest
		if err := json.Unmarshal(params, &in); err != nil {
			return nil, bad
		}
		return struct{}{}, refusal(m.e.stop(in.Ref, in.Delete))
	case ytmusicwire.MethodHome:
		var in ytmusicwire.HomeRequest
		if err := json.Unmarshal(params, &in); err != nil || len(in.Artists) > 50 || len(in.Have) > 5000 {
			return nil, bad
		}
		h, err := m.e.c.home(ctx, in, &m.e.home, m.e.whose(in.Viewer, in.Guest, true))
		return h, refusal(err)
	case ytmusicwire.MethodSearch:
		var in ytmusicwire.SearchRequest
		if err := json.Unmarshal(params, &in); err != nil {
			return nil, bad
		}
		s, err := m.e.c.search(ctx, in.Query)
		return s, refusal(err)
	case ytmusicwire.MethodPage:
		var in ytmusicwire.PageRequest
		if err := json.Unmarshal(params, &in); err != nil {
			return nil, bad
		}
		p, err := m.e.c.page(as(ctx, m.e.whose(in.Viewer, in.Guest, false)), in.ID)
		return p, refusal(err)
	case ytmusicwire.MethodRadio:
		var in ytmusicwire.RadioRequest
		if err := json.Unmarshal(params, &in); err != nil {
			return nil, bad
		}
		r, err := m.e.c.radioOf(ctx, in)
		return r, refusal(err)
	case ytmusicwire.MethodLyrics:
		var in ytmusicwire.LyricsRequest
		if err := json.Unmarshal(params, &in); err != nil || !reVideo.MatchString(in.Video) {
			return nil, bad
		}
		l, err := m.e.c.lyrics(ctx, in.Video)
		return l, refusal(err)
	case ytmusicwire.MethodLink:
		var in ytmusicwire.LinkRequest
		if err := json.Unmarshal(params, &in); err != nil {
			return nil, bad
		}
		st, err := m.e.link(in)
		return st, refusal(err)
	case protocol.MethodSubjectForget:
		var in protocol.SubjectForget
		if err := json.Unmarshal(params, &in); err != nil {
			return nil, bad
		}
		return struct{}{}, refusal(m.e.forgetSubject(in.Subject))
	case protocol.MethodSurfaceRender:
		var r protocol.SurfaceRequest
		if err := json.Unmarshal(params, &r); err != nil {
			return nil, bad
		}
		return m.page(r.Locale, r.Subject), nil
	case protocol.MethodSurfaceAction:
		var r protocol.SurfaceActionRequest
		if err := json.Unmarshal(params, &r); err != nil {
			return nil, bad
		}
		return m.act(r.Action, r.Locale, r.Subject), nil
	}
	return nil, &protocol.Error{Code: protocol.CodeUnknown, Message: "appel inconnu"}
}

type obj = map[string]any

func say(locale, fr, en string) string {
	if strings.HasPrefix(locale, "en") {
		return en
	}
	return fr
}

// page is the account's page, for administrators: signed in or not, the
// code to type while a sign-in is under way, and whose suggestions the
// account draws (ADR 0059). subject is the administrator looking at it.
func (m *module) page(locale, subject string) obj {
	t := func(fr, en string) string { return say(locale, fr, en) }
	p, asking, saved := m.e.acc.current()
	var blocks []any
	switch {
	case asking:
		blocks = append(blocks, obj{"type": "notice", "tone": "progress", "text": t("Demande d'un code à Google…", "Asking Google for a code…")})
	case p != nil && p.Err == "":
		blocks = append(blocks,
			obj{"type": "notice", "tone": "progress", "text": t(
				"Ouvrez "+p.URL+" sur un téléphone ou un ordinateur, connectez-vous au compte YouTube, puis saisissez ce code.",
				"Open "+p.URL+" on a phone or a computer, sign in to the YouTube account, then type this code.")},
			obj{"type": "stats", "items": []any{
				obj{"label": t("Code", "Code"), "value": p.Code},
				obj{"label": t("Valable jusqu'à", "Valid until"), "value": p.Until.Local().Format("15:04")}}},
			obj{"type": "text", "text": t(
				"Google demande d'autoriser « YouTube on TV » : c'est sous ce nom que le module se présente. Cette page se met à jour toute seule.",
				"Google asks to allow \"YouTube on TV\": the module presents itself under that name. This page updates by itself.")},
			obj{"type": "actions", "items": []any{
				obj{"label": t("Annuler", "Cancel"), "action": obj{"type": "invoke", "action": "signout"}}}})
	case saved:
		if m.e.c.adsSinceSignIn() >= 2 {
			blocks = append(blocks, obj{"type": "notice", "tone": "warning", "text": t(
				"Ce compte n'a pas YouTube Premium, ou ne l'a plus : YouTube place des publicités avant les titres. Le module les attend, comme sans compte, et les titres arrivent en Opus à 128 kb/s.",
				"This account has no YouTube Premium, or no longer has it: YouTube places ads before the tracks. The module waits for them, as without an account, and tracks come as Opus at 128 kb/s.")})
		}
		blocks = append(blocks,
			obj{"type": "notice", "tone": "ok", "text": t(
				"Un compte YouTube est connecté. Avec YouTube Premium, les titres arrivent en Opus à 256 kb/s, sans attente.",
				"A YouTube account is signed in. With YouTube Premium, tracks come as Opus at 256 kb/s, without waiting.")},
			obj{"type": "text", "text": t(
				"Le module garde son accès dans son dossier de données. Le déconnecter l'efface ici ; pour le retirer aussi du compte Google : myaccount.google.com/permissions.",
				"The module keeps its access in its data folder. Signing out erases it here; to remove it from the Google account too: myaccount.google.com/permissions.")})
		actions := []any{}
		switch owner := m.e.c.me.owner(); {
		case owner != "" && owner == subject:
			blocks = append(blocks, obj{"type": "text", "text": t(
				"Ses recommandations, son historique et ses playlists sont les vôtres, dans la musique : personne d'autre ne les voit.",
				"Its recommendations, history and playlists are yours, in the music: nobody else sees them.")})
		case owner == "":
			blocks = append(blocks, obj{"type": "text", "text": t(
				"Ses recommandations, son historique et ses playlists iront au premier administrateur qui ouvre la musique, et à lui seul.",
				"Its recommendations, history and playlists will go to the first administrator who opens the music, and only to them.")})
			actions = append(actions, obj{"label": t("Ce compte est le mien", "This account is mine"), "action": obj{"type": "invoke", "action": "claim"}})
		default:
			blocks = append(blocks, obj{"type": "text", "text": t(
				"Ses recommandations, son historique et ses playlists vont à un autre administrateur, qui l'a connecté.",
				"Its recommendations, history and playlists go to another administrator, who signed it in.")})
			actions = append(actions, obj{"label": t("Ce compte est le mien", "This account is mine"), "action": obj{"type": "invoke", "action": "claim",
				"confirm": t("Prendre pour vous les recommandations de ce compte ? L'autre administrateur ne les verra plus.",
					"Take this account's recommendations for yourself? The other administrator will no longer see them.")}})
		}
		if n := m.e.viewers.linkedCount(); n > 0 {
			blocks = append(blocks, obj{"type": "text", "text": t(
				fmt.Sprintf("%d compte(s) de ce serveur ont lié leur propre compte YouTube, pour leurs seules recommandations : le son passe toujours par celui-ci.", n),
				fmt.Sprintf("%d account(s) of this server linked their own YouTube account, for their recommendations only: the sound always comes through this one.", n))})
		}
		actions = append(actions, obj{"label": t("Déconnecter le compte", "Sign out"), "action": obj{"type": "invoke", "action": "signout",
			"confirm": t("Déconnecter le compte YouTube ?", "Sign the YouTube account out?"), "destructive": true}})
		blocks = append(blocks, obj{"type": "actions", "items": actions})
	default:
		if p != nil && p.Err != "" {
			blocks = append(blocks, obj{"type": "notice", "tone": "warning", "text": t("La connexion n'a pas abouti : ", "Signing in failed: ") + p.Err})
		}
		blocks = append(blocks,
			obj{"type": "text", "text": t(
				"Sans compte, le module marche déjà : Opus à 128 kb/s, et quelques secondes d'attente avant chaque titre, le temps des publicités. Un compte YouTube Premium donne l'Opus à 256 kb/s, sans attente.",
				"Without an account the module already works: Opus at 128 kb/s, and a few seconds' wait before each track, for the ads. A YouTube Premium account gives Opus at 256 kb/s, without waiting.")},
			obj{"type": "text", "text": t(
				"La connexion se fait par un code, comme sur une télévision : aucun mot de passe ni fichier à donner.",
				"Signing in is by code, as on a television: no password or file to give.")},
			obj{"type": "actions", "items": []any{
				obj{"label": t("Connecter un compte", "Sign in"), "style": "primary", "icon": "user", "action": obj{"type": "invoke", "action": "signin"}}}})
	}
	return obj{"title": "YouTube Music", "blocks": blocks}
}

func (m *module) act(action, locale, subject string) obj {
	t := func(fr, en string) string { return say(locale, fr, en) }
	switch action {
	case "signin":
		m.e.acc.ask(func() {
			s := m.e.acc.load()
			if s != nil && s.Owner == "" && reViewer.MatchString(subject) {
				// Its suggestions are the administrator's who signed it in.
				s.Owner = subject
				_ = m.e.acc.save(s)
			}
			m.e.c.useAccount(s)
		})
		return obj{"type": "refresh"}
	case "claim":
		if !reViewer.MatchString(subject) || !m.e.c.me.setOwner(subject, false) {
			return obj{"type": "toast", "tone": "error", "text": t("Aucun compte connecté", "No account signed in")}
		}
		return obj{"type": "refresh"}
	case "signout":
		if err := m.e.acc.forget(); err != nil {
			return obj{"type": "toast", "tone": "error", "text": err.Error()}
		}
		m.e.c.useAccount(nil)
		return obj{"type": "refresh"}
	}
	return obj{"type": "toast", "tone": "error", "text": t("Action inconnue", "Unknown action")}
}

func main() {
	if err := checkSolver(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	conn, err := protocol.Channel()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	dir, err := os.Getwd() // the data folder, set by the launcher
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	m := &module{e: newEngine(dir)}
	m.e.log = m.logLine
	defer m.e.close()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM)
	defer stop()
	p, _, wait, err := protocol.Serve(ctx, conn, protocol.Hello{Module: ytmusicwire.ModuleID, Version: version}, m)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	m.mu.Lock()
	m.peer = p
	m.mu.Unlock()
	m.e.c.net.Use(p) // its requests waited for this
	m.e.acc.useKeeper(peerKeeper{p})
	go func() {
		m.e.c.useAccount(m.e.acc.load()) // sealed by the server: read once it answers
		m.e.c.warm(&m.e.home)            // the first visit finds a home drawn
	}()
	if err := wait(); err != nil && ctx.Err() == nil {
		m.e.close()
		os.Exit(1)
	}
}
