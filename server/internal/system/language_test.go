package system

import "testing"

// The places' words follow the admin's language; the shared sizes stay French for the next one.
func TestReportIn(t *testing.T) {
	r := Report{Storage: []Storage{{ID: "data", Label: "Base de données et réglages", Note: "À sauvegarder"}, {ID: "other", Label: "Autre"}}}
	en := r.In("en-GB")
	if en.Storage[0].Label != "Database and settings" || en.Storage[0].Note == "À sauvegarder" {
		t.Fatalf("english: %+v", en.Storage[0])
	}
	if en.Storage[1].Label != "Autre" {
		t.Fatalf("an unknown place keeps its words: %+v", en.Storage[1])
	}
	if r.Storage[0].Label != "Base de données et réglages" {
		t.Fatalf("the shared report was changed: %+v", r.Storage[0])
	}
	if fr := r.In("fr"); fr.Storage[0].Label != "Base de données et réglages" {
		t.Fatalf("french: %+v", fr.Storage[0])
	}
}
