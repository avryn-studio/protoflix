package screensaver

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"protoflix/server/internal/modules"
)

// ModuleID is the module's id in the catalogue.
const ModuleID = "screensaver"

// Backgrounds of the scene.
const (
	BackgroundLibrary = "library" // films and series only (default)
	BackgroundBoth    = "both"    // films and series, alternating with the account's private photos
	BackgroundPhotos  = "photos"  // the account's private photos only
)

func intp(n int) *int { return &n }

// Module is the screensaver in the catalogue (ADR 0043).
type Module struct{ S *Service }

// Manifest declares the module.
func (m *Module) Manifest() modules.Manifest {
	return modules.Manifest{
		ID:   ModuleID,
		Name: "Économiseur d’écran",
		Description: "Quand la TV reste sans action, ProtoFlix affiche les images de vos films et séries, l’heure, une horloge à aiguilles " +
			"et de petites bulles : la météo, « Ce soir sur ProtoFlix », et ce que vous choisissez dans Home Assistant. " +
			"Dans l’application, et comme économiseur du système Android TV.",
		Category: "system",
		Support:  "experimental",
		Network: []modules.Use{
			{Host: geoHost, Why: "situer une fois la ville de la météo"},
			{Host: forecastHost, Why: "la météo, avec des coordonnées arrondies au dixième de degré, gardée 15 minutes"},
			{Host: "l’adresse de Home Assistant que vous donnez, même locale", Why: "l’état des entités choisies et les listes de tâches, toutes les 30 s pendant qu’un économiseur est affiché ; aucune autre adresse locale",
				Receives: []string{"secret:ha_token"}},
		},
		Settings: []modules.Setting{
			{Key: "idle_min", Label: "Délai dans l’application (minutes)", Help: "Sans aucune touche pendant ce temps, hors vidéo. 0 : jamais (seul l’économiseur du système).",
				Type: modules.Int, Default: 5, Min: intp(0), Max: intp(120)},
			{Key: "slide_s", Label: "Durée d’une image (secondes)", Type: modules.Int, Default: 40, Min: intp(15), Max: intp(600)},
			{Key: "seconds", Label: "Trotteuse", Help: "L’aiguille des secondes de l’horloge.", Type: modules.Bool, Default: true},
			{Key: "background", Label: "Images de fond", Type: modules.Choice, Default: BackgroundLibrary,
				Help: "Les photos sont celles de l’espace privé de la personne connectée à la TV, et d’elle seule.",
				Choices: []modules.ChoiceOption{
					{Value: BackgroundLibrary, Label: "Films et séries"},
					{Value: BackgroundBoth, Label: "Films et séries, avec mes photos privées"},
					{Value: BackgroundPhotos, Label: "Mes photos privées seulement"},
				}},
			{Key: "night", Label: "Veille de nuit", Help: "Plus sombre, sans grain ni zoom, aux heures ci-dessous (heure de la TV).", Type: modules.Bool, Default: true},
			{Key: "night_from", Label: "Nuit : début", Help: "HH:MM", Type: modules.Text, Default: "23:00"},
			{Key: "night_to", Label: "Nuit : fin", Help: "HH:MM", Type: modules.Text, Default: "07:00"},
			{Key: "tonight", Label: "Ce soir sur ProtoFlix", Help: "Le prochain épisode à regarder et les derniers ajouts.", Type: modules.Bool, Default: true},
			{Key: "weather", Label: "Météo", Help: "Open-Meteo, sans compte.", Type: modules.Bool, Default: false},
			{Key: "weather_city", Label: "Ville de la météo", Help: "Par exemple « Lyon », ou « Valence, Espagne » pour lever un doute.", Type: modules.Text},
			{Key: "ha", Label: "Home Assistant", Type: modules.Bool, Default: false},
			{Key: "ha_url", Label: "Adresse de Home Assistant", Help: "Par exemple http://homeassistant.local:8123. Seule cette adresse est jointe.", Type: modules.Text},
			{Key: "ha_token", Label: "Jeton d’accès longue durée", Help: "Profil Home Assistant › Sécurité. Il ne quitte jamais le serveur.", Type: modules.Secret},
			{Key: "ha_entities", Label: "Entités à montrer",
				Help: "Une par ligne, avec une étiquette si vous voulez : « sensor.puissance = Consommation ». Les listes todo.* deviennent des bulles de tâches.",
				Type: modules.Text},
		},
	}
}

// Configure takes the settings; no network.
func (m *Module) Configure(_ context.Context, enabled bool, settings map[string]any) {
	m.S.configure(enabled, parseConfig(settings))
}

// Check verifies what the module needs: the city found, Home Assistant answering
// with the token. It runs when the administrator changes a setting and at startup.
func (m *Module) Check(ctx context.Context) error {
	c := m.S.current()
	if len(c.problems) > 0 {
		return errors.New(strings.Join(c.problems, " ; "))
	}
	if c.weather {
		if c.city == "" {
			return modules.SetupNeeded("Donnez la ville de la météo")
		}
		if _, err := m.S.weather.place(ctx, c.city); err != nil {
			return fmt.Errorf("météo : %w", err)
		}
	}
	if c.ha {
		if c.haURL == nil || c.haToken == "" {
			return modules.SetupNeeded("Donnez l’adresse de Home Assistant et un jeton d’accès")
		}
		if err := m.S.ha.ping(ctx, c); err != nil {
			return fmt.Errorf("connexion à Home Assistant : %w", err)
		}
	}
	return nil
}

// Unavailable has no prerequisite.
func (m *Module) Unavailable() string { return "" }

// config is the module's settings, read.
type config struct {
	on         bool
	idleMin    int
	slideS     int
	seconds    bool
	night      *Night
	background string
	tonight    bool
	weather    bool
	city       string
	ha         bool
	haURL      *url.URL // scheme and host only
	haToken    string
	entities   []entityRef
	problems   []string // settings that cannot be used, for Check
}

// entityRef is an entity chosen by the administrator.
type entityRef struct {
	ID    string
	Label string // "" : Home Assistant's name
}

var (
	hhmm     = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)
	entityID = regexp.MustCompile(`^[a-z0-9_]+\.[a-z0-9_]+$`)
)

func parseConfig(s map[string]any) config {
	c := config{
		idleMin:    clampInt(intSetting(s, "idle_min", 5), 0, 120),
		slideS:     clampInt(intSetting(s, "slide_s", 40), 15, 600),
		seconds:    boolSetting(s, "seconds", true),
		background: textSetting(s, "background"),
		tonight:    boolSetting(s, "tonight", true),
		weather:    boolSetting(s, "weather", false),
		city:       textSetting(s, "weather_city"),
		ha:         boolSetting(s, "ha", false),
		haToken:    textSetting(s, "ha_token"),
	}
	switch c.background {
	case BackgroundLibrary, BackgroundBoth, BackgroundPhotos:
	default:
		c.background = BackgroundLibrary
	}
	if boolSetting(s, "night", true) {
		from, to := textSetting(s, "night_from"), textSetting(s, "night_to")
		if from == "" {
			from = "23:00"
		}
		if to == "" {
			to = "07:00"
		}
		if len(from) == 4 { // 7:00
			from = "0" + from
		}
		if len(to) == 4 {
			to = "0" + to
		}
		if hhmm.MatchString(from) && hhmm.MatchString(to) {
			c.night = &Night{From: from, To: to}
		} else {
			c.problems = append(c.problems, "les heures de nuit s’écrivent HH:MM, par exemple 23:00")
		}
	}
	if raw := textSetting(s, "ha_url"); raw != "" {
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
			c.problems = append(c.problems, "l’adresse de Home Assistant doit commencer par http:// ou https://")
		} else {
			c.haURL = &url.URL{Scheme: u.Scheme, Host: u.Host}
		}
	}
	for line := range strings.FieldsFuncSeq(textSetting(s, "ha_entities"), func(r rune) bool { return r == '\n' || r == ',' || r == ';' }) {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		ref := entityRef{ID: line}
		if before, after, ok := strings.Cut(line, "="); ok {
			ref.ID, ref.Label = strings.TrimSpace(before), clip(strings.TrimSpace(after), 40)
		}
		ref.ID = strings.ToLower(ref.ID)
		if !entityID.MatchString(ref.ID) {
			c.problems = append(c.problems, fmt.Sprintf("« %s » n’est pas une entité de Home Assistant (domaine.nom)", clip(ref.ID, 40)))
			continue
		}
		if len(c.entities) < 24 {
			c.entities = append(c.entities, ref)
		}
	}
	return c
}

func intSetting(s map[string]any, key string, fallback int) int {
	switch v := s[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	}
	return fallback
}

func boolSetting(s map[string]any, key string, fallback bool) bool {
	if v, ok := s[key].(bool); ok {
		return v
	}
	return fallback
}

func textSetting(s map[string]any, key string) string {
	v, _ := s[key].(string)
	return strings.TrimSpace(v)
}

func clampInt(n, lo, hi int) int { return max(lo, min(hi, n)) }

// clip cuts s to n characters.
func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return strings.TrimSpace(string(r[:n-1])) + "…"
}
