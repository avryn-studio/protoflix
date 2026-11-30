// Command pfrepo publishes modules (ADR 0024). It runs on the publisher's machine:
// the server never holds it, and holds no private key.
//
//	pfrepo keygen -o root.key
//	pfrepo root -key root.key -version 1 -release <public> -index <public> [-revoke <public>] -repo dir
//	pfrepo release -key release.key -sequence 3 -module linux/amd64=dir [-module linux/arm64=dir] -repo dir
//	pfrepo index -key index.key -life 168h -repo dir
//	pfrepo bundle -repo dir -id demo.mod -sequence 3 -platform linux/amd64 -o demo.pfmod
//	pfrepo review -sheet sheet.md module.pfmod
//	pfrepo community list | show id | fetch -o file id | accept id | refuse -m why id
//
// A repository is the folder it writes: root.json, index.json and archives/ are
// what is served, releases/ is the publisher's own record.
package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"protoflix/server/internal/blueprint/review"
	"protoflix/server/internal/modules/external"
	"protoflix/server/internal/modules/repo"
)

const usage = `Usage: pfrepo <command>

  keygen   -o file                        make a key pair; the private key goes in file
  root     -key -version -release -index [-revoke] -repo
                                          sign the keys of the repository (with the root key, offline)
  release  -key -sequence -module platform=dir... -repo
                                          pack and sign one version of a module
  index    -key -life -repo               sign the list of latest versions
  bundle   -repo -id -sequence -platform -o
                                          one file, to install without the repository
  review   [-hosts] [-sheet file.md] [-json] file.pfmod
                                          the automatic review of a described module, and the reviewer's sheet
  community [-url] [-token-file] list|show|fetch|accept|changes|refuse|published|say
                                          the community catalogue's queue (pfrepo community for more)
`

func main() {
	// A review's trial runs in a child of this program, capped (review.Isolate).
	if code, ok := review.Child(os.Args); ok {
		os.Exit(code)
	}
	review.Isolate = true
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "pfrepo:", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	if len(args) == 0 {
		fmt.Fprint(out, usage)
		return errors.New("a command is needed")
	}
	switch args[0] {
	case "keygen":
		return keygen(args[1:], out)
	case "root":
		return signRoot(args[1:])
	case "release":
		return signRelease(args[1:], out)
	case "index":
		return signIndex(args[1:], out)
	case "bundle":
		return bundle(args[1:])
	case "review":
		return reviewModule(args[1:], out)
	case "community":
		return communityCmd(args[1:], out)
	}
	fmt.Fprint(out, usage)
	return fmt.Errorf("unknown command %q", args[0])
}

type list []string

func (l *list) String() string { return strings.Join(*l, ",") }

func (l *list) Set(v string) error {
	*l = append(*l, v)
	return nil
}

func keygen(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("keygen", flag.ContinueOnError)
	path := fs.String("o", "", "file for the private key; it must not exist")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *path == "" {
		return errors.New("keygen: -o is needed")
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(*path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(base64.StdEncoding.EncodeToString(priv) + "\n")
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	fmt.Fprintln(out, repo.FormatKey(pub))
	return nil
}

func readKey(path string) (ed25519.PrivateKey, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(b)))
	if err != nil || len(raw) != ed25519.PrivateKeySize {
		return nil, fmt.Errorf("%s is not a private key made by keygen", path)
	}
	return ed25519.PrivateKey(raw), nil
}

func writeRepo(dir, rel string, b []byte) error {
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func signRoot(args []string) error {
	fs := flag.NewFlagSet("root", flag.ContinueOnError)
	var release, index, revoke list
	key := fs.String("key", "", "the root private key")
	version := fs.Uint64("version", 0, "higher than the last one")
	dir := fs.String("repo", "", "repository folder")
	fs.Var(&release, "release", "public key allowed to sign releases (repeatable)")
	fs.Var(&index, "index", "public key allowed to sign the index (repeatable)")
	fs.Var(&revoke, "revoke", "stolen public key: what it signed is refused (repeatable)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *key == "" || *dir == "" || *version == 0 || len(release) == 0 || len(index) == 0 {
		return errors.New("root: -key, -version, -release, -index and -repo are needed")
	}
	priv, err := readKey(*key)
	if err != nil {
		return err
	}
	if old, err := os.ReadFile(filepath.Join(*dir, repo.RootFile)); err == nil {
		// Read back with the same key: a mistake here would lock servers out.
		pub, ok := priv.Public().(ed25519.PublicKey)
		if !ok {
			return errors.New("not an ed25519 key")
		}
		r, err := repo.OpenRoot(old, pub, 0)
		if err != nil {
			return fmt.Errorf("root: the current root.json was not signed by this key: %w", err)
		}
		if *version <= r.Version {
			return fmt.Errorf("root: version %d is not above the current %d", *version, r.Version)
		}
		// A revocation is for good: forgetting to repeat one must not undo it.
		for _, k := range r.RevokedKeys {
			if !slices.Contains(revoke, k) {
				revoke = append(revoke, k)
			}
		}
	}
	b, err := repo.SignRoot(repo.Root{Version: *version, ReleaseKeys: release, IndexKeys: index, RevokedKeys: revoke}, priv)
	if err != nil {
		return err
	}
	return writeRepo(*dir, repo.RootFile, b)
}

func signRelease(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("release", flag.ContinueOnError)
	var mods list
	key := fs.String("key", "", "the release private key")
	sequence := fs.Uint64("sequence", 0, "higher than the module's last one")
	dir := fs.String("repo", "", "repository folder")
	fs.Var(&mods, "module", "platform=folder holding manifest.json and bin/ (repeatable)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *key == "" || *dir == "" || *sequence == 0 || len(mods) == 0 {
		return errors.New("release: -key, -sequence, -module and -repo are needed")
	}
	priv, err := readKey(*key)
	if err != nil {
		return err
	}
	rel := repo.Release{Sequence: *sequence, Platforms: map[string]repo.Artifact{}}
	var manifest []byte
	var def external.Definition
	type packed struct {
		path string
		b    []byte
	}
	var archives []packed
	for _, m := range mods {
		platform, folder, ok := strings.Cut(m, "=")
		if !ok {
			return fmt.Errorf("release: %q is not platform=folder", m)
		}
		b, err := os.ReadFile(filepath.Join(folder, repo.ManifestName))
		if err != nil {
			return err
		}
		d, err := external.ParseDefinition(bytes.NewReader(b))
		if err != nil {
			return err
		}
		// A described module is signed only if its graph does what its manifest says
		// (ADR 0038): every server would refuse it anyway.
		if err := d.LoadGraph(folder); err != nil {
			return fmt.Errorf("release: %w", err)
		}
		if manifest != nil && !bytes.Equal(manifest, b) {
			return errors.New("release: every platform must have the same manifest")
		}
		manifest, def = b, d
		var buf bytes.Buffer
		if err := repo.Pack(folder, &buf); err != nil {
			return err
		}
		a, err := artifactOf(buf.Bytes(), folder)
		if err != nil {
			return err
		}
		rel.Platforms[platform] = a
		archives = append(archives, packed{repo.ArchivePath(d.ID, *sequence, platform), buf.Bytes()})
	}
	rel.ID, rel.Version, rel.Definition = def.ID, def.Version, manifest
	if latest, err := latestRelease(*dir, def.ID); err == nil && *sequence <= latest {
		return fmt.Errorf("release: sequence %d is not above the current %d", *sequence, latest)
	}
	signed, err := repo.SignRelease(rel, priv)
	if err != nil {
		return err
	}
	for _, a := range archives {
		if err := writeRepo(*dir, a.path, a.b); err != nil {
			return err
		}
	}
	if err := writeRepo(*dir, repo.ReleasePath(def.ID, *sequence), signed); err != nil {
		return err
	}
	fmt.Fprintf(out, "%s %s (sequence %d): sign an index to publish it\n", def.ID, def.Version, *sequence)
	return nil
}

func artifactOf(archive []byte, folder string) (repo.Artifact, error) {
	tmp, err := os.CreateTemp("", "pfrepo-*")
	if err != nil {
		return repo.Artifact{}, err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(archive); err != nil {
		tmp.Close()
		return repo.Artifact{}, err
	}
	if err := tmp.Close(); err != nil {
		return repo.Artifact{}, err
	}
	sha, size, err := repo.FileDigest(tmp.Name())
	if err != nil {
		return repo.Artifact{}, err
	}
	tree, err := repo.TreeDigest(folder)
	if err != nil {
		return repo.Artifact{}, err
	}
	return repo.Artifact{Size: size, SHA256: sha, Tree: tree}, nil
}

// latestRelease finds a module's highest sequence in the publisher's record.
func latestRelease(dir, id string) (uint64, error) {
	entries, err := os.ReadDir(filepath.Join(dir, "releases", id))
	if err != nil {
		return 0, err
	}
	var latest uint64
	for _, e := range entries {
		if n, err := strconv.ParseUint(strings.TrimSuffix(e.Name(), ".json"), 10, 64); err == nil && n > latest {
			latest = n
		}
	}
	return latest, nil
}

func signIndex(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("index", flag.ContinueOnError)
	key := fs.String("key", "", "the index private key")
	life := fs.Duration("life", 7*24*time.Hour, "how long servers accept this index")
	dir := fs.String("repo", "", "repository folder")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *key == "" || *dir == "" || *life <= 0 || *life > repo.MaxIndexLife {
		return fmt.Errorf("index: -key, -repo and a -life up to %s are needed", repo.MaxIndexLife)
	}
	priv, err := readKey(*key)
	if err != nil {
		return err
	}
	ix := repo.Index{Expires: time.Now().Add(*life).UTC().Truncate(time.Second), Version: uint64(time.Now().Unix())}
	// A number at the very top comes from a stolen key: once that key is replaced,
	// servers forget it, and so does this.
	if old, err := currentIndexVersion(*dir); err == nil && ix.Version <= old && old < math.MaxUint64 {
		ix.Version = old + 1
	}
	ids, err := os.ReadDir(filepath.Join(*dir, "releases"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	names := make([]string, 0, len(ids))
	for _, e := range ids {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	slices.Sort(names)
	for _, id := range names {
		seq, err := latestRelease(*dir, id)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(filepath.Join(*dir, filepath.FromSlash(repo.ReleasePath(id, seq))))
		if err != nil {
			return err
		}
		ix.Releases = append(ix.Releases, b)
	}
	b, err := repo.SignIndex(ix, priv)
	if err != nil {
		return err
	}
	if err := writeRepo(*dir, repo.IndexFile, b); err != nil {
		return err
	}
	fmt.Fprintf(out, "index %d: %d modules, valid until %s\n", ix.Version, len(ix.Releases), ix.Expires.Format(time.RFC3339))
	return nil
}

// currentIndexVersion reads the publisher's own index: a number that went down
// would be refused by every server.
func currentIndexVersion(dir string) (uint64, error) {
	b, err := os.ReadFile(filepath.Join(dir, repo.IndexFile))
	if err != nil {
		return 0, err
	}
	var env repo.Envelope
	if err := json.Unmarshal(b, &env); err != nil {
		return 0, err
	}
	raw, err := base64.StdEncoding.DecodeString(env.Payload)
	if err != nil {
		return 0, err
	}
	var ix repo.Index
	if err := json.Unmarshal(raw, &ix); err != nil {
		return 0, err
	}
	return ix.Version, nil
}

func bundle(args []string) error {
	fs := flag.NewFlagSet("bundle", flag.ContinueOnError)
	dir := fs.String("repo", "", "repository folder")
	id := fs.String("id", "", "module id")
	sequence := fs.Uint64("sequence", 0, "the version")
	platform := fs.String("platform", "", "like linux/amd64")
	out := fs.String("o", "", "file to write")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *dir == "" || *id == "" || *sequence == 0 || *platform == "" || *out == "" {
		return errors.New("bundle: -repo, -id, -sequence, -platform and -o are needed")
	}
	root, err := os.ReadFile(filepath.Join(*dir, repo.RootFile))
	if err != nil {
		return err
	}
	rel, err := os.ReadFile(filepath.Join(*dir, filepath.FromSlash(repo.ReleasePath(*id, *sequence))))
	if err != nil {
		return err
	}
	f, err := os.OpenFile(*out, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	err = repo.WriteBundle(f, root, rel, filepath.Join(*dir, filepath.FromSlash(repo.ArchivePath(*id, *sequence, *platform))))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// reviewModule reviews a described module submitted for the community catalogue
// (ADR 0038): its verdict and findings, and the reviewer's sheet. It fails when
// the module would be refused.
func reviewModule(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("review", flag.ContinueOnError)
	hosts := fs.Bool("hosts", false, "look the hosts up in the DNS (the only thing that leaves this machine)")
	sheet := fs.String("sheet", "", "write the reviewer's sheet, in Markdown, to this file")
	asJSON := fs.Bool("json", false, "write the report as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("review: one module file is expected")
	}
	r, err := review.File(context.Background(), fs.Arg(0), review.Options{ResolveHosts: *hosts})
	if err != nil {
		return err
	}
	if *asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		if err := enc.Encode(r); err != nil {
			return err
		}
	} else {
		for _, f := range r.Findings {
			where := ""
			if f.Node != "" {
				where = " [" + f.Node + "]"
			}
			fmt.Fprintf(out, "%-5s %-16s%s %s\n", f.Level, f.Rule, where, f.Message)
		}
	}
	if *sheet != "" {
		f, err := os.Create(*sheet)
		if err != nil {
			return err
		}
		if err := review.Markdown(r, f); err != nil {
			f.Close()
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
	}
	if !r.Passed {
		return errors.New("review: the module is refused")
	}
	fmt.Fprintf(out, "%s %s: passed\n", r.Module, r.Version)
	return nil
}
