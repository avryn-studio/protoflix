// Command exemple_surfaces shows a module in the clients (ADR 0030): it uses every
// block of version 1 and every placement, so the web and the TV can be tried on it
// from end to end. It is never published: it loads from a developer's folder.
//
// It keeps a counter and notes per person, under the pseudonym the server gives it:
// it never learns who that is.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/modules/protocol"
	"protoflix/server/modules/internal/kit"
)

const moduleID = "exemple.surfaces"

var version = "dev"

// person is what the module keeps for one pseudonym.
type person struct {
	Count int               `json:"count"`
	Notes []note            `json:"notes"`
	Marks map[string]string `json:"marks"` // item id → mark
}

type note struct {
	ID    string `json:"id"`
	Text  string `json:"text"`
	Mood  string `json:"mood"`
	Stars int    `json:"stars"`
	At    string `json:"at"`
}

// store keeps one file per pseudonym, in the module's own folder.
type store struct {
	dir string
	mu  sync.Mutex
	now func() time.Time
}

var subjectPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)

func (s *store) path(subject string) (string, error) {
	if !subjectPattern.MatchString(subject) {
		return "", fmt.Errorf("bad subject")
	}
	return filepath.Join(s.dir, "people", subject+".json"), nil
}

func (s *store) load(subject string) (person, error) {
	p, err := s.path(subject)
	if err != nil {
		return person{}, err
	}
	var out person
	b, err := os.ReadFile(p)
	if err == nil {
		err = json.Unmarshal(b, &out)
	} else if os.IsNotExist(err) {
		err = nil
	}
	if out.Marks == nil {
		out.Marks = map[string]string{}
	}
	return out, err
}

func (s *store) save(subject string, v person) error {
	p, err := s.path(subject)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	b, _ := json.Marshal(v)
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// Blocks, as the schema writes them (api/surfaces/schema.json).
type obj = map[string]any

func text(fr, en, locale string) string {
	if strings.HasPrefix(locale, "en") {
		return en
	}
	return fr
}

func open(surface string, params obj) obj {
	a := obj{"type": "open_surface", "surface": surface}
	if params != nil {
		a["params"] = params
	}
	return a
}

func invoke(action string, extra obj) obj {
	a := obj{"type": "invoke", "action": action}
	for k, v := range extra {
		a[k] = v
	}
	return a
}

// render gives a surface for a person.
func (s *store) render(r protocol.SurfaceRequest) (obj, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.load(r.Subject)
	if err != nil {
		return nil, err
	}
	t := func(fr, en string) string { return text(fr, en, r.Locale) }
	switch r.Surface {
	case "page":
		blocks := []any{
			obj{"type": "stats", "items": []any{
				obj{"label": t("Compteur", "Counter"), "value": fmt.Sprint(p.Count), "tone": "neutral"},
				obj{"label": t("Notes", "Notes"), "value": fmt.Sprint(len(p.Notes)), "tone": "ok"},
				obj{"label": t("Public", "Audience"), "value": r.Audience, "tone": "progress"},
			}},
			obj{"type": "text", "text": t("Ce module de démonstration montre chaque bloc. Ce qu'il garde est à vous seul, sous un pseudonyme.",
				"This demo module shows every block. What it keeps is yours alone, under a pseudonym.")},
			obj{"type": "actions", "items": []any{
				obj{"label": t("Compter", "Count"), "icon": "plus", "style": "primary", "action": invoke("count", nil)},
				obj{"label": t("Écrire une note", "Write a note"), "icon": "book-open", "action": open("notes", nil)},
				obj{"label": t("Tout effacer", "Erase everything"), "icon": "trash-2", "action": invoke("erase",
					obj{"confirm": t("Effacer le compteur et les notes ?", "Erase the counter and the notes?"), "destructive": true})},
			}},
			obj{"type": "notice", "text": t("Une démonstration : rien ici ne touche à vos bibliothèques.", "A demo: nothing here touches your libraries."), "tone": "warning"},
		}
		section := obj{"type": "section", "title": t("Notes", "Notes"), "subtitle": t("Les plus récentes d'abord", "Newest first")}
		if len(p.Notes) == 0 {
			section["blocks"] = []any{obj{"type": "empty", "title": t("Aucune note", "No notes"),
				"text": t("Écrivez-en une pour la voir ici.", "Write one to see it here.")}}
		} else {
			var items []any
			for i := len(p.Notes) - 1; i >= 0; i-- {
				n := p.Notes[i]
				items = append(items, obj{"id": n.ID, "title": n.Text, "detail": n.Mood + " · " + n.At, "value": strings.Repeat("★", n.Stars),
					"progress": float64(n.Stars) / 5, "tone": tone(n.Stars), "image": obj{"asset": "note.png"},
					"action": invoke("delete_note", obj{"params": obj{"id": n.ID}, "confirm": t("Effacer cette note ?", "Erase this note?"), "destructive": true})})
			}
			section["blocks"] = []any{obj{"type": "list", "items": items}}
		}
		blocks = append(blocks, section, obj{"type": "section", "title": t("Cartes", "Cards"), "blocks": []any{
			obj{"type": "cards", "shape": "square", "items": []any{
				obj{"id": "a", "title": t("Compteur", "Counter"), "subtitle": fmt.Sprint(p.Count), "badge": "1", "image": obj{"asset": "logo.png"},
					"progress": min(float64(p.Count)/10, 1), "tone": "progress", "action": invoke("count", nil)},
				obj{"id": "b", "title": t("Notes", "Notes"), "image": obj{"asset": "note.png"}, "action": open("notes", nil)},
			}},
		}})
		return obj{"title": t("Démonstration", "Demo"), "blocks": blocks}, nil
	case "notes":
		return obj{"title": t("Nouvelle note", "New note"), "blocks": []any{s.noteForm(r.Locale, "")}}, nil
	case "row":
		var items []any
		for i := len(p.Notes) - 1; i >= 0 && len(items) < 10; i-- {
			n := p.Notes[i]
			items = append(items, obj{"id": n.ID, "title": n.Text, "subtitle": n.At, "image": obj{"asset": "note.png"}, "action": open("page", nil)})
		}
		if len(items) == 0 {
			return obj{"blocks": []any{obj{"type": "empty", "title": t("Pas encore de note", "No note yet")}}}, nil
		}
		return obj{"blocks": []any{obj{"type": "cards", "shape": "wide", "items": items}}}, nil
	case "title":
		mark := p.Marks[r.Context.ItemID]
		if mark == "" {
			mark = t("aucune", "none")
		}
		return obj{"blocks": []any{obj{"type": "section", "title": t("Votre marque", "Your mark"), "blocks": []any{
			obj{"type": "text", "text": t("Marque pour cette œuvre : ", "Mark for this work: ") + mark},
			obj{"type": "actions", "items": []any{obj{"label": t("Changer", "Change"), "icon": "star", "action": invoke("mark", nil)}}},
		}}}}, nil
	case "button":
		return obj{"blocks": []any{obj{"type": "actions", "items": []any{
			obj{"label": t("Marquer", "Mark"), "icon": "star", "style": "secondary", "action": invoke("mark", nil)}}}}}, nil
	case "player":
		at := time.Duration(r.Context.PositionMS) * time.Millisecond
		return obj{"blocks": []any{obj{"type": "list", "items": []any{
			obj{"id": "pos", "title": t("Position", "Position"), "value": fmt.Sprintf("%d:%02d", int(at.Minutes()), int(at.Seconds())%60), "tone": "neutral"},
		}}}}, nil
	}
	return nil, protocol.Errorf(protocol.CodeBadRequest, "no surface %s", r.Surface)
}

func tone(stars int) string {
	switch {
	case stars >= 4:
		return "ok"
	case stars <= 1:
		return "warning"
	}
	return "neutral"
}

func (s *store) noteForm(locale, mood string) obj {
	t := func(fr, en string) string { return text(fr, en, locale) }
	if mood == "" {
		mood = "calm"
	}
	return obj{"type": "form", "id": "note", "fields": []any{
		obj{"key": "text", "label": t("Note", "Note"), "type": "text", "required": true, "max_length": 120},
		obj{"key": "mood", "label": t("Humeur", "Mood"), "type": "choice", "value": mood, "choices": []any{
			obj{"value": "calm", "label": t("Calme", "Calm")}, obj{"value": "happy", "label": t("Joyeuse", "Happy")}}},
		obj{"key": "stars", "label": t("Étoiles", "Stars"), "type": "int", "value": 3, "min": 0, "max": 5},
		obj{"key": "pinned", "label": t("Épinglée", "Pinned"), "type": "bool", "value": false},
	}, "submit": obj{"label": t("Garder", "Keep"), "action": invoke("add_note", nil)}}
}

// act runs an action, and says what the client does next.
func (s *store) act(r protocol.SurfaceActionRequest) (obj, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.load(r.Subject)
	if err != nil {
		return nil, err
	}
	t := func(fr, en string) string { return text(fr, en, r.Locale) }
	switch r.Action {
	case "count":
		p.Count++
		if err := s.save(r.Subject, p); err != nil {
			return nil, err
		}
		return obj{"type": "toast", "text": t("Compteur : ", "Counter: ") + fmt.Sprint(p.Count), "tone": "ok"}, nil
	case "erase":
		if err := s.save(r.Subject, person{}); err != nil {
			return nil, err
		}
		return obj{"type": "refresh"}, nil
	case "add_note":
		txt, _ := r.Values["text"].(string)
		txt = strings.TrimSpace(txt)
		if txt == "" {
			return obj{"type": "form", "form": s.noteForm(r.Locale, "")}, nil
		}
		mood, _ := r.Values["mood"].(string)
		stars, _ := r.Values["stars"].(float64)
		p.Notes = append(p.Notes, note{ID: fmt.Sprintf("n%d", s.now().UnixNano()), Text: txt, Mood: mood, Stars: int(stars),
			At: s.now().Format("2006-01-02 15:04")})
		if len(p.Notes) > 200 {
			p.Notes = p.Notes[len(p.Notes)-200:]
		}
		if err := s.save(r.Subject, p); err != nil {
			return nil, err
		}
		return obj{"type": "open_surface", "surface": "page"}, nil
	case "delete_note":
		id := r.Params["id"]
		for i, n := range p.Notes {
			if n.ID == id {
				p.Notes = append(p.Notes[:i], p.Notes[i+1:]...)
				break
			}
		}
		if err := s.save(r.Subject, p); err != nil {
			return nil, err
		}
		return obj{"type": "refresh"}, nil
	case "mark":
		item := r.Context.ItemID
		if item == "" {
			return obj{"type": "toast", "text": t("Aucune œuvre", "No work"), "tone": "warning"}, nil
		}
		if p.Marks[item] == "" {
			p.Marks[item] = "★"
		} else {
			delete(p.Marks, item)
		}
		if err := s.save(r.Subject, p); err != nil {
			return nil, err
		}
		if r.Surface == "title" {
			return obj{"type": "refresh"}, nil
		}
		return obj{"type": "open_item", "item_id": item}, nil
	}
	return nil, protocol.Errorf(protocol.CodeBadRequest, "no action %s", r.Action)
}

// forget drops what is kept for a pseudonym: its account is gone.
func (s *store) forget(subject string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.path(subject)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

type module struct{ kit.Base }

func (m *module) Check(context.Context) protocol.CheckResult {
	return protocol.CheckResult{State: protocol.CheckOK}
}

func main() {
	s := &store{dir: ".", now: time.Now}
	kit.Run(moduleID, version, &module{}, func(ctx context.Context, method string, params json.RawMessage) (any, error) {
		switch method {
		case protocol.MethodSurfaceRender:
			var r protocol.SurfaceRequest
			if err := json.Unmarshal(params, &r); err != nil {
				return nil, protocol.Errorf(protocol.CodeBadRequest, "%s", method)
			}
			return s.render(r)
		case protocol.MethodSurfaceAction:
			var r protocol.SurfaceActionRequest
			if err := json.Unmarshal(params, &r); err != nil {
				return nil, protocol.Errorf(protocol.CodeBadRequest, "%s", method)
			}
			return s.act(r)
		case protocol.MethodSubjectForget:
			var f protocol.SubjectForget
			if err := json.Unmarshal(params, &f); err != nil {
				return nil, protocol.Errorf(protocol.CodeBadRequest, "%s", method)
			}
			return nil, s.forget(f.Subject)
		}
		return nil, protocol.Errorf(protocol.CodeUnknown, "%s", method)
	})
}
