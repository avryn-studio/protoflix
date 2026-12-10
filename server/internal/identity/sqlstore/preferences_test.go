package sqlstore_test

import (
	"reflect"
	"strings"
	"testing"

	"protoflix/server/internal/identity"
)

func TestPreferencesFollowTheAccount(t *testing.T) {
	e := newEnv(t)
	adminGrant := e.setupAdmin(t)
	admin := e.principal(t, adminGrant)
	bob := e.principal(t, e.invite(t, admin, "bob@example.test", identity.RoleAdult, nil))

	got, err := e.svc.Preferences(e.ctx, bob)
	if err != nil {
		t.Fatal(err)
	}
	no, yes := false, true
	want := identity.PlaybackPreferences{AudioLanguages: []string{}, SubtitleLanguages: []string{}, SubtitleMode: "forced_only", MaxQualityLocal: "original", VoiceBoost: &no, BurnStyledSubtitles: &yes}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("defaults: %+v", got)
	}

	mine := identity.PlaybackPreferences{AudioLanguages: []string{"fr", "en"}, SubtitleLanguages: []string{"fr-CA"}, SubtitleMode: "always", MaxQualityLocal: "1080p", VoiceBoost: &yes, BurnStyledSubtitles: &no}
	if err := e.svc.SetPreferences(e.ctx, bob, mine); err != nil {
		t.Fatal(err)
	}
	if got, err = e.svc.Preferences(e.ctx, bob); err != nil || !reflect.DeepEqual(got, mine) {
		t.Fatalf("stored: %+v, %v", got, err)
	}
	// Another device of the same account reads the same; another account does not.
	grant, err := e.svc.Login(e.ctx, "bob@example.test", "another long password", web, "", local)
	if err != nil {
		t.Fatal(err)
	}
	if got, err = e.svc.Preferences(e.ctx, e.principal(t, grant)); err != nil || !reflect.DeepEqual(got, mine) {
		t.Fatalf("other device: %+v, %v", got, err)
	}
	if got, _ = e.svc.Preferences(e.ctx, admin); !reflect.DeepEqual(got, want) {
		t.Fatalf("read by another account: %+v", got)
	}

	// Replacing replaces: what is left out goes back to its default, except
	// the voice and the styled subtitles, which a client that does not know it cannot send back.
	if err := e.svc.SetPreferences(e.ctx, bob, identity.PlaybackPreferences{AudioLanguages: []string{"en"}}); err != nil {
		t.Fatal(err)
	}
	got, _ = e.svc.Preferences(e.ctx, bob)
	if !reflect.DeepEqual(got, identity.PlaybackPreferences{AudioLanguages: []string{"en"}, SubtitleLanguages: []string{}, SubtitleMode: "forced_only", MaxQualityLocal: "original", VoiceBoost: &yes, BurnStyledSubtitles: &no}) {
		t.Fatalf("replaced: %+v", got)
	}
	if err := e.svc.SetPreferences(e.ctx, bob, identity.PlaybackPreferences{VoiceBoost: &no}); err != nil {
		t.Fatal(err)
	}
	if got, _ = e.svc.Preferences(e.ctx, bob); got.VoiceBoost == nil || *got.VoiceBoost {
		t.Fatalf("voice off: %+v", got)
	}
	if err := e.svc.SetPreferences(e.ctx, bob, identity.PlaybackPreferences{BurnStyledSubtitles: &yes}); err != nil {
		t.Fatal(err)
	}
	if got, _ = e.svc.Preferences(e.ctx, bob); got.BurnStyledSubtitles == nil || !*got.BurnStyledSubtitles || got.VoiceBoost == nil || *got.VoiceBoost {
		t.Fatalf("styled burned again: %+v", got)
	}

	eleven := strings.Split("a1 a2 a3 a4 a5 a6 a7 a8 a9 b1 b2", " ")
	for name, bad := range map[string]identity.PlaybackPreferences{
		"tag":     {AudioLanguages: []string{"français"}},
		"script":  {SubtitleLanguages: []string{"<script>"}},
		"long":    {AudioLanguages: []string{"fr-" + strings.Repeat("a", 20)}},
		"twice":   {AudioLanguages: []string{"fr", "FR"}},
		"many":    {AudioLanguages: eleven},
		"mode":    {SubtitleMode: "sometimes"},
		"quality": {MaxQualityLocal: "8k"},
	} {
		if err := e.svc.SetPreferences(e.ctx, bob, bad); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestDefaultLocale(t *testing.T) {
	e := newEnv(t)
	if l, err := e.svc.DefaultLocale(e.ctx); err != nil || l != "fr" {
		t.Fatalf("no setting: %q, %v", l, err)
	}
	adminGrant := e.setupAdmin(t)
	admin := e.principal(t, adminGrant)
	bob := e.principal(t, e.invite(t, admin, "bob@example.test", identity.RoleAdult, nil))
	if err := e.svc.SetDefaultLocale(e.ctx, bob, "en"); err == nil {
		t.Fatal("open to a non-admin")
	}
	for _, bad := range []string{"", "français", "<x>"} {
		if err := e.svc.SetDefaultLocale(e.ctx, admin, bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if err := e.svc.SetDefaultLocale(e.ctx, admin, "en"); err != nil {
		t.Fatal(err)
	}
	if l, _ := e.svc.DefaultLocale(e.ctx); l != "en" {
		t.Fatalf("set: %q", l)
	}
	// New accounts take it, unless they ask otherwise; existing ones keep theirs.
	carol := e.principal(t, e.invite(t, admin, "carol@example.test", identity.RoleAdult, nil))
	localeOf := func(p identity.Principal) string {
		t.Helper()
		acc, _, _, err := e.svc.Me(e.ctx, p)
		if err != nil {
			t.Fatal(err)
		}
		return acc.Locale
	}
	if l := localeOf(carol); l != "en" {
		t.Fatalf("new account: %q", l)
	}
	if l := localeOf(bob); l != "fr" {
		t.Fatalf("existing account: %q", l)
	}
	inv, err := e.svc.CreateInvitation(e.ctx, admin, identity.InvitationRequest{Role: identity.RoleAdult})
	if err != nil {
		t.Fatal(err)
	}
	g, err := e.svc.AcceptInvitation(e.ctx, inv.Code, identity.NewAccount{Email: "dan@example.test", Password: "another long password",
		DisplayName: "dan", Locale: "de"}, tv, "", local)
	if err != nil {
		t.Fatal(err)
	}
	if l := localeOf(e.principal(t, g)); l != "de" {
		t.Fatalf("asked otherwise: %q", l)
	}
}
