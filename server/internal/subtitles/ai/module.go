package ai

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"image/jpeg"
	"strings"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/llm"
	"protoflix/server/internal/modules"
)

// ModuleID names the module: built in, in the catalogue, off until it is
// switched on there.
const ModuleID = "subtitles.ai"

// Providers.
const (
	ProviderClaude = llm.ProviderClaude
	ProviderOpenAI = llm.ProviderOpenAI
	ProviderOther  = llm.ProviderOther

	defaultClaude = llm.DefaultClaude
)

// Module is the translation in the catalogue of modules (ADR 0022).
type Module struct {
	S *Service
	// OnConfigured, when set, is told of new settings: other modules use them too.
	OnConfigured func()
}

var _ modules.Module = (*Module)(nil)

// Manifest declares the module.
func (m *Module) Manifest() modules.Manifest {
	return modules.Manifest{
		ID:   ModuleID,
		Name: "Traduction des sous-titres par IA",
		Description: "Traduit une piste de sous-titres, ou le texte incrusté dans l'image, avec le modèle de votre choix : " +
			"Claude, OpenAI, ou une IA de la maison. Un administrateur la lance film par film, après une estimation.",
		Category: "metadata",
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
	c, model := llm.Settings(settings).Choose("", "")
	m.S.mu.Lock()
	defer m.S.mu.Unlock()
	m.S.settings, m.S.conf, m.S.on, m.S.model = settings, c, enabled, nil
	if enabled && model != nil {
		m.S.model = translator{model}
	}
	if m.OnConfigured != nil {
		m.OnConfigured()
	}
}

// Providers gives the settings of the providers, filled in here once for every
// translation: that of books uses them too, whether this module is on or not (ADR 0076).
func (s *Service) Providers() llm.Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.settings
}

// Check asks the provider about the key and the model; nothing is billed.
func (m *Module) Check(ctx context.Context) error {
	c, model, on := m.S.setup()
	if c.Missing != "" {
		return modules.SetupNeeded(c.Missing)
	}
	if !on || model == nil {
		return nil
	}
	err := model.Check(ctx)
	var f *Fault
	if errors.As(err, &f) {
		return adminMessage(llm.FaultText(f.Code))
	}
	if err != nil {
		return adminMessage(llm.FaultText(llm.FaultUnreachable))
	}
	return nil
}

// Unavailable: the engine is asked for when a translation is prepared.
func (m *Module) Unavailable() string { return "" }

type adminMessage string

func (m adminMessage) Error() string { return string(m) }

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
	out.Usage.Add(use)
	if err == nil && len(got) == 1 && strings.Contains(strings.ToLower(got[0].Read), "they going") {
		out.Read, out.Text = got[0].Read, got[0].Text
	} else {
		var f *Fault
		if errors.As(err, &f) && f.Code != llm.FaultRequest && f.Code != llm.FaultAnswer && f.Code != llm.FaultBusy {
			return Trial{}, f
		}
		got, use, err = model.Translate(ctx, Request{To: to, Lines: []Line{{N: 1, Text: trialLine}}})
		out.Usage.Add(use)
		if err != nil {
			return Trial{}, llm.AsFault(err)
		}
		if len(got) == 0 || got[0].Text == "" {
			return Trial{}, &Fault{Code: llm.FaultAnswer}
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
