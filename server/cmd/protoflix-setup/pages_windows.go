package main

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"

	"golang.org/x/sys/windows"

	"protoflix/server/internal/platform/brandart"
	"protoflix/server/internal/platform/winapp"
)

// host is what the pages do to this PC. The preview has a false one.
type host interface {
	look() (plan, error)
	// install and uninstall say each step as it begins.
	install(p plan, begin func(step int)) (outcome, error)
	uninstall(purge bool, begin func(step int)) error
	openPage()
	showIcon()
	networkSettings()

	media() []medium
	openFolder(path string, write bool) error
	openShare(path, user, password string) error
	forget(m medium) error
	running() bool
	setRunning(on bool) error
}

// medium is a folder or a share the server may read.
type medium struct {
	path         string
	share, write bool
}

// outcome is what the last page says.
type outcome struct {
	code       string // asked for the first account, "" once there is one
	firewall   error  // could not be opened
	publicHere bool   // Windows calls this network public
}

type pages struct {
	w *window
	h host
	p plan
	o outcome

	settings bool // opened from the Start menu, not at the end of an installation
	failed   string
	copied   bool

	keep     int // uninstall: 0 the data stays, 1 it goes
	from     int // first medium shown
	write    bool
	address  string
	user     string
	password string
	wrong    string // what is wrong with what was typed or chosen
	slow     string // what is under way
}

// work runs f away from the window, then done in it.
func (p *pages) work(f func() error, done func(error)) {
	go func() {
		err := f()
		p.w.do(func() { done(err) })
	}()
}

func (p *pages) welcome(s *sheet) {
	s.logo()
	s.low, s.y = true, s.top
	version := p.p.version
	switch p.p.what {
	case upgrade:
		s.title(fmt.Sprintf(tr("ProtoFlix %s est prêt", "ProtoFlix %s is ready"), version))
		s.para(fmt.Sprintf(tr("Vous avez la version %s. Vos comptes, vos réglages et vos bibliothèques restent. Le serveur s'arrête quelques instants.",
			"You have version %s. Your accounts, settings and libraries stay. The server stops for a moment."), p.p.have))
		s.small(tr("Si la nouvelle version ne répond pas, l'ancienne revient d'elle-même.", "If the new version does not answer, the former one comes back by itself."))
		s.action(contrast, tr("Mettre à jour", "Update"), p.install)
	case repair:
		s.title(tr("ProtoFlix est déjà là", "ProtoFlix is already here"))
		s.para(fmt.Sprintf(tr("La version %s est installée. La réparation remet ses fichiers et ses services en place ; vos comptes, vos réglages et vos bibliothèques restent.",
			"Version %s is installed. A repair puts its files and services back in place; your accounts, settings and libraries stay."), version))
		s.action(contrast, tr("Réparer", "Repair"), p.install)
	default:
		s.title(tr("Votre cinéma, sur ce PC", "Your cinema, on this PC"))
		s.para(tr("ProtoFlix lit vos films, vos séries et votre musique sur la TV, le téléphone et le navigateur. Il démarre avec Windows, même sans session ouverte.",
			"ProtoFlix plays your films, series and music on the TV, the phone and the browser. It starts with Windows, even with nobody signed in."))
		s.small(tr("Il a son propre compte, qui ne voit pas vos documents. Le pare-feu s'ouvre à votre réseau privé, jamais aux réseaux publics.",
			"It has an account of its own, which does not see your documents. The firewall opens to your private network, never to public ones."))
		s.action(contrast, tr("Installer", "Install"), p.install)
	}
	s.action(ghost, tr("Annuler", "Cancel"), p.w.close)
	s.paint(func() {
		w := p.w
		t := tr("Version ", "Version ") + version
		w.write(fSmall, cSecondary, winW-36-w.width(fSmall, t), footY-32, t)
	})
}

// progress is the page of a long work: its steps, and the day that rises.
func (p *pages) progress(title string, steps []string, at *int) func(*sheet) {
	return func(s *sheet) {
		s.logo()
		s.low, s.y, s.spins = true, s.top, !p.w.calm
		s.title(title)
		s.y += 6
		for i, name := range steps {
			y, now := s.y, *at
			state := tr("à venir", "to come")
			switch {
			case i < now:
				state = tr("fait", "done")
			case i == now:
				state = tr("en cours", "under way")
			}
			s.controls = append(s.controls, &control{style: spoken, label: name + ", " + state, box: box{left, y, column, 24}})
			s.paint(func() {
				w, z := p.w, p.w.scale
				f, k := fBody, cDim
				switch {
				case i < now:
					s.icon(iconCheck, left, y+2, 17, cSuccess)
					k = cSecondary
				case i == now:
					f, k = fStrong, cText
					w.pic.Ring((left+0.5)*z, (y+2.5)*z, 16*z, 16*z, 8*z, 2*z, cWhite.Alpha(0.22))
					turn := 0.0
					if !w.calm {
						turn = spin() * 6.2832
					}
					w.pic.Line(2*z, cText, brandart.Arc((left+8.5)*z, (y+10.5)*z, 7*z, turn, turn+1.7)...)
				default:
					w.pic.Fill(brandart.Circle((left+8.5)*z, (y+10.5)*z, 2.5*z), cDim)
				}
				w.write(f, k, left+30, y, name)
			})
			s.y += 31
		}
		s.y += 4
		if p.w.note != "" {
			s.small(p.w.note)
		} else {
			s.small(tr("Cela prend une minute environ.", "This takes about a minute."))
		}
		s.y -= 48 + 14 // no button here
	}
}

func (p *pages) busy(on bool, note string) {
	p.w.busy, p.w.busyNote, p.w.note = on, note, ""
}

// begin shows a step, and lets the day rise a little.
func (p *pages) begin(at *int, of int) func(int) {
	return func(step int) {
		p.w.do(func() {
			*at = step
			p.w.target = float64(step) / float64(of) * 0.92
			p.w.creep = float64(step+1) / float64(of) * 0.92
			p.w.lay(false)
		})
	}
}

func (p *pages) install() {
	title := tr("Installation de ProtoFlix", "Installing ProtoFlix")
	steps := []string{tr("Dossiers et droits", "Folders and rights"), tr("Fichiers de ProtoFlix", "ProtoFlix's files"),
		tr("Premier démarrage", "First start"), tr("Pare-feu et menu Démarrer", "Firewall and Start menu")}
	switch p.p.what {
	case upgrade:
		title = tr("Mise à jour de ProtoFlix", "Updating ProtoFlix")
		steps[1], steps[2] = tr("Nouvelle version, à côté de l'ancienne", "New version, beside the former one"), tr("Démarrage de la nouvelle version", "Starting the new version")
	case repair:
		title = tr("Réparation de ProtoFlix", "Repairing ProtoFlix")
		steps[2] = tr("Démarrage", "Starting")
	}
	at := 0
	p.busy(true, tr("ProtoFlix se met en place. La fenêtre pourra se fermer dans un instant.", "ProtoFlix is being put in place. You can close this window in a moment."))
	p.w.show(p.progress(title, steps, &at))
	p.work(func() (err error) {
		p.o, err = p.h.install(p.p, p.begin(&at, len(steps)))
		return err
	}, func(err error) {
		p.busy(false, "")
		if err != nil {
			p.fail(err)
			return
		}
		p.h.showIcon()
		p.w.code, p.w.target, p.w.creep = exitOK, 1, 1
		p.w.show(p.done)
	})
}

func (p *pages) fail(err error) {
	p.failed = err.Error()
	p.w.code = exitError
	var r refused
	if errors.As(err, &r) {
		p.w.code = exitRefused
	}
	p.w.target, p.w.creep = p.w.light, 0
	p.w.show(p.failure)
}

func (p *pages) failure(s *sheet) {
	s.logo()
	s.low, s.y = true, s.top
	s.title(tr("ProtoFlix n'a pas pu continuer", "ProtoFlix could not go on"))
	s.para(p.failed)
	s.action(contrast, tr("Fermer", "Close"), p.w.close)
	p.copyButton(s, tr("Copier le message", "Copy the message"), p.failed)
}

func (p *pages) copyButton(s *sheet, label, text string) {
	if p.copied {
		label = tr("Copié", "Copied")
	}
	s.action(secondary, label, func() {
		p.copied = clipboard(p.w.hwnd, text)
		p.w.lay(false)
	})
}

func (p *pages) done(s *sheet) {
	s.logo()
	s.low, s.y = true, s.top
	s.title(tr("ProtoFlix est en marche", "ProtoFlix is running"))
	if p.o.code == "" {
		s.para(tr("Vos comptes et vos bibliothèques vous attendent. Les nouveaux films de ce PC s'ajoutent d'eux-mêmes.",
			"Your accounts and libraries are waiting for you. New films on this PC are added by themselves."))
	} else {
		s.para(tr("Il reste à créer votre compte : ouvrez ProtoFlix, puis collez ce code. Il prouve que c'est bien vous.",
			"One thing left, your account: open ProtoFlix, then paste this code. It proves that it is you."))
		y := s.y + 2
		code := p.o.code
		s.controls = append(s.controls, &control{style: spoken, label: tr("Code : ", "Code: ") + code, box: box{left, y, column, 58}})
		s.paint(func() {
			w, z := p.w, p.w.scale
			wide := w.width(fCode, code) + 40
			w.pic.Fill(brandart.RoundRect(left*z, y*z, wide*z, 58*z, 14*z), brandart.Hex(0x000000).Alpha(0.45))
			w.pic.Ring(left*z, y*z, wide*z, 58*z, 14*z, max(z, 1), cWhite.Alpha(0.14))
			w.write(fCode, cText, left+20, y+9, code)
		})
		copyLabel := tr("Copier le code", "Copy the code")
		if p.copied {
			copyLabel = tr("Code copié", "Code copied")
		}
		s.button(secondary, iconCopy, copyLabel, left+p.w.width(fCode, code)+40+12, y+9, func() {
			p.copied = clipboard(p.w.hwnd, code)
			p.w.lay(false)
		})
		s.y = y + 58 + 16
	}
	if p.o.firewall != nil {
		s.notice(iconWarning, cWarning, tr("Le pare-feu de Windows n'a pas pu être ouvert : la TV et le téléphone ne verront pas ProtoFlix. ",
			"Windows' firewall could not be opened: the TV and the phone will not see ProtoFlix. ")+p.o.firewall.Error())
	} else if p.o.publicHere {
		s.notice(iconWarning, cWarning, tr("Windows range votre réseau parmi les réseaux publics : la TV et le téléphone ne verront pas ProtoFlix. Chez vous, choisissez « Réseau privé ».",
			"Windows files your network among public ones: the TV and the phone will not see ProtoFlix. At home, choose \"Private network\"."))
	}
	s.action(contrast, tr("Ouvrir ProtoFlix", "Open ProtoFlix"), func() {
		if p.o.code != "" { // ready to paste, and the page says so
			p.copied = clipboard(p.w.hwnd, p.o.code)
			p.w.lay(false)
		}
		p.h.openPage()
	})
	s.action(secondary, tr("Choisir mes dossiers", "Choose my folders"), func() { p.w.show(p.folders) })
	if p.o.publicHere && p.o.firewall == nil {
		s.action(ghost, tr("Réglages du réseau", "Network settings"), p.h.networkSettings)
	}
}

const (
	shownMedia = 4
	rowH       = 52.0
	listW      = winW - 2*left
)

// folders is where films are: at the end of an installation, and from the
// Start menu afterwards.
func (p *pages) folders(s *sheet) {
	s.logo()
	s.shade, s.y = 0.72, 92
	all := p.h.media()
	p.from = max(min(p.from, len(all)-shownMedia), 0)
	s.heading(tr("Où sont vos films ?", "Where are your films?"))
	s.text(fBody, cSecondary, 23, listW, tr("ProtoFlix ne lit que les dossiers que vous lui ouvrez. Vous les retrouverez en tête de liste en créant une bibliothèque.",
		"ProtoFlix only reads the folders you open to it. You will find them first in the list when you make a library."))
	s.y += 18
	y0 := s.y
	if len(all) == 0 {
		s.paint(func() {
			w, z := p.w, p.w.scale
			w.pic.Ring(left*z, y0*z, listW*z, rowH*2*z, 14*z, max(z, 1), cWhite.Alpha(0.10))
		})
		s.y = y0 + rowH - 24
		x := left + 24.0
		s.paint(func() {
			p.w.write(fStrong, cText, x, y0+30, tr("Aucun dossier pour l'instant", "No folder yet"))
			p.w.write(fSmall, cMuted, x, y0+54, tr("Un disque de ce PC, une clé USB, ou un NAS de la maison.", "A disk of this PC, a USB drive, or a NAS at home."))
		})
		s.controls = append(s.controls, &control{style: spoken, label: tr("Aucun dossier pour l'instant", "No folder yet"), box: box{left, y0, listW, rowH * 2}})
	}
	shown := all[p.from:min(p.from+shownMedia, len(all))]
	for i, m := range shown {
		y := y0 + float64(i)*(rowH+8)
		kind := tr("Lecture seule", "Read only")
		if m.write {
			kind = tr("Lecture et rangement des téléchargements", "Reading, and putting downloads away")
		}
		mark := iconFolder
		if m.share {
			mark, kind = iconShare, tr("NAS ou autre PC", "NAS or another PC")
		}
		s.controls = append(s.controls, &control{style: spoken, label: m.path + ", " + kind, box: box{left, y, listW - 130, rowH}})
		s.paint(func() {
			w, z := p.w, p.w.scale
			w.pic.Fill(brandart.RoundRect(left*z, y*z, listW*z, rowH*z, 14*z), cWhite.Alpha(0.06))
			s.icon(mark, left+18, y+15, 22, cSecondary)
			w.write(fStrong, cText, left+56, y+7, w.shorten(fStrong, m.path, listW-56-140))
			w.write(fSmall, cMuted, left+56, y+28, kind)
		})
		label := tr("Retirer", "Remove")
		wide := s.buttonWidth(ghost, label, noIcon)
		c := s.button(ghost, noIcon, label, left+listW-wide-8, y+6, func() {
			p.wrong, p.slow = "", fmt.Sprintf(tr("Fermeture de %s…", "Closing %s…"), m.path)
			p.w.show(p.folders)
			p.work(func() error { return p.h.forget(m) }, p.after)
		})
		c.off = p.slow != ""
	}
	y := y0 + shownMedia*(rowH+8) + 6
	if len(all) > shownMedia {
		t := fmt.Sprintf(tr("%d à %d sur %d", "%d to %d of %d"), p.from+1, p.from+len(shown), len(all))
		s.paint(func() { p.w.write(fSmall, cMuted, left, y, t) })
		s.wheel = func(down bool) {
			if down {
				p.from++
			} else {
				p.from--
			}
			p.w.lay(false)
		}
		x := left + p.w.width(fSmall, t) + 12
		if p.from > 0 {
			c := s.button(ghost, noIcon, tr("Précédents", "Previous"), x, y-11, func() { p.from -= shownMedia; p.w.lay(false) })
			x += c.box.w
		}
		if p.from+shownMedia < len(all) {
			s.button(ghost, noIcon, tr("Suivants", "Next"), x, y-11, func() { p.from += shownMedia; p.w.lay(false) })
		}
	} else if p.slow != "" || p.wrong != "" {
		s.y = y0 + max(float64(len(shown))*(rowH+8), rowH*2+8) + 8
		if p.slow != "" {
			s.text(fSmall, cSecondary, 19, listW, p.slow)
		} else {
			s.notice(iconWarning, cDanger, p.wrong)
		}
	}
	add := func(label string, on func()) *control {
		if s.foot == 0 {
			s.foot = left
		}
		c := s.add(&control{style: secondary, label: label, icon: iconPlus, on: on, off: p.slow != "", box: box{s.foot, footY - 48, s.buttonWidth(secondary, label, iconPlus), 48}})
		s.foot += c.box.w + 10
		return c
	}
	folder := add(tr("Un dossier de ce PC", "A folder of this PC"), p.addFolder)
	add(tr("Un NAS", "A NAS"), func() {
		p.address, p.user, p.password, p.wrong = `\\`, "", "", ""
		p.w.show(p.nas)
	})
	end, leave := tr("Terminé", "Done"), func() { p.w.show(p.done) }
	if p.settings {
		end, leave = tr("Fermer", "Close"), p.w.close
	}
	st := contrast
	if len(all) == 0 {
		st, s.first = ghost, folder
	}
	wide := s.buttonWidth(st, end, noIcon)
	s.add(&control{style: st, label: end, on: leave, box: box{winW - left - wide, footY - 48, wide, 48}})
	s.back = leave
	if p.settings {
		p.serverState(s)
	}
}

// serverState is, at the top right, whether the server runs, and its switch.
func (p *pages) serverState(s *sheet) {
	on := p.h.running()
	label, k, act := tr("ProtoFlix est arrêté", "ProtoFlix is stopped"), cDim, tr("Démarrer", "Start")
	if on {
		label, k, act = tr("ProtoFlix est en marche", "ProtoFlix is running"), cSuccess, tr("Arrêter", "Stop")
	}
	wide := s.buttonWidth(ghost, act, noIcon)
	x := winW - left - wide + 16
	c := s.button(ghost, noIcon, act, x, 30, func() {
		p.wrong, p.slow = "", tr("Un instant…", "One moment…")
		p.w.show(p.folders)
		p.work(func() error { return p.h.setRunning(!on) }, p.after)
	})
	c.off = p.slow != ""
	tw := p.w.width(fSmall, label)
	s.controls = append(s.controls, &control{style: spoken, label: label, box: box{x - tw - 24, 40, tw + 20, 20}})
	s.paint(func() {
		z := p.w.scale
		p.w.write(fSmall, cSecondary, x-tw-4, 40, label)
		p.w.pic.Fill(brandart.Circle((x-tw-15)*z, 50*z, 4*z), k)
	})
}

// after ends a small work of the page of folders.
func (p *pages) after(err error) {
	p.slow, p.wrong = "", p.explain(err)
	p.w.show(p.folders)
}

func (p *pages) addFolder() {
	p.wrong = ""
	path := pickFolder(p.w.hwnd, tr("Où sont vos films ?", "Where are your films?"), tr("Choisir ce dossier", "Choose this folder"))
	if path == "" {
		return
	}
	p.address, p.write = path, false
	p.w.show(p.folderRights)
}

// folderRights asks what the server may do in a folder just chosen.
func (p *pages) folderRights(s *sheet) {
	s.logo()
	s.shade, s.low, s.y = 0.45, true, s.top
	s.heading(tr("Ouvrir ce dossier à ProtoFlix", "Open this folder to ProtoFlix"))
	s.text(fStrong, cText, 23, column+120, p.w.shorten(fStrong, p.address, column+120))
	s.y += 20
	at := new(int)
	if p.write {
		*at = 1
	}
	pick := func(write bool) func() { return func() { p.write = write; p.w.repaint() } }
	s.choice(at, 0, tr("Lire seulement", "Read only"), tr("Vos fichiers ne peuvent pas être changés. C'est assez pour tout regarder.", "Your files cannot be changed. It is enough to watch everything.")).on = pick(false)
	s.choice(at, 1, tr("Lire et ranger", "Read and put away"), tr("ProtoFlix pourra aussi y déposer des téléchargements, et y supprimer un film quand vous le demandez.",
		"ProtoFlix can also put downloads there, and delete a film when you ask for it.")).on = pick(true)
	s.action(contrast, tr("Ouvrir ce dossier", "Open this folder"), func() {
		path, write := p.address, p.write
		p.slow = fmt.Sprintf(tr("Ouverture de %s… Un grand dossier demande quelques minutes.", "Opening %s… A large folder takes a few minutes."), filepath.Base(path))
		p.w.show(p.folders)
		p.work(func() error { return p.h.openFolder(path, write) }, p.after)
	})
	back := func() { p.w.show(p.folders) }
	s.action(ghost, tr("Retour", "Back"), back)
	s.back = back
}

func (p *pages) nas(s *sheet) {
	s.logo()
	s.shade, s.y = 0.45, 100
	s.heading(tr("Ouvrir un NAS à ProtoFlix", "Open a NAS to ProtoFlix"))
	s.text(fBody, cSecondary, 23, column+80, tr("Donnez l'adresse du partage et un compte du NAS. Windows garde le mot de passe scellé, sur ce PC seulement.",
		"Give the share's address and an account of the NAS. Windows keeps the password sealed, on this PC only."))
	s.y += 18
	s.first = s.field(tr("Adresse du partage", "Address of the share"), tr(`\\nas\films`, `\\nas\films`), &p.address, false, column)
	s.field(tr("Nom d'utilisateur", "User name"), "", &p.user, false, column)
	s.field(tr("Mot de passe", "Password"), "", &p.password, true, column)
	if p.wrong != "" {
		s.notice(iconWarning, cDanger, p.wrong)
	}
	label := tr("Connecter", "Connect")
	if p.slow != "" {
		label = tr("Essai en cours…", "Trying…")
	}
	c := s.action(contrast, label, func() {
		path, err := winapp.ShareRoot(p.address)
		if err != nil {
			p.wrong = tr(`Une adresse s'écrit \\nas\films : le nom ou l'adresse IP du NAS, puis le nom du partage.`, `An address is written \\nas\films: the name or IP address of the NAS, then the name of the share.`)
			p.w.show(p.nas)
			return
		}
		p.wrong, p.slow = "", label
		p.w.lay(false)
		user, password := p.user, p.password
		p.work(func() error { return p.h.openShare(path, user, password) }, func(err error) {
			p.slow = ""
			if err != nil {
				p.w.read() // typed in the meantime
				p.wrong = p.explain(err)
				p.w.show(p.nas)
				return
			}
			p.password = ""
			p.w.show(p.folders)
		})
	})
	c.off = p.slow != ""
	back := func() { p.wrong, p.password = "", ""; p.w.show(p.folders) }
	g := s.action(ghost, tr("Retour", "Back"), back)
	g.off = p.slow != ""
	if p.slow == "" {
		s.back = back
	}
}

// explain says an error with what to do about it.
func (p *pages) explain(err error) string {
	is := func(all ...windows.Errno) bool {
		for _, e := range all {
			if errors.Is(err, e) {
				return true
			}
		}
		return false
	}
	switch {
	case err == nil:
		return ""
	case errors.Is(err, winapp.ErrShare):
		return tr("Ce dossier est sur une autre machine : ajoutez-le avec « Un NAS ».", "This folder is on another machine: add it with \"A NAS\".")
	case errors.Is(err, winapp.ErrTooWide):
		return tr("Ce dossier contient bien plus que des films (Windows, des programmes ou tout votre profil). Choisissez un dossier plus précis.",
			"This folder holds far more than films (Windows, programs or your whole profile). Choose a narrower one.")
	case is(windows.ERROR_LOGON_FAILURE, windows.ERROR_INVALID_PASSWORD, windows.ERROR_ACCOUNT_RESTRICTION):
		return tr("Le NAS refuse ce nom ou ce mot de passe.", "The NAS refuses this name or password.")
	case is(windows.ERROR_BAD_NETPATH, windows.ERROR_NETWORK_UNREACHABLE, windows.ERROR_HOST_UNREACHABLE, windows.ERROR_SEM_TIMEOUT):
		return tr("Aucune machine ne répond à cette adresse. Vérifiez qu'elle est allumée, ou essayez son adresse IP.", "No machine answers at this address. Check that it is on, or try its IP address.")
	case is(windows.ERROR_BAD_NET_NAME):
		return tr("Le NAS répond, mais n'a pas de partage de ce nom.", "The NAS answers, but has no share of this name.")
	case errors.Is(err, fs.ErrPermission):
		return tr("Windows refuse l'accès à ce dossier.", "Windows refuses access to this folder.")
	}
	return err.Error()
}

func (p *pages) removal(s *sheet) {
	s.logo()
	s.low, s.y = true, s.top
	s.title(tr("Désinstaller ProtoFlix", "Uninstall ProtoFlix"))
	s.para(tr("Vos films ne sont pas touchés. Que faire de vos comptes, de vos réglages et de votre historique ?", "Your films are not touched. What about your accounts, settings and history?"))
	s.y += 4
	keep := s.choice(&p.keep, 0, tr("Les garder", "Keep them"), tr("Tout sera là si vous réinstallez ProtoFlix.", "Everything will be there if you install ProtoFlix again."))
	erase := s.choice(&p.keep, 1, tr("Tout effacer", "Erase everything"), tr("Avec les sauvegardes de ce PC. C'est définitif.", "Along with the backups on this PC. This is final."))
	keep.on, erase.on = func() { p.w.lay(false) }, func() { p.w.lay(false) }
	label := tr("Désinstaller", "Uninstall")
	if p.keep == 1 {
		label = tr("Désinstaller et tout effacer", "Uninstall and erase everything")
	}
	s.action(danger, label, p.uninstall)
	cancel := s.action(ghost, tr("Annuler", "Cancel"), p.w.close)
	s.first, s.back = cancel, p.w.close
}

func (p *pages) uninstall() {
	purge := p.keep == 1
	steps := []string{tr("Arrêt du serveur", "Stopping the server"), tr("Retrait des services et des fichiers", "Removing the services and files")}
	if purge {
		steps = append(steps, tr("Effacement des données", "Erasing the data"))
	}
	at := 0
	p.busy(true, tr("ProtoFlix s'en va. La fenêtre pourra se fermer dans un instant.", "ProtoFlix is leaving. You can close this window in a moment."))
	p.w.show(p.progress(tr("Désinstallation", "Uninstalling"), steps, &at))
	p.work(func() error {
		return p.h.uninstall(purge, func(step int) {
			p.w.do(func() {
				at = step
				p.w.target, p.w.creep = 0, 0 // the night falls
				p.w.lay(false)
			})
		})
	}, func(err error) {
		p.busy(false, "")
		if err != nil {
			p.fail(err)
			return
		}
		p.w.code = exitOK
		p.w.show(func(s *sheet) {
			s.logo()
			s.low, s.y = true, s.top
			s.title(tr("ProtoFlix est désinstallé", "ProtoFlix is uninstalled"))
			if purge {
				s.para(tr("Ses données sont effacées. Vos films sont toujours là où vous les avez rangés.", "Its data is erased. Your films are still where you put them."))
			} else {
				s.para(tr("Vos films sont toujours là, et vos comptes vous attendent si vous revenez.", "Your films are still there, and your accounts are waiting if you come back."))
			}
			s.action(contrast, tr("Fermer", "Close"), p.w.close)
		})
	})
}

// start opens the window on what this program is asked.
func start(h host, o options, first func(*pages)) (int, error) {
	w, err := newWindow()
	if err != nil {
		return exitError, err
	}
	p := &pages{w: w, h: h}
	switch {
	case first != nil:
		first(p)
	case o.uninstall:
		w.light, w.target = 0.9, 0.9
		if o.purge {
			p.keep = 1
		}
		w.show(p.removal)
	case o.folders:
		w.light, w.target, w.code, p.settings = 0.5, 0.5, exitOK, true
		w.show(p.folders)
	default:
		if p.p, err = h.look(); err != nil {
			p.fail(err)
			break
		}
		// A first breath of light: the page is alive before anything is pressed.
		w.target = 0.10
		w.show(p.welcome)
	}
	return w.run(), nil
}
