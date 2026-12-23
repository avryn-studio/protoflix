package llm

import (
	"crypto/sha256"
	"encoding/hex"
	"net/netip"
	"net/url"
	"strings"
)

// Providers.
const (
	ProviderClaude = "claude"
	ProviderOpenAI = "openai"
	ProviderOther  = "compatible"

	DefaultClaude = "claude-opus-5-5"
	openaiURL     = "https://api.openai.com/v1"
)

// Config is a set-up: who answers, and what is still to fill in.
type Config struct {
	Provider, Model string
	Base            *url.URL // nil for Claude
	Keyed           bool
	Missing         string // for the administrator
}

// Home says that what is sent stays in the house.
func (c Config) Home() bool {
	return c.Base != nil && AtHome(c.Base.Hostname()) && !cloudModel(c.Model)
}

// Host is where it is sent, "" when no address was given.
func (c Config) Host() string {
	switch {
	case c.Provider == ProviderClaude:
		return "api.anthropic.com"
	case c.Base == nil:
		return ""
	}
	return c.Base.Host
}

// Destination names where things go: an agreement given for one does not hold for
// another.
func (c Config) Destination() string {
	h := sha256.Sum256([]byte(c.Provider + "\x00" + c.Host() + "\x00" + c.Model))
	return hex.EncodeToString(h[:8])
}

// cloudModel tells the models an Ollama at home hands to its makers' machines.
func cloudModel(name string) bool { return strings.HasSuffix(name, "cloud") }

// Settings are the providers' settings as an administrator filled them in once, for
// every translation: provider, claude_key, claude_model, openai_key, openai_model,
// other_url, other_model, other_key.
type Settings map[string]any

func (s Settings) text(k string) string { v, _ := s[k].(string); return strings.TrimSpace(v) }

// Choose gives the set-up of a provider ("" for the one chosen in the settings) and of a
// model ("" for the one of the settings). The model is nil while something is missing.
func (s Settings) Choose(provider, model string) (Config, Model) {
	if provider == "" {
		provider = s.text("provider")
	}
	named := func(k string) string {
		if model != "" {
			return model
		}
		return s.text(k)
	}
	c := Config{Provider: provider}
	switch provider {
	case ProviderOpenAI:
		c.Base, _ = url.Parse(openaiURL)
		c.Model, c.Keyed = named("openai_model"), s.text("openai_key") != ""
		switch {
		case !c.Keyed:
			c.Missing = "Il manque la clé API OpenAI"
		case c.Model == "":
			c.Missing = "Il manque le nom du modèle"
		default:
			return c, NewOpenAI(c.Base, s.text("openai_key"), c.Model)
		}
	case ProviderOther:
		c.Model, c.Keyed = named("other_model"), s.text("other_key") != ""
		u, why := OtherURL(s.text("other_url"))
		c.Base = u
		switch {
		case why != "":
			c.Missing = why
		case c.Model == "":
			c.Missing = "Il manque le nom du modèle"
		default:
			return c, NewOpenAI(u, s.text("other_key"), c.Model)
		}
	default:
		c.Provider = ProviderClaude
		if c.Model = named("claude_model"); c.Model == "" {
			c.Model = DefaultClaude
		}
		if c.Keyed = s.text("claude_key") != ""; c.Keyed {
			return c, NewClaude(s.text("claude_key"), c.Model)
		}
		c.Missing = "Il manque la clé API Claude"
	}
	return c, nil
}

// AtHome says a host name is of the local network by its very form. The client
// then refuses any address outside it, whatever the name resolves to.
func AtHome(host string) bool {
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

// OtherURL reads the address of a provider, or says what is wrong with it.
func OtherURL(raw string) (*url.URL, string) {
	if raw == "" {
		return nil, "Il manque l'adresse de l'IA"
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, "Cette adresse n'est pas valable : http://machine:port/v1"
	}
	if u.Scheme == "http" && !AtHome(u.Hostname()) {
		return nil, "Hors de la maison, l'adresse doit commencer par https://"
	}
	return u, ""
}

// FaultText words a code for the administrator.
func FaultText(code string) string {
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
