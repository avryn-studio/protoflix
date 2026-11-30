package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"protoflix/server/internal/club"
	"protoflix/server/internal/modules/repo"
	"protoflix/server/internal/submissions"
)

// The demo accounts of the dev mode. Local test values only: they are printed at
// each start and written in deploy/club/pfclub.env.example.
const (
	demoPassword = "protoflix-demo-1"
	demoOwner    = "owner@exemple.test"
	demoReviewer = "relecteur@exemple.test"
	demoMember   = "membre@exemple.test"
	demoAuthor   = "auteur@exemple.test"
	demoModule   = "x.rss_demo"
)

// seed fills a dev database with demo data, once: an owner without TOTP (so the
// management asks for it), a reviewer, a member, an author with three
// submissions (published, pending, refused by the automatic review), two
// ratings, a report and two follows.
func seed(ctx context.Context, s *club.Service, subs *submissions.Service, stderr io.Writer) error {
	defer printSeed(stderr)
	if n, _, _ := s.Accounts(ctx, demoOwner, 1); len(n) > 0 {
		return nil
	}
	mk := func(email, name string) (*club.Who, error) {
		a, err := s.CreateVerified(ctx, email, demoPassword, name)
		if err != nil {
			return nil, err
		}
		if email == demoOwner {
			if err := s.GrantOwner(ctx, email); err != nil {
				return nil, err
			}
		}
		return s.WhoOf(ctx, a)
	}
	owner, err := mk(demoOwner, "Propriétaire démo")
	if err != nil {
		return err
	}
	reviewer, err := mk(demoReviewer, "Relecteur démo")
	if err != nil {
		return err
	}
	if _, err := s.SetAccountRoles(ctx, owner, reviewer.Account.ID, []string{"reviewer"}); err != nil {
		return err
	}
	member, err := mk(demoMember, "Membre démo")
	if err != nil {
		return err
	}
	author, err := mk(demoAuthor, "Autrice démo")
	if err != nil {
		return err
	}
	if err := s.BecomeAuthor(ctx, author, "Ada Démo", "2026-11-10"); err != nil {
		return err
	}

	dir := exampleDir()
	if dir == "" {
		fmt.Fprintln(stderr, "seed: api/blueprints/examples/rss-accueil not found from here: no submissions, the demo module is put in the catalogue alone")
		if err := s.AddCommunityModule(ctx, demoModule, "Flux RSS démo"); err != nil {
			return err
		}
	} else {
		submit := func(version string, broken bool) (*submissions.Submission, error) {
			b, err := packExample(dir, demoModule, version, broken)
			if err != nil {
				return nil, err
			}
			return subs.Submit(ctx, author, bytes.NewReader(b))
		}
		first, err := submit("1.0.0", false)
		if err != nil {
			return err
		}
		if err := subs.Say(ctx, first.ID, author, "author", "Bonjour, voici mon premier module. Merci pour la relecture !"); err != nil {
			return err
		}
		if err := subs.Decide(ctx, owner, first.ID, "accept", "Merci, c'est propre."); err != nil {
			return err
		}
		if err := subs.Decide(ctx, owner, first.ID, "published", ""); err != nil {
			return err
		}
		if _, err := submit("1.1.0", false); err != nil {
			return err
		}
		if _, err := submit("1.2.0", true); err != nil {
			return err
		}
	}
	if err := s.Rate(ctx, member, demoModule, 4, "Pratique pour suivre mes flux préférés. Il manque juste le choix de l'ordre."); err != nil {
		return err
	}
	if err := s.Rate(ctx, owner, demoModule, 5, "Simple et efficace."); err != nil {
		return err
	}
	if _, err := s.CreateReport(ctx, member, "module", demoModule, "broken", "Le flux ne se met plus à jour depuis la version 1.0.0 chez moi."); err != nil {
		return err
	}
	for _, t := range []string{club.ProtoFlix, demoModule} {
		if err := s.SetFollow(ctx, member, t, true); err != nil {
			return err
		}
	}
	return nil
}

func printSeed(w io.Writer) {
	fmt.Fprintf(w, `
Demo accounts (local test values), all with the password %s:
  %-24s Propriétaire, TOTP not enrolled: the management asks for it
  %-24s Relecteur, TOTP not enrolled
  %-24s a member: two follows, a rating, a report
  %-24s an author ("Ada Démo") with three submissions of %s
`, demoPassword, demoOwner, demoReviewer, demoMember, demoAuthor, demoModule)
}

// exampleDir finds the RSS example of the repository, from server/, the root, or
// this folder (tests).
func exampleDir() string {
	for _, d := range []string{"../api/blueprints/examples/rss-accueil", "api/blueprints/examples/rss-accueil", "../../../api/blueprints/examples/rss-accueil"} {
		if _, err := os.Stat(filepath.Join(d, "manifest.json")); err == nil {
			return d
		}
	}
	return ""
}

// packExample packs the example under another id and version; broken leaves its
// graph out, which the automatic review refuses.
func packExample(src, id, version string, broken bool) ([]byte, error) {
	m, err := os.ReadFile(filepath.Join(src, "manifest.json"))
	if err != nil {
		return nil, err
	}
	manifest := strings.Replace(string(m), `"x.rss_accueil"`, `"`+id+`"`, 1)
	manifest = strings.Replace(manifest, `"version": "1.0.0"`, `"version": "`+version+`"`, 1)
	manifest = strings.Replace(manifest, `"Flux RSS à l'accueil"`, `"Flux RSS démo"`, 1)
	dir, err := os.MkdirTemp("", "pfclub-seed-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifest), 0o644); err != nil {
		return nil, err
	}
	if !broken {
		g, err := os.ReadFile(filepath.Join(src, "graph.json"))
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(dir, "graph.json"), g, 0o644); err != nil {
			return nil, err
		}
	}
	var buf bytes.Buffer
	if err := repo.Pack(dir, &buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
