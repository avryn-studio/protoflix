// Command protoflix-release makes the signed list of a release (ADR 0027):
//
//	protoflix-release keygen -o /a/safe/place/release.key
//	protoflix-release manifest -key release.key -version 0.2.0 -base-url https://…/0.2.0 -dist dist -o latest.json //	    [-images digests.json -image-ref updates.protoflix.club/protoflix]
//	protoflix-release image -oci image.tar -o registry -tags 0.2.0,latest -digests digests.json
//	protoflix-release serverkeys -root root.key -version 1 -keys <base64>[,<base64>] [-revoked …] -o keys.json
//	protoflix-release serve -dir site -addr 127.0.0.1:5000   (trials: the files and the registry)
//	protoflix-release app-manifest -key release.key -platform android-tv -apk tv.apk -metadata output-metadata.json \
//	    -min-server 1.1.0 -base-url https://…/stable/apps/android-tv/19 [-previous android-tv.json] -o android-tv.json
//	protoflix-release renew -key release.key -i latest.json   (or -app android-tv -i android-tv.json)
//	protoflix-release sums -key release.key -o SHA256SUMS file…   (signed, for hand downloads)
//	protoflix-release windows-resources -version 0.2.0 -about "ProtoFlix" -o cmd/protoflix/rsrc_windows_amd64.syso [-icon protoflix.ico]
//	protoflix-release windows-setup -stub uninstall.exe -dir <version> -o protoflix-0.2.0-windows-amd64-setup.exe
//	protoflix-release pubkey -key release.key   (the public half, PEM)
//
// The private key stays out of the repository, and off the machines that serve
// the releases. Publish latest.json, latest.json.sig and the files of dist.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"protoflix/server/internal/modules/repo"
	"protoflix/server/internal/platform/winapp"
	"protoflix/server/internal/updates"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, stdout io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: protoflix-release keygen|manifest|app-manifest|renew|image|serverkeys|serve|sums|pubkey|apk-check|windows-resources|windows-setup")
	}
	switch args[0] {
	case "keygen":
		return keygen(args[1:], stdout)
	case "renew":
		return renew(args[1:], stdout)
	case "manifest":
		return manifest(args[1:], stdout)
	case "app-manifest":
		return appManifest(args[1:], stdout)
	case "image":
		return imageCmd(args[1:], stdout)
	case "serverkeys":
		return serverKeys(args[1:], stdout)
	case "serve":
		return serveCmd(args[1:], stdout)
	case "sums":
		return sums(args[1:], stdout)
	case "pubkey":
		return pubkey(args[1:], stdout)
	case "apk-check":
		return apkCheck(args[1:], stdout)
	case "windows-resources":
		return windowsResources(args[1:], stdout)
	case "windows-setup":
		return windowsSetup(args[1:], stdout)
	}
	return fmt.Errorf("unknown command %q", args[0])
}

func keygen(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("keygen", flag.ContinueOnError)
	out := fs.String("o", "", "file for the private key")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *out == "" {
		return fmt.Errorf("keygen: -o is required")
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	// O_EXCL: a key is never overwritten by mistake.
	f, err := os.OpenFile(*out, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(base64.StdEncoding.EncodeToString(priv.Seed()) + "\n"); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "public key, for PROTOFLIX_UPDATE_KEYS at build time:\n%s\n", base64.StdEncoding.EncodeToString(pub))
	return nil
}

func manifest(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("manifest", flag.ContinueOnError)
	keyFile := fs.String("key", "", "private key file")
	ver := fs.String("version", "", "version of the release")
	base := fs.String("base-url", "", "where the files will be published")
	dist := fs.String("dist", "dist", "folder of the packages")
	notes := fs.String("notes", "", "file with the release notes")
	out := fs.String("o", "latest.json", "output (the signature goes beside it, .sig)")
	images := fs.String("images", "", "digests of the container image, by architecture (from the image command)")
	imageRef := fs.String("image-ref", "", "repository of the container image, as servers pull it")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *keyFile == "" || *ver == "" || *base == "" {
		return fmt.Errorf("manifest: -key, -version and -base-url are required")
	}
	key, err := readKey(*keyFile)
	if err != nil {
		return fmt.Errorf("manifest: %w", err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	m := updates.Manifest{Version: *ver, ReleasedAt: now, Expires: now.Add(updates.ManifestLife), Artifacts: map[string]updates.Artifact{}}
	if *notes != "" {
		b, err := os.ReadFile(*notes)
		if err != nil {
			return err
		}
		m.Notes = string(b)
	}
	for _, arch := range []string{"amd64", "arm64"} {
		for kind, name := range map[string]string{
			updates.LayoutDeb: "protoflix_" + *ver + "_" + arch + ".deb",
			updates.LayoutTar: "protoflix-" + *ver + "-linux-" + arch + ".tar.gz",
			updates.LayoutWin: "protoflix-" + *ver + "-windows-" + arch + "-setup.exe",
		} {
			a, err := artifact(filepath.Join(*dist, name), strings.TrimSuffix(*base, "/")+"/"+name)
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return err
			}
			m.Artifacts[kind+"-"+arch] = a
		}
	}
	if *images != "" {
		if *imageRef == "" {
			return fmt.Errorf("manifest: -images needs -image-ref")
		}
		b, err := os.ReadFile(*images)
		if err != nil {
			return err
		}
		var byArch map[string]string
		if err := json.Unmarshal(b, &byArch); err != nil {
			return err
		}
		m.Images = map[string]updates.Image{}
		for arch, dg := range byArch {
			m.Images[arch] = updates.Image{Ref: *imageRef, Digest: dg}
		}
	}
	if len(m.Artifacts) == 0 && len(m.Images) == 0 {
		return fmt.Errorf("manifest: no package of version %s in %s, and no image", *ver, *dist)
	}
	body, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	sig := updates.Sign(body, key)
	// Check what was made with the public half before anything leaves here.
	if _, err := updates.Verify(body, sig, []ed25519.PublicKey{key.Public().(ed25519.PublicKey)}); err != nil {
		return err
	}
	if err := os.WriteFile(*out, body, 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(*out+".sig", sig, 0o644); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s: %d files, signed\n", *out, len(m.Artifacts))
	return nil
}

// windowsSetup makes the Windows setup program: the stub (cmd/protoflix-setup),
// then the files of the version as an archive (ADR 0075).
func windowsSetup(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("windows-setup", flag.ContinueOnError)
	stub := fs.String("stub", "", "the setup program, without files")
	dir := fs.String("dir", "", "the files of the version")
	out := fs.String("o", "", "output")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *stub == "" || *dir == "" || *out == "" {
		return fmt.Errorf("windows-setup: -stub, -dir and -o are required")
	}
	for _, need := range []string{winapp.Binary, winapp.Uninstaller, winapp.Tray, winapp.Icon, "protoflix-engine.exe", "web/index.html", "ffmpeg/bin/ffmpeg.exe", "ffmpeg/bin/ffprobe.exe"} {
		if st, err := os.Stat(filepath.Join(*dir, filepath.FromSlash(need))); err != nil || !st.Mode().IsRegular() {
			return fmt.Errorf("windows-setup: %s is missing from %s", need, *dir)
		}
	}
	if err := winapp.Pack(*out, *stub, *dir); err != nil {
		return err
	}
	st, err := os.Stat(*out)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s: %d MiB\n", *out, st.Size()>>20)
	return nil
}

func artifact(path, url string) (updates.Artifact, error) {
	f, err := os.Open(path)
	if err != nil {
		return updates.Artifact{}, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return updates.Artifact{}, err
	}
	return updates.Artifact{URL: url, SHA256: hex.EncodeToString(h.Sum(nil)), Size: n}, nil
}

// readKey reads a private key file as keygen writes it.
func readKey(file string) (ed25519.PrivateKey, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	switch {
	case err != nil:
	case len(b) == ed25519.SeedSize: // keygen here
		return ed25519.NewKeyFromSeed(b), nil
	case len(b) == ed25519.PrivateKeySize: // pfrepo keygen: the root key
		return ed25519.PrivateKey(b), nil
	}
	return nil, fmt.Errorf("%s is not a private key", file)
}

// serverKeys signs, with the root key, the list of the keys that sign server
// releases (repo.ServerKeys), published as keys.json beside latest.json.
func serverKeys(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("serverkeys", flag.ContinueOnError)
	rootFile := fs.String("root", "", "root private key file")
	ver := fs.Uint64("version", 0, "version of the list, higher than the last one")
	list := fs.String("keys", "", "comma-separated base64 public keys that sign releases")
	revoked := fs.String("revoked", "", "comma-separated base64 public keys that were stolen")
	out := fs.String("o", repo.ServerKeysFile, "output")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *rootFile == "" || *ver == 0 || *list == "" {
		return fmt.Errorf("serverkeys: -root, -version and -keys are required")
	}
	root, err := readKey(*rootFile)
	if err != nil {
		return err
	}
	k := repo.ServerKeys{Version: *ver}
	for _, pair := range []struct {
		in  string
		out *[]string
	}{{*list, &k.Keys}, {*revoked, &k.Revoked}} {
		keys, err := updates.ParseKeys(pair.in)
		if err != nil {
			return err
		}
		for _, p := range keys {
			*pair.out = append(*pair.out, repo.FormatKey(p))
		}
	}
	b, err := repo.SignServerKeys(k, root)
	if err != nil {
		return err
	}
	if _, _, _, err := repo.OpenServerKeys(b, root.Public().(ed25519.PublicKey), 0); err != nil {
		return err
	}
	if err := os.WriteFile(*out, b, 0o644); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s: version %d, %d keys, signed by root %s\n", *out, k.Version, len(k.Keys), repo.KeyID(root.Public().(ed25519.PublicKey)))
	return nil
}

// renew signs the published manifest again with a new expiry date, the release unchanged
// (audit V1, 8.1): run at least once per updates.ManifestLife, new version or not
// (deploy/package/renew-manifest.sh). It refuses a manifest it cannot verify with the key.
func renew(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("renew", flag.ContinueOnError)
	keyFile := fs.String("key", "", "private key file")
	in := fs.String("i", "latest.json", "the published manifest (its .sig beside it)")
	out := fs.String("o", "", "output (default: the input, replaced)")
	app := fs.String("app", "", "the manifest is an app's (ADR 0063): its platform, android-tv or android-mobile")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *keyFile == "" {
		return fmt.Errorf("renew: -key is required")
	}
	if *out == "" {
		*out = *in
	}
	key, err := readKey(*keyFile)
	if err != nil {
		return fmt.Errorf("renew: %w", err)
	}
	if *app != "" {
		return renewApp(key, *app, *in, *out, stdout)
	}
	pub := []ed25519.PublicKey{key.Public().(ed25519.PublicKey)}
	raw, err := os.ReadFile(*in)
	if err != nil {
		return err
	}
	sig, err := os.ReadFile(*in + ".sig")
	if err != nil {
		return err
	}
	m, err := updates.Verify(raw, sig, pub)
	if err != nil {
		return fmt.Errorf("renew: %s is not signed by this key: %w", *in, err)
	}
	m.Expires = time.Now().UTC().Truncate(time.Second).Add(updates.ManifestLife)
	body, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	sig = updates.Sign(body, key)
	if _, err := updates.Verify(body, sig, pub); err != nil {
		return err
	}
	if err := os.WriteFile(*out+".tmp", body, 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(*out+".sig", sig, 0o644); err != nil {
		return err
	}
	if err := os.Rename(*out+".tmp", *out); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s: version %s, valid until %s\n", *out, m.Version, m.Expires.Format(time.DateOnly))
	return nil
}
