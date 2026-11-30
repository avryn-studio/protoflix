package review

import (
	"fmt"
	"io"
	"sort"
	"strings"
)

// Markdown writes the reviewer's sheet: the verdict of the automatic review, then
// what the module contacts and why, what it reads, shows and keeps, its logic
// event by event, and a guided trial. In French, the reviewer's language.
func Markdown(r *Report, w io.Writer) error {
	var b strings.Builder
	p := func(format string, a ...any) { fmt.Fprintf(&b, format+"\n", a...) }
	title := r.Name
	if title == "" {
		title = r.Module
	}
	p("# Relecture : %s", title)
	p("")
	p("`%s` version %s", r.Module, r.Version)
	p("")
	if r.Passed {
		p("**Vérification automatique : passée.** La décision reste au relecteur.")
	} else {
		p("**Vérification automatique : refusée.** Le module ne peut pas être publié en l'état.")
	}
	p("")
	byLevel := map[string][]Finding{}
	for _, f := range r.Findings {
		byLevel[f.Level] = append(byLevel[f.Level], f)
	}
	for _, lv := range []struct{ level, title string }{{Block, "Refus"}, {Warn, "À regarder"}, {Info, "Pour information"}} {
		if len(byLevel[lv.level]) == 0 {
			continue
		}
		p("## %s", lv.title)
		p("")
		for _, f := range byLevel[lv.level] {
			where := ""
			if f.Node != "" {
				where = " (carte `" + f.Node + "`"
				if f.Function != "" {
					where += ", fonction `" + f.Function + "`"
				}
				where += ")"
			}
			p("- `%s`%s : %s", f.Rule, where, f.Message)
		}
		p("")
	}
	s := r.Sheet
	if s == nil {
		_, err := io.WriteString(w, b.String())
		return err
	}
	p("## Ce que fait le module")
	p("")
	p("%s", strings.TrimSpace(s.Description))
	p("")
	p("Catégorie : %s. %d cartes, %d fonctions.", s.Category, s.Cards, s.Functions)
	p("")
	p("## Ce qu'il contacte, et pourquoi")
	p("")
	if len(s.Contacts) == 0 {
		p("Rien : il n'appelle aucun réseau.")
	}
	for _, c := range s.Contacts {
		switch {
		case c.Configured:
			p("- **l'adresse que l'administrateur saisit** dans le réglage `%s`, sur son réseau local s'il le coche : %s", c.Host, c.Why)
		case c.Resolves != nil && !*c.Resolves:
			p("- **%s** (ne répond pas au DNS) : %s", c.Host, c.Why)
		default:
			p("- **%s** : %s", c.Host, c.Why)
		}
		if len(c.Receives) > 0 {
			var what []string
			for _, r := range c.Receives {
				if key, ok := strings.CutPrefix(r, "secret:"); ok {
					what = append(what, "le secret `"+key+"`")
				} else {
					what = append(what, "ce que chacun regarde")
				}
			}
			p("  - y envoie : %s", strings.Join(what, ", "))
		}
	}
	p("")
	if len(s.Secrets) > 0 {
		p("Secrets lus : %s. Ils ne peuvent aller que dans un en-tête ou le corps d'une requête, vers les hôtes ci-dessus.", strings.Join(s.Secrets, ", "))
		p("")
	}
	p("## Ce qu'il demande à l'administrateur")
	p("")
	if len(s.Settings) == 0 {
		p("Aucun réglage.")
	}
	for _, x := range s.Settings {
		req := ""
		if x.Required {
			req = ", obligatoire"
		}
		p("- `%s` « %s » (%s%s)", x.Key, x.Label, x.Type, req)
	}
	p("")
	p("## Ce qu'il montre")
	p("")
	for _, x := range s.Surfaces {
		var clients []string
		for c, on := range x.Clients {
			if on {
				clients = append(clients, c)
			}
		}
		sort.Strings(clients)
		p("- `%s` « %s » : %s, public %s, affichée par défaut sur %s", x.Name, x.Label, x.Placement, x.Audience, strings.Join(clients, ", "))
		if len(x.Actions) > 0 {
			p("  - actions : %s", strings.Join(x.Actions, ", "))
		}
	}
	p("")
	if len(s.Images) > 0 {
		p("Images :")
		for _, x := range s.Images {
			p("- `%s` (%s, %d octets)", x.Name, x.Type, x.Size)
		}
		p("")
	}
	if len(s.Screens) > 0 {
		p("## Ses écrans")
		p("")
		for _, sc := range s.Screens {
			p("### `%s`", sc.Surface)
			p("")
			if len(sc.Values) > 0 {
				p("Valeurs données par la logique : %s.", strings.Join(sc.Values, ", "))
				p("")
			}
			for _, l := range sc.Lines {
				p("%s", l)
			}
			p("")
		}
	}
	p("## Ce qu'il garde")
	p("")
	if s.Storage {
		p("Des valeurs, par personne (sous un pseudonyme) ou pour tous, dans son dossier de données, 1 Mio par personne et 4 Mio pour le module au plus.")
	} else {
		p("Rien.")
	}
	if s.TimerMin > 0 {
		p("")
		p("Il s'exécute seul toutes les %d minutes au moins.", s.TimerMin)
	}
	p("")
	p("## Sa logique, événement par événement")
	p("")
	for _, o := range s.Outline {
		p("### %s (`%s`)", o.Kind, o.Event)
		p("")
		if len(o.Steps) == 0 {
			p("Rien n'est relié.")
		}
		for _, st := range o.Steps {
			trimmed := strings.TrimLeft(st, " ")
			p("%s- %s", st[:len(st)-len(trimmed)], trimmed)
		}
		p("")
	}
	p("## Essai guidé")
	p("")
	p("Sans réseau, avec les valeurs par défaut des réglages :")
	p("")
	for _, t := range s.Trials {
		switch {
		case t.Shown:
			p("- `%s` s'affiche (%d étapes).", t.Surface, t.Steps)
		case t.Offline:
			p("- `%s` a besoin du réseau ou de ses réglages : à essayer sur un serveur, réglages remplis.", t.Surface)
		default:
			p("- `%s` échoue : %s", t.Surface, t.Error)
		}
	}
	p("")
	p("À faire par le relecteur : installer le fichier sur un serveur d'essai, remplir les réglages, ouvrir chaque écran sur le site et la TV, essayer chaque action, et vérifier que les textes et les images respectent les règles de contenu.")
	_, err := io.WriteString(w, b.String())
	return err
}
