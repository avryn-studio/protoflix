package translate

import (
	"context"
	"errors"

	"protoflix/server/internal/llm"
	"protoflix/server/internal/modules"
)

// ModuleID names the module: built in, in the catalogue, off until it is switched on there.
const ModuleID = "books.translate"

// same as the subtitles' translation: its provider, its model.
const same = "same"

// Module is the translation in the catalogue of modules (ADR 0022).
type Module struct{ S *Service }

var _ modules.Module = (*Module)(nil)

// Manifest declares the module.
func (m *Module) Manifest() modules.Manifest {
	return modules.Manifest{
		ID:   ModuleID,
		Name: "Traduction des livres par IA",
		Description: "Traduit un livre EPUB ou un PDF, même scanné, avec le modèle de votre choix : Claude, OpenAI, ou une IA de la maison. " +
			"Un administrateur la lance livre par livre, après une estimation. L'original n'est jamais modifié.",
		Category: "metadata",
		Support:  "experimental",
		Network: []modules.Use{
			{Host: "api.anthropic.com", Why: "Avec Claude : tout le texte du livre, son titre et ses auteurs ; l'image de ses pages si vous le choisissez pour un PDF scanné"},
			{Host: "api.openai.com", Why: "Avec OpenAI : la même chose"},
			{Host: "l'adresse que vous donnez", Why: "Avec une autre IA : la même chose ; rien ne quitte la maison si elle y est"},
		},
		Storage: []string{"DATA_DIR/books/translations (les livres traduits, à côté des originaux qui ne changent pas)"},
		Settings: []modules.Setting{
			{Key: "provider", Label: "Fournisseur", Type: modules.Choice, Default: same,
				Help: "Les clés et l'adresse sont celles de « Traduction des sous-titres par IA », même si ce module-là reste éteint.",
				Choices: []modules.ChoiceOption{{Value: same, Label: "Comme pour les sous-titres"}, {Value: llm.ProviderClaude, Label: "Claude (Anthropic)"},
					{Value: llm.ProviderOpenAI, Label: "OpenAI"}, {Value: llm.ProviderOther, Label: "IA locale ou compatible OpenAI"}}},
			{Key: "claude_model", Label: "Avec Claude : le modèle", Type: modules.Choice, Default: same, Choices: []modules.ChoiceOption{
				{Value: same, Label: "Comme pour les sous-titres"}, {Value: "claude-opus-5-6", Label: "Claude Opus 5.6"},
				{Value: "claude-sonnet-5-6", Label: "Claude Sonnet 5.6"}, {Value: "claude-haiku-5-5", Label: "Claude Haiku 5.5"}}},
			{Key: "other_model", Label: "Avec une autre IA : le modèle", Type: modules.Text, Help: "Son nom exact chez OpenAI ou sur votre IA. Vide : celui des sous-titres. " +
				"Une IA de la maison doit accepter au moins 8 000 jetons de contexte."},
		},
		Text: map[string]modules.ManifestText{"en": {
			Name: "AI book translation",
			Description: "Translates an EPUB book or a PDF, even scanned, with the model you choose: Claude, OpenAI, or an AI at home. " +
				"An administrator starts it book by book, after an estimate. The original is never changed.",
			Settings: map[string]modules.SettingText{
				"provider": {Label: "Provider", Help: "Keys and address are those of “AI subtitle translation”, even if that module stays off.",
					Choices: map[string]string{same: "Same as for subtitles", llm.ProviderOther: "Local AI, or OpenAI-compatible"}},
				"claude_model": {Label: "With Claude: the model", Choices: map[string]string{same: "Same as for subtitles"}},
				"other_model":  {Label: "With another AI: the model", Help: "Its exact name at OpenAI or on your AI. Empty: that of the subtitles. An AI at home must accept at least 8,000 tokens of context."},
			},
			Network: map[string]modules.UseText{
				"api.anthropic.com":         {Why: "With Claude: the whole text of the book, its title and its authors; the picture of its pages if you choose so for a scanned PDF"},
				"api.openai.com":            {Why: "With OpenAI: the same"},
				"l'adresse que vous donnez": {Host: "the address you give", Why: "With another AI: the same; nothing leaves the house if it is there"},
			},
			Storage: []string{"DATA_DIR/books/translations (the translated books, beside the originals, which do not change)"},
		}},
	}
}

// Configure applies the settings.
func (m *Module) Configure(_ context.Context, enabled bool, settings map[string]any) {
	m.S.mu.Lock()
	defer m.S.mu.Unlock()
	m.S.on, m.S.set = enabled, settings
}

// Check asks the provider about the key and the model; nothing is billed.
func (m *Module) Check(ctx context.Context) error {
	c, model := m.S.conf()
	if c.Missing != "" {
		return modules.SetupNeeded(c.Missing)
	}
	if model == nil {
		return nil
	}
	err := model.Check(ctx)
	if err == nil {
		return nil
	}
	code := llm.FaultUnreachable
	var f *llm.Fault
	if errors.As(err, &f) {
		code = f.Code
	}
	return adminMessage(llm.FaultText(code))
}

// Unavailable: nothing else is needed.
func (m *Module) Unavailable() string { return "" }

type adminMessage string

func (m adminMessage) Error() string { return string(m) }
