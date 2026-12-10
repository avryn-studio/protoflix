// Package external runs modules as separate, confined programs (ADR 0024), and
// shows each one in the catalogue like a built-in module. It holds the broker:
// the only thing a module can ask, and the only way it is answered.
package external

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	stdmaps "maps"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"protoflix/server/internal/blueprint"
	"protoflix/server/internal/modules"
	"protoflix/server/internal/modules/protocol"
)

// ManifestFile sits at the root of a module's folder.
const ManifestFile = "manifest.json"

// ConfiguredHost is how an address set by the administrator is shown.
const ConfiguredHost = "l'adresse que vous réglez (sur votre réseau local seulement si vous le cochez)"

const (
	maxManifest = 256 << 10
	maxWhy      = 200
)

// Definition is a module's manifest file. Unknown fields refuse the module: a
// capability this server does not know must not be silently ignored.
type Definition struct {
	Protocol    int      `json:"protocol"`
	ID          string   `json:"id"`
	Version     string   `json:"version"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Category    string   `json:"category"`
	Support     string   `json:"support"`
	Requires    []string `json:"requires"`
	Program     string   `json:"program,omitempty"` // a file of the module's bin folder
	// Kind is "" for a module, "engine" for the engine of described modules (ADR
	// 0038), which runs nothing of its own.
	Kind string `json:"kind,omitempty"`
	// Formats are the graph formats an engine reads.
	Formats []int `json:"formats,omitempty"`
	// Engine makes a described module: no program, a graph run by this engine.
	Engine       *EngineRef   `json:"engine,omitempty"`
	Capabilities Capabilities `json:"capabilities"`
	Settings     []SettingDef `json:"settings"`
	// Roles are the server's requests a described module answers, as a module
	// in Go would ("search"): said here, checked against the graph.
	Roles []string `json:"roles,omitempty"`
	// Surfaces are its places in the clients (ADR 0030).
	Surfaces []SurfaceDef `json:"surfaces"`
	// Icons are its own drawings, by name, for its surfaces (icons.go, ADR 0058).
	Icons map[string][]string `json:"icons,omitempty"`
	// Text is its words in other languages than French, by language ("en"):
	// name, description, settings by key, network by declared host (or
	// network_raw, network_configured, network_public). What it leaves out
	// stays as written above.
	Text map[string]modules.ManifestText `json:"text,omitempty"`

	// graph is a described module's graph.json once checked against this manifest
	// (LoadGraph); never part of the manifest itself.
	graph    []byte
	analysis *blueprint.Analysis
}

// EngineRef names the engine of a described module, and the graph's format.
type EngineRef struct {
	ID     string `json:"id"`
	Format int    `json:"format"`
}

// Capabilities a module asks for. Only those the broker can honour exist here.
type Capabilities struct {
	// NetworkHosts are reached through the server, one call at a time.
	NetworkHosts []modules.Use `json:"network_hosts"`
	// NetworkRaw gives direct Internet sockets. The hosts are then unchecked.
	NetworkRaw *RawUse `json:"network_raw"`
	// NetworkConfigured reaches only the addresses in a setting, where they may be on
	// the local network: what the administrator typed, nothing the module chose.
	NetworkConfigured *ConfiguredUse `json:"network_configured"`
	// NetworkPublic reaches any public address of the Internet, through the
	// server: redirects between public hosts are followed, the local network and
	// this server never; no secret goes there (a described module's graph
	// cannot send one).
	NetworkPublic *PublicUse `json:"network_public"`
	// What a described module does besides the network, checked against its
	// graph and shown before it is installed: it keeps data (per person or for
	// itself), and runs by itself every TimerMin minutes at the most often.
	Storage  bool `json:"storage,omitempty"`
	TimerMin int  `json:"timer_min,omitempty"`
}

// PublicUse explains access to any public address.
type PublicUse struct {
	Why string `json:"why"`
	// Receives, as for a host (modules.Use).
	Receives []string `json:"receives,omitempty"`
}

// RawHost is how direct network access is shown.
const RawHost = "tout hôte, réseau local et ce serveur compris, sans contrôle"

// PublicHost is how access to any public address is shown.
const PublicHost = "toute adresse publique d'Internet (jamais votre réseau local ni ce serveur)"

// ConfiguredUse names the setting that holds the addresses, separated by spaces.
type ConfiguredUse struct {
	Setting string `json:"setting"`
	Why     string `json:"why"`
	// Receives, as for a host (modules.Use).
	Receives []string `json:"receives,omitempty"`
}

// Received is the mark of what tells about a person's viewing, in Receives.
const Received = "viewing"

// validReceives checks what a host may receive: viewing, or a secret setting.
func (d Definition) validReceives(where string, r []string) error {
	if len(r) > 0 && d.Engine == nil {
		return fmt.Errorf("manifest: %s: only a described module says what a host receives", where)
	}
	seen := map[string]bool{}
	for _, x := range r {
		key, isSecret := strings.CutPrefix(x, "secret:")
		ok := x == Received || x == blueprint.Account && slices.Contains(d.Roles, blueprint.RoleDebrid) ||
			isSecret && slices.ContainsFunc(d.Settings, func(s SettingDef) bool { return s.Key == key && s.Type == modules.Secret })
		if !ok || seen[x] {
			return fmt.Errorf("manifest: %s receives %q: neither %q nor a secret setting", where, x, Received)
		}
		seen[x] = true
	}
	return nil
}

// RawUse explains direct network access.
type RawUse struct {
	Why string `json:"why"`
}

// SettingDef describes one setting.
type SettingDef struct {
	Key      string                 `json:"key"`
	Label    string                 `json:"label"`
	Help     string                 `json:"help"`
	Type     modules.SettingType    `json:"type"`
	Default  any                    `json:"default"`
	Min      *int                   `json:"min"`
	Max      *int                   `json:"max"`
	Choices  []modules.ChoiceOption `json:"choices"`
	Required bool                   `json:"required"`
}

var (
	idPattern      = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z0-9_]+)*$`)
	keyPattern     = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
	hostPattern    = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)
	programPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
)

// ParseDefinition reads and validates a manifest.
func ParseDefinition(r io.Reader) (Definition, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxManifest+1))
	if err != nil {
		return Definition{}, err
	}
	if len(b) > maxManifest {
		return Definition{}, errors.New("manifest too large")
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var d Definition
	if err := dec.Decode(&d); err != nil {
		return Definition{}, fmt.Errorf("manifest: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return Definition{}, errors.New("manifest: something follows the value")
	}
	// Shown to the administrator as they stand: no controls, no direction override.
	d.clean()
	return d, d.validate()
}

// clean takes out of what reaches an administrator's eyes, in a browser or a
// terminal, anything that could hide or rewrite another line.
func (d *Definition) clean() {
	d.Name, d.Description, d.Version = protocol.Text(d.Name), protocol.Text(d.Description), protocol.Text(d.Version)
	d.cleanSurfaces()
	for i := range d.Capabilities.NetworkHosts {
		d.Capabilities.NetworkHosts[i].Why = protocol.Text(d.Capabilities.NetworkHosts[i].Why)
	}
	if d.Capabilities.NetworkRaw != nil {
		d.Capabilities.NetworkRaw.Why = protocol.Text(d.Capabilities.NetworkRaw.Why)
	}
	if c := d.Capabilities.NetworkConfigured; c != nil {
		c.Why = protocol.Text(c.Why)
	}
	if pub := d.Capabilities.NetworkPublic; pub != nil {
		pub.Why = protocol.Text(pub.Why)
	}
	for i := range d.Settings {
		s := &d.Settings[i]
		s.Label, s.Help = protocol.Text(s.Label), protocol.Text(s.Help)
		for j := range s.Choices {
			s.Choices[j].Label = protocol.Text(s.Choices[j].Label)
		}
	}
	for lang, tx := range d.Text {
		tx.Name, tx.Description = protocol.Text(tx.Name), protocol.Text(tx.Description)
		for k, st := range tx.Settings {
			st.Label, st.Help = protocol.Text(st.Label), protocol.Text(st.Help)
			for v, c := range st.Choices {
				st.Choices[v] = protocol.Text(c)
			}
			tx.Settings[k] = st
		}
		for h, u := range tx.Network {
			u.Why = protocol.Text(u.Why) // the host and the storage are the server's to say: refused by validateText
			tx.Network[h] = u
		}
		d.Text[lang] = tx
	}
}

func (d Definition) validate() error {
	switch {
	case d.Protocol != protocol.Version:
		return fmt.Errorf("manifest: protocol %d, this server speaks %d", d.Protocol, protocol.Version)
	case len(d.ID) < 2 || len(d.ID) > 64 || !idPattern.MatchString(d.ID):
		return fmt.Errorf("manifest: bad id %q", d.ID)
	case d.Engine == nil && !programPattern.MatchString(d.Program):
		return fmt.Errorf("manifest: program must be a plain file name, not %q", d.Program)
	case d.Name == "" || len(d.Name) > 80:
		return errors.New("manifest: a name of at most 80 characters is required")
	case len(d.Description) > 1000:
		return errors.New("manifest: description too long")
	case len(d.Version) > 32:
		return errors.New("manifest: version too long")
	case !slices.Contains([]string{"acquisition", "live_tv", "metadata", "music"}, d.Category):
		return fmt.Errorf("manifest: unknown category %q", d.Category)
	case !slices.Contains([]string{"validated", "experimental"}, d.Support):
		return fmt.Errorf("manifest: unknown support %q", d.Support)
	case len(d.Capabilities.NetworkHosts) > 32:
		return errors.New("manifest: too many hosts")
	case len(d.Settings) > 64:
		return errors.New("manifest: too many settings")
	}
	for _, u := range d.Capabilities.NetworkHosts {
		if err := validHost(u.Host); err != nil {
			return err
		}
		if u.Why == "" || len(u.Why) > maxWhy {
			return fmt.Errorf("manifest: say why %s is contacted, in %d characters at most", u.Host, maxWhy)
		}
		if err := d.validReceives(u.Host, u.Receives); err != nil {
			return err
		}
	}
	if (d.Capabilities.Storage || d.Capabilities.TimerMin != 0) && d.Engine == nil {
		return errors.New("manifest: storage and timer_min are a described module's")
	}
	if d.Capabilities.TimerMin < 0 {
		return errors.New("manifest: timer_min")
	}
	if raw := d.Capabilities.NetworkRaw; raw != nil && (raw.Why == "" || len(raw.Why) > maxWhy) {
		return fmt.Errorf("manifest: say why direct network access is needed, in %d characters at most", maxWhy)
	}
	if c := d.Capabilities.NetworkConfigured; c != nil {
		if c.Why == "" || len(c.Why) > maxWhy {
			return fmt.Errorf("manifest: say why these addresses are contacted, in %d characters at most", maxWhy)
		}
		// Typed by the administrator, as a text he can read: a default would let a
		// module choose an address on his network.
		if !slices.ContainsFunc(d.Settings, func(s SettingDef) bool {
			return s.Key == c.Setting && s.Type == modules.Text && s.Required && s.Default == nil
		}) {
			return fmt.Errorf("manifest: network_configured needs a required text setting %q, without default", c.Setting)
		}
		if err := d.validReceives("network_configured", c.Receives); err != nil {
			return err
		}
	}
	if pub := d.Capabilities.NetworkPublic; pub != nil {
		if pub.Why == "" || len(pub.Why) > maxWhy {
			return fmt.Errorf("manifest: say why any public address is reached, in %d characters at most", maxWhy)
		}
		if err := d.validReceives("network_public", pub.Receives); err != nil {
			return err
		}
	}
	if err := d.validateIcons(); err != nil {
		return err
	}
	if err := d.validateSurfaces(); err != nil {
		return err
	}
	if err := d.validateKind(); err != nil {
		return err
	}
	if err := d.validateRoles(); err != nil {
		return err
	}
	if err := d.validateText(); err != nil {
		return err
	}
	for _, r := range d.Requires {
		if !idPattern.MatchString(r) {
			return fmt.Errorf("manifest: bad requirement %q", r)
		}
	}
	seen := map[string]bool{}
	for _, s := range d.Settings {
		// "enabled" is the catalogue's own key for this module.
		if !keyPattern.MatchString(s.Key) || s.Key == "enabled" || s.Key == LocalNetworkKey || seen[s.Key] {
			return fmt.Errorf("manifest: bad setting key %q", s.Key)
		}
		seen[s.Key] = true
		if s.Label == "" || len(s.Label) > 120 || len(s.Help) > 500 {
			return fmt.Errorf("manifest: setting %s: label or help", s.Key)
		}
		if !slices.Contains([]modules.SettingType{modules.Bool, modules.Int, modules.Text, modules.Choice, modules.Secret}, s.Type) {
			return fmt.Errorf("manifest: setting %s: unknown type %q", s.Key, s.Type)
		}
		if !s.defaultFits() {
			return fmt.Errorf("manifest: setting %s: the default does not fit its type", s.Key)
		}
	}
	return nil
}

// The kinds of network use without a host of their own, as Text names them.
const (
	textRaw        = "network_raw"
	textConfigured = "network_configured"
	textPublic     = "network_public"
)

// validateText holds the other languages to the limits of the French: a
// language is two or three letters, other than French, and every word it
// gives belongs to something declared.
func (d Definition) validateText() error {
	if len(d.Text) > 16 {
		return errors.New("manifest: text: too many languages")
	}
	for lang, tx := range d.Text {
		if !langPattern.MatchString(lang) || lang == "fr" {
			return fmt.Errorf("manifest: text: %q is not a language (two or three lower-case letters, other than fr)", lang)
		}
		if len(tx.Name) > 80 || len(tx.Description) > 1000 {
			return fmt.Errorf("manifest: text %s: name or description too long", lang)
		}
		for key, st := range tx.Settings {
			i := slices.IndexFunc(d.Settings, func(s SettingDef) bool { return s.Key == key })
			if i < 0 {
				return fmt.Errorf("manifest: text %s: no setting %q", lang, key)
			}
			if len(st.Label) > 120 || len(st.Help) > 500 {
				return fmt.Errorf("manifest: text %s: setting %s: label or help", lang, key)
			}
			for v, c := range st.Choices {
				if len(c) > 120 || !slices.ContainsFunc(d.Settings[i].Choices, func(o modules.ChoiceOption) bool { return o.Value == v }) {
					return fmt.Errorf("manifest: text %s: setting %s: no choice %q", lang, key, v)
				}
			}
		}
		for host, u := range tx.Network {
			declared := slices.ContainsFunc(d.Capabilities.NetworkHosts, func(x modules.Use) bool { return x.Host == host }) ||
				host == textRaw && d.Capabilities.NetworkRaw != nil || host == textConfigured && d.Capabilities.NetworkConfigured != nil ||
				host == textPublic && d.Capabilities.NetworkPublic != nil
			if !declared || u.Host != "" || len(u.Why) > maxWhy {
				return fmt.Errorf("manifest: text %s: network %q: a declared use, and why in %d characters at most", lang, host, maxWhy)
			}
		}
		if len(tx.Storage) > 0 {
			return fmt.Errorf("manifest: text %s: storage is the server's to say", lang)
		}
	}
	return nil
}

var langPattern = regexp.MustCompile(`^[a-z]{2,3}$`)

// serverEnglish is what the server itself writes into a module's manifest, in English.
var serverEnglish = struct {
	raw, configured, public string
	localLabel, localHelp   string
}{
	raw:        "any host, the local network and this server included, unchecked",
	configured: "the address you set (on your local network only if you tick it)",
	public:     "any public address on the Internet (never your local network nor this server)",
	localLabel: "This address is on my local network",
	localHelp:  "Tick only if the service runs at your place (a box, a NAS, this server): the module may then reach your local network, at this address only. Leave unticked for a service on the Internet.",
}

// text is the catalogue's other languages: the module's words, the uses
// without a host of their own put under the host the server shows, and the
// server's own words (those hosts, the local network setting) in English.
func (d Definition) text() map[string]modules.ManifestText {
	kinds := []struct {
		key, host, en string
		on            bool
	}{
		{textRaw, RawHost, serverEnglish.raw, d.Capabilities.NetworkRaw != nil},
		{textConfigured, ConfiguredHost, serverEnglish.configured, d.Capabilities.NetworkConfigured != nil},
		{textPublic, PublicHost, serverEnglish.public, d.Capabilities.NetworkPublic != nil},
	}
	out := stdmaps.Clone(d.Text)
	if out == nil {
		out = map[string]modules.ManifestText{}
	}
	if _, ok := out["en"]; !ok && slices.ContainsFunc(kinds, func(k struct {
		key, host, en string
		on            bool
	}) bool {
		return k.on
	}) {
		out["en"] = modules.ManifestText{}
	}
	for lang, tx := range out {
		network := stdmaps.Clone(tx.Network)
		if network == nil {
			network = map[string]modules.UseText{}
		}
		for _, k := range kinds {
			u := network[k.key]
			delete(network, k.key)
			if !k.on {
				continue
			}
			if lang == "en" {
				u.Host = k.en
			}
			if u != (modules.UseText{}) {
				network[k.host] = u
			}
		}
		tx.Network = network
		tx.Settings = stdmaps.Clone(tx.Settings)
		if lang == "en" && d.Capabilities.NetworkConfigured != nil {
			if tx.Settings == nil {
				tx.Settings = map[string]modules.SettingText{}
			}
			tx.Settings[LocalNetworkKey] = modules.SettingText{Label: serverEnglish.localLabel, Help: serverEnglish.localHelp}
		}
		out[lang] = tx
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// defaultFits checks a default as a value given by the administrator would be:
// the catalogue shows it and hands it to the module without other checks.
func (s SettingDef) defaultFits() bool {
	if s.Default == nil {
		return true
	}
	switch s.Type {
	case modules.Bool:
		_, ok := s.Default.(bool)
		return ok
	case modules.Int:
		n, ok := s.Default.(float64)
		return ok && n == float64(int(n)) && (s.Min == nil || int(n) >= *s.Min) && (s.Max == nil || int(n) <= *s.Max)
	case modules.Text:
		t, ok := s.Default.(string)
		return ok && len(t) <= 4096
	case modules.Choice:
		c, ok := s.Default.(string)
		return ok && slices.ContainsFunc(s.Choices, func(o modules.ChoiceOption) bool { return o.Value == c })
	}
	return false // a secret has no default
}

// validHost takes a plain public name, or "*." and a domain (hostsuffix.go): no
// scheme, port, other wildcard or address.
func validHost(h string) error {
	if domain, ok := hostSuffix(h); ok {
		return validSuffix(h, domain)
	}
	if len(h) > 253 || !hostPattern.MatchString(h) {
		return fmt.Errorf("manifest: bad host %q (a plain name, in lower case)", h)
	}
	if _, err := netip.ParseAddr(h); err == nil {
		return fmt.Errorf("manifest: host %q is an address, a name is expected", h)
	}
	return nil
}

// Manifest is the catalogue's view of the definition.
func (d Definition) Manifest(dataDir string) modules.Manifest {
	m := modules.Manifest{ID: d.ID, Name: d.Name, Description: d.Description, Category: d.Category, Support: d.Support,
		Requires: d.Requires, Network: slices.Clone(d.Capabilities.NetworkHosts), Processes: d.processes(),
		Storage: []string{dataDir}}
	if raw := d.Capabilities.NetworkRaw; raw != nil {
		m.Network = append(m.Network, modules.Use{Host: RawHost, Why: raw.Why})
	}
	if c := d.Capabilities.NetworkConfigured; c != nil {
		m.Network = append(m.Network, modules.Use{Host: ConfiguredHost, Why: c.Why, Receives: c.Receives})
	}
	if pub := d.Capabilities.NetworkPublic; pub != nil {
		m.Network = append(m.Network, modules.Use{Host: PublicHost, Why: pub.Why, Receives: pub.Receives})
	}
	for _, s := range d.Settings {
		m.Settings = append(m.Settings, modules.Setting{Key: s.Key, Label: s.Label, Help: s.Help, Type: s.Type, Default: s.Default,
			Min: s.Min, Max: s.Max, Choices: s.Choices, Required: s.Required})
	}
	// The address the administrator sets reaches the local network only if he
	// says so himself: the server writes this setting, never the module.
	if d.Capabilities.NetworkConfigured != nil {
		m.Settings = append(m.Settings, modules.Setting{Key: LocalNetworkKey, Type: modules.Bool, Default: false,
			Label: "Cette adresse est sur mon réseau local",
			Help:  "Cochez seulement si le service tourne chez vous (une box, un NAS, ce serveur) : le module pourra alors joindre votre réseau local, à cette adresse seulement. Laissez décoché pour un service sur Internet."})
	}
	m.Text = d.text()
	return m
}

// LocalNetworkKey is the setting, added by the server, that lets the address the
// administrator sets be on the local network.
const LocalNetworkKey = "local_network"

// granted names the capabilities, for the welcome.
func (d Definition) granted() []string {
	out := []string{}
	if len(d.Capabilities.NetworkHosts) > 0 {
		out = append(out, "network.hosts")
	}
	if d.Capabilities.NetworkRaw != nil {
		out = append(out, "network.raw")
	}
	if d.Capabilities.NetworkConfigured != nil {
		out = append(out, "network.configured")
	}
	return out
}

// hosts are the names of network_hosts, without its suffixes (suffixes()).
func (d Definition) hosts() []string {
	out := make([]string, 0, len(d.Capabilities.NetworkHosts))
	for _, u := range d.Capabilities.NetworkHosts {
		if _, ok := hostSuffix(u.Host); !ok {
			out = append(out, u.Host)
		}
	}
	return out
}

// Discover loads the modules of a folder: root/<id>/manifest.json with its
// program in root/<id>/bin, or its graph beside it. A module with something wrong
// is refused alone, and reported; ids in taken stay with their owner. An engine in
// the folder runs the described modules of the folder, before o.Engines.
func Discover(root string, taken []string, o Options) ([]*Module, []error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, []error{fmt.Errorf("modules folder: %w", err)}
	}
	var mods []*Module
	var errs []error
	seen := map[string]bool{}
	for _, id := range taken {
		seen[id] = true
	}
	engines := map[string]*Engine{}
	type found struct {
		d   Definition
		dir string
	}
	var defs []found
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		dir := filepath.Join(root, e.Name())
		d, err := ReadModule(dir)
		if err == nil && d.ID != e.Name() {
			err = fmt.Errorf("the folder must be named after the id %q", d.ID)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("module %s: %w", e.Name(), err))
			continue
		}
		if d.IsEngine() {
			engines[d.ID] = &Engine{ID: d.ID, Version: d.Version, ExecDir: filepath.Join(dir, "bin"), Program: d.Program, Formats: d.Formats}
			continue
		}
		defs = append(defs, found{d, dir})
	}
	if len(engines) > 0 {
		outer := o.Engines
		o.Engines = func(id string, format int) *Engine {
			if e := engines[id]; e != nil && slices.Contains(e.Formats, format) {
				return e
			}
			if outer != nil {
				return outer(id, format)
			}
			return nil
		}
	}
	for _, f := range defs {
		if seen[f.d.ID] {
			errs = append(errs, fmt.Errorf("module %s: the id is already taken", f.d.ID))
			continue
		}
		seen[f.d.ID] = true
		mods = append(mods, New(f.d, filepath.Join(f.dir, "bin"), o))
	}
	return mods, errs
}

// roleCategory is the category a role makes: an administrator is warned by
// category, so the author does not choose it.
var roleCategory = map[string]string{blueprint.RoleSearch: "acquisition", blueprint.RoleTransfer: "acquisition", blueprint.RoleDebrid: "acquisition", blueprint.RoleSubtitles: "metadata", blueprint.RoleMetadata: "metadata", blueprint.RoleDownloads: "acquisition", blueprint.RoleMusic: "music", blueprint.RoleTV: "live_tv", blueprint.RoleRecordings: "live_tv"}

func (d Definition) validateRoles() error {
	seen := map[string]bool{}
	for _, r := range d.Roles {
		cat, ok := roleCategory[r]
		switch {
		case !ok || seen[r]:
			return fmt.Errorf("manifest: unknown role %q", r)
		case d.Engine == nil:
			return errors.New("manifest: roles are a described module's; a module in Go has its place by its name")
		case d.Category != cat:
			return fmt.Errorf("manifest: role %s makes a module of category %s", r, cat)
		}
		seen[r] = true
	}
	return nil
}
