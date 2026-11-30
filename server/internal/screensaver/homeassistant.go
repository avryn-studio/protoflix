package screensaver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/platform/outbound"
)

const (
	haTTL      = 30 * time.Second
	maxEntries = 8 // items in an entities or tasks card
)

// EntitiesCard is the « entities » card.
type EntitiesCard struct {
	Kind  string       `json:"kind"`
	Title string       `json:"title,omitempty"`
	Items []EntityItem `json:"items"`
}

// EntityItem is one entity, already worded.
type EntityItem struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Icon  string `json:"icon,omitempty"`
	Tone  string `json:"tone,omitempty"`
}

// TasksCard is the « tasks » card: one to-do list.
type TasksCard struct {
	Kind  string     `json:"kind"`
	Title string     `json:"title"`
	Items []TaskItem `json:"items"`
	More  int        `json:"more,omitempty"`
}

// TaskItem is one task.
type TaskItem struct {
	Text string `json:"text"`
	Done bool   `json:"done"`
}

// haState is an entity as Home Assistant's REST API gives it.
type haState struct {
	EntityID   string         `json:"entity_id"`
	State      string         `json:"state"`
	Attributes map[string]any `json:"attributes"`
}

type haTodo struct {
	Summary string `json:"summary"`
	Status  string `json:"status"` // needs_action, completed
}

// homeAssistant reads the chosen entities, only while scenes are asked for.
type homeAssistant struct {
	tune func(*outbound.Options)
	now  func() time.Time

	mu      sync.Mutex
	client  *outbound.Client // reaches the configured host only, even private
	host    string
	at      time.Time
	key     string // what the cache was read for
	states  map[string]haState
	todos   map[string][]haTodo
	lastErr error
}

func newHomeAssistant(o Options) *homeAssistant {
	return &homeAssistant{tune: o.HAOptions, now: o.Now}
}

// reconfigure makes the client for the configured host; no network.
func (h *homeAssistant) reconfigure(c config) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.states, h.todos, h.key, h.lastErr = nil, nil, "", nil
	if !c.on || !c.ha || c.haURL == nil {
		h.client, h.host = nil, ""
		return
	}
	if h.client != nil && h.host == c.haURL.Host {
		return
	}
	// The one exception to « no private address » (ADR 0043): this host and no
	// other, never link-local, never this server's own ports, no redirect.
	o := outbound.Options{Hosts: []string{c.haURL.Host}, LocalNetwork: true, AllowHTTP: true, NoRedirects: true,
		Timeout: 8 * time.Second, MaxBody: 8 << 20}
	if h.tune != nil {
		h.tune(&o)
	}
	h.client, h.host = outbound.New(o), c.haURL.Host
}

func (h *homeAssistant) header(c config) http.Header {
	return http.Header{"Authorization": {"Bearer " + c.haToken}, "Content-Type": {"application/json"}}
}

// ping checks the address and the token.
func (h *homeAssistant) ping(ctx context.Context, c config) error {
	h.mu.Lock()
	cl := h.client
	h.mu.Unlock()
	if cl == nil {
		return errors.New("pas configuré")
	}
	resp, err := cl.Get(ctx, c.haURL.String()+"/api/", h.header(c))
	if err != nil {
		return err
	}
	return statusErr(resp.Status)
}

func statusErr(status int) error {
	switch {
	case status == 200:
		return nil
	case status == 401 || status == 403:
		return errors.New("jeton d’accès refusé")
	default:
		return fmt.Errorf("réponse %d", status)
	}
}

// cards returns the entities card and one card per to-do list.
func (h *homeAssistant) cards(ctx context.Context, c config, lang string) ([]any, error) {
	states, todos, err := h.read(ctx, c)
	if err != nil {
		return nil, err
	}
	var out []any
	ent := &EntitiesCard{Kind: "entities", Title: word(lang, "Maison", "Home")}
	for _, ref := range c.entities {
		if strings.HasPrefix(ref.ID, "todo.") {
			continue
		}
		st, ok := states[ref.ID]
		if !ok || len(ent.Items) == maxEntries {
			continue
		}
		ent.Items = append(ent.Items, entityItem(ref, st, lang))
	}
	if len(ent.Items) > 0 {
		out = append(out, ent)
	}
	for _, ref := range c.entities {
		items, ok := todos[ref.ID]
		if !ok || len(items) == 0 {
			continue
		}
		title := ref.Label
		if title == "" {
			title = friendly(states[ref.ID], ref.ID)
		}
		card := &TasksCard{Kind: "tasks", Title: clip(title, 40), Items: []TaskItem{}}
		ordered := slices.Clone(items)
		slices.SortStableFunc(ordered, func(a, b haTodo) int { // what is left to do first
			return boolInt(a.Status == "completed") - boolInt(b.Status == "completed")
		})
		for _, t := range ordered {
			if len(card.Items) == maxEntries {
				card.More++
				continue
			}
			card.Items = append(card.Items, TaskItem{Text: clip(t.Summary, 80), Done: t.Status == "completed"})
		}
		out = append(out, card)
	}
	return out, nil
}

// read returns the states and to-do lists, at most 30 s old.
func (h *homeAssistant) read(ctx context.Context, c config) (map[string]haState, map[string][]haTodo, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	key := c.haURL.String() + "|" + c.haToken + "|" + fmt.Sprint(c.entities)
	if h.key == key && h.now().Sub(h.at) < haTTL {
		return h.states, h.todos, h.lastErr
	}
	if h.client == nil {
		return nil, nil, errors.New("pas configuré")
	}
	h.key, h.at = key, h.now()
	h.states, h.todos, h.lastErr = nil, nil, nil
	resp, err := h.client.Get(ctx, c.haURL.String()+"/api/states", h.header(c))
	if err == nil {
		err = statusErr(resp.Status)
	}
	if err != nil {
		h.lastErr = err
		return nil, nil, err
	}
	var all []haState
	if err := json.Unmarshal(resp.Body, &all); err != nil {
		h.lastErr = fmt.Errorf("réponse illisible : %w", err)
		return nil, nil, h.lastErr
	}
	want := map[string]bool{}
	var lists []string
	for _, ref := range c.entities {
		want[ref.ID] = true
		if strings.HasPrefix(ref.ID, "todo.") {
			lists = append(lists, ref.ID)
		}
	}
	h.states = map[string]haState{}
	for _, st := range all {
		if want[st.EntityID] {
			h.states[st.EntityID] = st
		}
	}
	h.todos = map[string][]haTodo{}
	if len(lists) > 0 {
		if todos, err := h.readTodos(ctx, c, lists); err == nil {
			h.todos = todos
		}
		// A list that cannot be read drops its cards only: the entities stay.
	}
	return h.states, h.todos, nil
}

// readTodos calls the service todo.get_items for every list at once.
func (h *homeAssistant) readTodos(ctx context.Context, c config, lists []string) (map[string][]haTodo, error) {
	body, _ := json.Marshal(map[string]any{"entity_id": lists, "status": []string{"needs_action", "completed"}})
	resp, err := h.client.Post(ctx, c.haURL.String()+"/api/services/todo/get_items?return_response", h.header(c), body)
	if err != nil {
		return nil, err
	}
	if err := statusErr(resp.Status); err != nil {
		return nil, err
	}
	var out struct {
		ServiceResponse map[string]struct {
			Items []haTodo `json:"items"`
		} `json:"service_response"`
	}
	if err := json.Unmarshal(resp.Body, &out); err != nil {
		return nil, err
	}
	todos := map[string][]haTodo{}
	for id, r := range out.ServiceResponse {
		todos[id] = r.Items
	}
	return todos, nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func word(lang, fr, en string) string {
	if strings.HasPrefix(lang, "en") {
		return en
	}
	return fr
}

func friendly(st haState, fallback string) string {
	if n, ok := st.Attributes["friendly_name"].(string); ok && strings.TrimSpace(n) != "" {
		return strings.TrimSpace(n)
	}
	return fallback
}

func attr(st haState, key string) string {
	v, _ := st.Attributes[key].(string)
	return v
}

// entityItem words an entity: its value with the unit, an icon, a tone.
func entityItem(ref entityRef, st haState, lang string) EntityItem {
	label := ref.Label
	if label == "" {
		label = friendly(st, ref.ID)
	}
	domain, _, _ := strings.Cut(ref.ID, ".")
	class := attr(st, "device_class")
	it := EntityItem{Label: clip(label, 40), Icon: iconOf(domain, class, st.State)}
	value, tone := valueOf(domain, class, st, lang)
	it.Value, it.Tone = clip(value, 40), tone
	return it
}

func valueOf(domain, class string, st haState, lang string) (string, string) {
	s := st.State
	if s == "unavailable" || s == "unknown" || s == "" {
		return "—", ""
	}
	switch domain {
	case "person", "device_tracker":
		switch s {
		case "home":
			return word(lang, "À la maison", "Home"), "good"
		case "not_home":
			return word(lang, "Absent", "Away"), "neutral"
		}
		return s, "neutral" // a zone's name
	case "binary_sensor":
		on := s == "on"
		switch class {
		case "door", "window", "opening", "garage_door":
			if on {
				return word(lang, "Ouverte", "Open"), "warning"
			}
			return word(lang, "Fermée", "Closed"), ""
		case "motion", "occupancy", "presence":
			if on {
				return word(lang, "Détecté", "Detected"), ""
			}
			return word(lang, "Rien", "Clear"), ""
		case "problem", "smoke", "gas", "moisture", "safety", "carbon_monoxide":
			if on {
				return word(lang, "Alerte", "Alert"), "danger"
			}
			return word(lang, "OK", "OK"), "good"
		}
		if on {
			return word(lang, "Actif", "On"), ""
		}
		return word(lang, "Inactif", "Off"), ""
	case "lock":
		switch s {
		case "locked":
			return word(lang, "Verrouillée", "Locked"), "good"
		case "unlocked", "open":
			return word(lang, "Ouverte", "Unlocked"), "warning"
		case "jammed":
			return word(lang, "Bloquée", "Jammed"), "danger"
		}
	case "light", "switch", "fan", "input_boolean", "automation":
		switch s {
		case "on":
			return word(lang, "Allumé", "On"), ""
		case "off":
			return word(lang, "Éteint", "Off"), ""
		}
	case "cover":
		switch s {
		case "open":
			return word(lang, "Ouvert", "Open"), ""
		case "closed":
			return word(lang, "Fermé", "Closed"), ""
		case "opening":
			return word(lang, "S’ouvre", "Opening"), ""
		case "closing":
			return word(lang, "Se ferme", "Closing"), ""
		}
	case "climate":
		if t, ok := st.Attributes["current_temperature"].(float64); ok {
			return number(t, lang) + " °C", ""
		}
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil && !math.IsInf(f, 0) && !math.IsNaN(f) {
		unit := attr(st, "unit_of_measurement")
		switch {
		case unit == "W" && math.Abs(f) >= 1000:
			f, unit = f/1000, "kW"
		case unit == "Wh" && math.Abs(f) >= 1000:
			f, unit = f/1000, "kWh"
		}
		v := number(f, lang)
		if unit != "" {
			v += " " + unit
		}
		return v, ""
	}
	return s, ""
}

// number writes a value with one decimal at most, none past 100, with the
// language's decimal mark.
func number(f float64, lang string) string {
	prec := 1
	if math.Abs(f) >= 100 {
		prec = 0
	}
	v := strconv.FormatFloat(f, 'f', prec, 64)
	v = strings.TrimSuffix(v, ".0")
	if v == "-0" {
		v = "0"
	}
	if !strings.HasPrefix(lang, "en") {
		v = strings.Replace(v, ".", ",", 1)
	}
	return v
}

// iconOf names a Lucide icon; "" when none fits.
func iconOf(domain, class, state string) string {
	switch class {
	case "power", "energy", "current", "voltage":
		return "zap"
	case "temperature":
		return "thermometer"
	case "humidity", "moisture":
		return "droplets"
	case "battery":
		return "battery"
	case "illuminance":
		return "sun"
	case "carbon_dioxide", "pm25", "pm10", "aqi", "volatile_organic_compounds":
		return "wind"
	case "door", "garage_door", "opening":
		if state == "on" {
			return "door-open"
		}
		return "door-closed"
	case "window":
		return "app-window"
	case "motion", "occupancy", "presence":
		return "activity"
	case "smoke", "gas", "carbon_monoxide":
		return "flame"
	}
	switch domain {
	case "person", "device_tracker":
		return "user"
	case "lock":
		if state == "unlocked" || state == "open" {
			return "lock-open"
		}
		return "lock"
	case "light":
		return "lightbulb"
	case "switch", "input_boolean":
		return "power"
	case "fan":
		return "fan"
	case "climate":
		return "thermometer"
	case "cover":
		return "blinds"
	case "media_player":
		return "tv"
	case "sun":
		return "sun"
	case "weather":
		return "cloud"
	case "vacuum":
		return "bot"
	}
	return ""
}
