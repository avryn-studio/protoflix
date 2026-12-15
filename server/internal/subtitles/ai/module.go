package ai

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"image/jpeg"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/modules"
)

// ModuleID names the function in the settings: one of the server's own, not a
// module of the catalogue.
const ModuleID = "subtitles.ai"

// Providers.
const (
	ProviderClaude = "claude"
	ProviderOpenAI = "openai"
	ProviderOther  = "compatible"

	defaultClaude = "claude-opus-5-5"
	openaiURL     = "https://api.openai.com/v1"
)

// config is the set-up in force.
type config struct {
	provider, model string
	base            *url.URL // nil for Claude
	keyed           bool
	missing         string // what is still to fill in, for the administrator
}

// home says that what is translated stays in the house.
func (c config) home() bool {
	return c.base != nil && atHome(c.base.Hostname()) && !cloudModel(c.model)
}

func (c config) host() string {
	if c.base == nil {
		return "api.anthropic.com"
	}
	return c.base.Host
}

// destination names where the lines go: an agreement given for one does not
// hold for another.
func (c config) destination() string {
	h := sha256.Sum256([]byte(c.provider + "\x00" + c.host() + "\x00" + c.model))
	return hex.EncodeToString(h[:8])
}

// atHome says a host name is of the local network by its very form. The client
// then refuses any address outside it, whatever the name resolves to.
func atHome(host string) bool {
	host = strings.ToLower(strings.Trim(host, "[]"))
	if a, err := netip.ParseAddr(host); err == nil {
		return a.IsLoopback() || a.IsPrivate()
	}
	if !strings.Contains(host, ".") {
		return host != "" // "localhost", "ollama", a machine's bare name
	}
	for _, end := range []string{".local", ".lan", ".home", ".internal", ".home.arpa", ".localhost"} {
		if strings.HasSuffix(host, end) {
			return true
		}
	}
	return false
}

// Module holds the switch and the settings (ADR 0022).
type Module struct{ S *Service }

var _ modules.Module = (*Module)(nil)

// Manifest declares the function.
func (m *Module) Manifest() modules.Manifest {
	return modules.Manifest{
		ID:   ModuleID,
		Name: "Traduction des sous-titres par IA",
		Description: "Traduit une piste de sous-titres, ou le texte incrusté dans l'image, avec le modèle de votre choix : " +
			"Claude, OpenAI, ou une IA de la maison. Un administrateur la lance film par film, après une estimation.",
		Category: "metadata",
		Core:     true,
		Support:  "experimental",
		Network: []modules.Use{
			{Host: "api.anthropic.com", Why: "Avec Claude : le texte des répliques, ou des images du bas de l'écran, et le titre"},
			{Host: "api.openai.com", Why: "Avec OpenAI : la même chose"},
			{Host: "l'adresse que vous donnez", Why: "Avec une autre IA : la même chose ; rien ne quitte la maison si elle y est"},
		},
		Storage: []string{"DATA_DIR/subtitles (pistes traduites, et les images des répliques le temps de les traduire)"},
		Settings: []modules.Setting{
			{Key: "provider", Label: "Fournisseur", Type: modules.Choice, Default: ProviderClaude, Choices: []modules.ChoiceOption{
				{Value: ProviderClaude, Label: "Claude (Anthropic)"}, {Value: ProviderOpenAI, Label: "OpenAI"},
				{Value: ProviderOther, Label: "IA locale ou compatible OpenAI"}}},
			{Key: "claude_key", Label: "Clé API Claude", Type: modules.Secret, Help: "Créée sur platform.claude.com. Chaque traduction est facturée par Anthropic sur ce compte."},
			{Key: "claude_model", Label: "Modèle", Type: modules.Choice, Default: defaultClaude, Choices: []modules.ChoiceOption{
				{Value: "claude-opus-5-5", Label: "Claude Opus 5.5"}, {Value: "claude-sonnet-5-5", Label: "Claude Sonnet 5.5"},
				{Value: "claude-haiku-5-5", Label: "Claude Haiku 5.5"}, {Value: "claude-fable-5-2", Label: "Claude Fable 5.2"}}},
			{Key: "openai_key", Label: "Clé API OpenAI", Type: modules.Secret, Help: "Créée sur platform.openai.com. Chaque traduction est facturée par OpenAI sur ce compte."},
			{Key: "openai_model", Label: "Modèle", Type: modules.Text, Help: "Son nom exact chez OpenAI. Il doit lire les images pour le texte incrusté."},
			{Key: "other_url", Label: "Adresse", Type: modules.Text, Help: "Celle du service compatible OpenAI, « /v1 » compris : http://192.168.1.20:11434/v1 pour Ollama, :1234/v1 pour LM Studio, :8080/v1 pour llama.cpp."},
			{Key: "other_model", Label: "Modèle", Type: modules.Text, Help: "Son nom exact sur ce service. Il doit lire les images pour le texte incrusté."},
			{Key: "other_key", Label: "Clé (facultative)", Type: modules.Secret, Help: "Une IA de la maison n'en demande souvent aucune."},
		},
		Text: map[string]modules.ManifestText{"en": {
			Name: "AI subtitle translation",
			Description: "Translates a subtitle track, or text burned into the picture, with the model you choose: Claude, OpenAI, or an AI at home. " +
				"An administrator starts it title by title, after an estimate.",
			Settings: map[string]modules.SettingText{
				"provider":     {Label: "Provider", Choices: map[string]string{ProviderOther: "Local AI, or OpenAI-compatible"}},
				"claude_key":   {Label: "Claude API key", Help: "Created on platform.claude.com. Anthropic bills each translation to that account."},
				"claude_model": {Label: "Model"},
				"openai_key":   {Label: "OpenAI API key", Help: "Created on platform.openai.com. OpenAI bills each translation to that account."},
				"openai_model": {Label: "Model", Help: "Its exact name at OpenAI. It must read images for burned-in text."},
				"other_url":    {Label: "Address", Help: "That of the OpenAI-compatible service, “/v1” included: http://192.168.1.20:11434/v1 for Ollama, :1234/v1 for LM Studio, :8080/v1 for llama.cpp."},
				"other_model":  {Label: "Model", Help: "Its exact name on that service. It must read images for burned-in text."},
				"other_key":    {Label: "Key (optional)", Help: "An AI at home often asks for none."},
			},
			Network: map[string]modules.UseText{
				"api.anthropic.com":         {Why: "With Claude: the text of the lines, or pictures of the bottom of the screen, and the title"},
				"api.openai.com":            {Why: "With OpenAI: the same"},
				"l'adresse que vous donnez": {Host: "the address you give", Why: "With another AI: the same; nothing leaves the house if it is there"},
			},
			Storage: []string{"DATA_DIR/subtitles (translated tracks, and the pictures of the lines while they are translated)"},
		}},
	}
}

// Configure applies the settings.
func (m *Module) Configure(_ context.Context, enabled bool, settings map[string]any) {
	text := func(k string) string { v, _ := settings[k].(string); return strings.TrimSpace(v) }
	c := config{provider: text("provider")}
	var model Model
	switch c.provider {
	case ProviderOpenAI:
		c.base, _ = url.Parse(openaiURL)
		c.model, c.keyed = text("openai_model"), text("openai_key") != ""
		switch {
		case !c.keyed:
			c.missing = "Il manque la clé API OpenAI"
		case c.model == "":
			c.missing = "Il manque le nom du modèle"
		default:
			model = newOpenAI(c.base, text("openai_key"), c.model)
		}
	case ProviderOther:
		c.model, c.keyed = text("other_model"), text("other_key") != ""
		u, why := otherURL(text("other_url"))
		c.base = u
		switch {
		case why != "":
			c.missing = why
		case c.model == "":
			c.missing = "Il manque le nom du modèle"
		default:
			model = newOpenAI(u, text("other_key"), c.model)
		}
	default:
		c.provider = ProviderClaude
		if c.model = text("claude_model"); c.model == "" {
			c.model = defaultClaude
		}
		if c.keyed = text("claude_key") != ""; !c.keyed {
			c.missing = "Il manque la clé API Claude"
		} else {
			model = newClaude(text("claude_key"), c.model)
		}
	}
	if !enabled {
		model = nil
	}
	m.S.mu.Lock()
	defer m.S.mu.Unlock()
	m.S.conf, m.S.on, m.S.model = c, enabled, model
}

func otherURL(raw string) (*url.URL, string) {
	if raw == "" {
		return nil, "Il manque l'adresse de l'IA"
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, "Cette adresse n'est pas valable : http://machine:port/v1"
	}
	if u.Scheme == "http" && !atHome(u.Hostname()) {
		return nil, "Hors de la maison, l'adresse doit commencer par https://"
	}
	return u, ""
}

// Check asks the provider about the key and the model; nothing is billed.
func (m *Module) Check(ctx context.Context) error {
	c, model, on := m.S.setup()
	if c.missing != "" {
		return modules.SetupNeeded(c.missing)
	}
	if !on || model == nil {
		return nil
	}
	err := model.Check(ctx)
	var f *Fault
	if errors.As(err, &f) {
		return adminMessage(faultText(f.Code))
	}
	if err != nil {
		return adminMessage(faultText(FaultUnreachable))
	}
	return nil
}

// Unavailable: the engine is asked for when a translation is prepared.
func (m *Module) Unavailable() string { return "" }

type adminMessage string

func (m adminMessage) Error() string { return string(m) }

func faultText(code string) string {
	switch code {
	case FaultKey:
		return "Clé refusée par le fournisseur"
	case FaultModel:
		return "Ce modèle n'existe pas à cette adresse, ou pas pour cette clé"
	case FaultCredit:
		return "Le compte du fournisseur n'a plus de crédit"
	case FaultBusy:
		return "Le fournisseur est débordé ou limite les demandes : réessayez plus tard"
	case FaultUnreachable:
		return "Le fournisseur ne répond pas à cette adresse"
	case FaultAnswer:
		return "La réponse du modèle n'a pas pu être lue"
	}
	return "Le fournisseur a refusé la demande"
}

// trialPicture is a line written for the trial, on a plain dark ground: nothing
// of anyone's films.
//
//go:embed trial.jpg
var trialPicture []byte

// trialLine is what the picture says.
const trialLine = "Where are they going?"

// Trial is what the model made of the trial line.
type Trial struct {
	// Read is empty when the model does not see pictures: it can still translate
	// a text track, which Text then shows.
	Read       string `json:"read"`
	Text       string `json:"text"`
	DurationMs int64  `json:"duration_ms"`
	Usage      Usage  `json:"usage"`
}

// Try sends the trial line as a picture, then as text if the picture was not read.
func (s *Service) Try(ctx context.Context, language string) (Trial, error) {
	to, ok := languageNames[catalog.LanguageCode(language)]
	if !ok {
		return Trial{}, errLanguage
	}
	_, model, err := s.ready()
	if err != nil {
		return Trial{}, err
	}
	began := time.Now()
	out := Trial{}
	got, use, err := model.Translate(ctx, Request{To: to, Lines: []Line{{N: 1, Picture: trialPicture}}})
	out.Usage.add(use)
	if err == nil && len(got) == 1 && strings.Contains(strings.ToLower(got[0].Read), "they going") {
		out.Read, out.Text = got[0].Read, got[0].Text
	} else {
		var f *Fault
		if errors.As(err, &f) && f.Code != FaultRequest && f.Code != FaultAnswer && f.Code != FaultBusy {
			return Trial{}, f
		}
		got, use, err = model.Translate(ctx, Request{To: to, Lines: []Line{{N: 1, Text: trialLine}}})
		out.Usage.add(use)
		if err != nil {
			return Trial{}, asFault(err)
		}
		if len(got) == 0 || got[0].Text == "" {
			return Trial{}, &Fault{Code: FaultAnswer}
		}
		out.Text = got[0].Text
	}
	out.DurationMs = time.Since(began).Milliseconds()
	return out, nil
}

// sizeOf reads a JPEG's size.
func sizeOf(b []byte) (int, int) {
	c, err := jpeg.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return 0, 0
	}
	return c.Width, c.Height
}
