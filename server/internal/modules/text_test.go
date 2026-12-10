package modules

import "testing"

// A view in another language takes its manifest's words there, and leaves the shared one as it was.
func TestViewIn(t *testing.T) {
	v := View{Name: "Téléchargements", Description: "d",
		Settings:     []SettingView{{Key: "mode", Label: "Mode", Choices: []ChoiceOption{{Value: "a", Label: "Auto"}, {Value: "m", Label: "Manuel"}}}},
		Capabilities: map[string]any{"network": []Use{{Host: "tout hôte", Why: "pourquoi"}}, "storage": []string{"un dossier"}},
		text: map[string]ManifestText{"en": {Name: "Downloads",
			Settings: map[string]SettingText{"mode": {Label: "Mode EN", Choices: map[string]string{"m": "Manual"}}},
			Network:  map[string]UseText{"tout hôte": {Host: "any host", Why: "why"}},
			Storage:  []string{"a folder"}}}}
	en := v.In("en-GB")
	if en.Name != "Downloads" || en.Description != "d" || en.Settings[0].Label != "Mode EN" ||
		en.Settings[0].Choices[0].Label != "Auto" || en.Settings[0].Choices[1].Label != "Manual" {
		t.Errorf("english: %+v", en)
	}
	if u := en.Capabilities["network"].([]Use)[0]; u.Host != "any host" || u.Why != "why" {
		t.Errorf("network: %+v", u)
	}
	if st := en.Capabilities["storage"].([]string); st[0] != "a folder" {
		t.Errorf("storage: %v", st)
	}
	if v.Settings[0].Label != "Mode" || v.Settings[0].Choices[1].Label != "Manuel" || v.Capabilities["network"].([]Use)[0].Host != "tout hôte" ||
		v.Capabilities["storage"].([]string)[0] != "un dossier" {
		t.Errorf("the shared view was changed: %+v", v)
	}
	if fr := v.In("fr"); fr.Name != "Téléchargements" {
		t.Errorf("french: %+v", fr)
	}
}
