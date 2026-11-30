package main

import (
	"bytes"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"protoflix/server/internal/club"
	"protoflix/server/internal/submissions"
)

func TestDevConfig(t *testing.T) {
	t.Setenv("PFCLUB_DATA", t.TempDir())
	c, err := load(true, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	o, err := c.origins()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"http://localhost:4300", "http://[::1]:4300"} {
		if !slices.Contains(o, want) {
			t.Errorf("origins %v lack %s", o, want)
		}
	}
	if c.indexURL != "" || c.releaseURL != "" {
		t.Error("the dev mode polls")
	}
	// The key is made once and kept.
	again, _ := load(true, &bytes.Buffer{})
	if !bytes.Equal(c.key, again.key) {
		t.Error("a new key at each start")
	}
}

func TestProductionNeedsItsSettings(t *testing.T) {
	t.Setenv("PFCLUB_DATA", "")
	if _, err := load(false, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "PFCLUB_DATA") {
		t.Error(err)
	}
}

func TestSeedAndOwner(t *testing.T) {
	t.Setenv("PFCLUB_DATA", t.TempDir())
	var out bytes.Buffer
	c, err := load(true, &out)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	log := slog.New(slog.DiscardHandler)
	s, err := open(ctx, c, log)
	if err != nil {
		t.Fatal(err)
	}
	subs := submissions.New(s, submissions.Options{})
	for range 2 { // twice: the second does nothing
		if err := seed(ctx, s, subs, &out); err != nil {
			t.Fatal(err)
		}
	}
	if !strings.Contains(out.String(), demoOwner) || !strings.Contains(out.String(), demoPassword) {
		t.Error(out.String())
	}
	list, total, _ := s.Accounts(ctx, "", 1)
	if total != 4 {
		t.Fatalf("%d accounts", total)
	}
	for _, a := range list {
		if a.Email == demoOwner && (a.TOTP || len(a.Roles) != 1 || a.Roles[0].ID != club.OwnerRole) {
			t.Errorf("owner %+v", a)
		}
	}
	all, _ := subs.List(ctx, "")
	var states []string
	for _, x := range all {
		states = append(states, x.State)
	}
	slices.Sort(states)
	if strings.Join(states, " ") != "auto_refused pending published" {
		t.Errorf("states %v", states)
	}
	r, err := s.ModuleRatings(ctx, demoModule, nil)
	if err != nil || r.Count != 2 {
		t.Errorf("ratings %v %+v", err, r)
	}
	reps, _ := s.StaffReports(ctx, "open")
	if len(reps) != 1 {
		t.Error("reports", reps)
	}
	s.Close()

	// The owner's command: a verified account only.
	if err := run([]string{"-dev", "owner", "-email", demoMember}, &out, log); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"-dev", "owner", "-email", "nobody@exemple.test"}, &out, log); err == nil {
		t.Error("an owner without an account")
	}
	if err := run([]string{"-seed"}, &out, log); err == nil {
		t.Error("-seed without -dev")
	}
}
