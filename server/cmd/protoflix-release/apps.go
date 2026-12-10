package main

import (
	"crypto/ed25519"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"protoflix/server/internal/clientapps"
	"protoflix/server/internal/updates"
)

// appManifest signs the manifest of one app's build for the channel (ADR 0063), published as
// stable/apps/<platform>.json beside latest.json, the APK under -base-url.
func appManifest(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("app-manifest", flag.ContinueOnError)
	keyFile := fs.String("key", "", "private key file (the release key)")
	platform := fs.String("platform", "", "android-tv or android-mobile")
	apk := fs.String("apk", "", "the signed APK")
	metadata := fs.String("metadata", "", "the build's output-metadata.json, as Gradle writes it")
	minServer := fs.String("min-server", "", "the oldest server version this build works with")
	base := fs.String("base-url", "", "where the APK will be published (its file name is added)")
	previous := fs.String("previous", "", "the manifest published now, if any: the new build must be newer")
	notes := fs.String("notes", "", "file with the release notes")
	out := fs.String("o", "", "output (the signature goes beside it, .sig); default <platform>.json")
	if err := fs.Parse(args); err != nil {
		return err
	}
	app, ok := clientapps.Apps[*platform]
	if !ok {
		return fmt.Errorf("app-manifest: -platform is android-tv or android-mobile")
	}
	if *keyFile == "" || *apk == "" || *metadata == "" || *minServer == "" || *base == "" {
		return fmt.Errorf("app-manifest: -key, -apk, -metadata, -min-server and -base-url are required")
	}
	if *out == "" {
		*out = *platform + ".json"
	}
	key, err := readKey(*keyFile)
	if err != nil {
		return fmt.Errorf("app-manifest: %w", err)
	}
	raw, err := os.ReadFile(*metadata)
	if err != nil {
		return err
	}
	var meta struct {
		ApplicationID string `json:"applicationId"`
		Elements      []struct {
			VersionCode int64  `json:"versionCode"`
			VersionName string `json:"versionName"`
		} `json:"elements"`
	}
	if err := json.Unmarshal(raw, &meta); err != nil || len(meta.Elements) == 0 || meta.Elements[0].VersionCode <= 0 {
		return fmt.Errorf("app-manifest: %s is not a build's output-metadata.json", *metadata)
	}
	if meta.ApplicationID != "" && meta.ApplicationID != app.Package {
		return fmt.Errorf("app-manifest: %s is the build of %s, not of %s", *metadata, meta.ApplicationID, app.Package)
	}
	// The APK must be the project's: the servers would refuse it anyway, said here first.
	signers, err := updates.APKSigners(*apk)
	if err != nil {
		return fmt.Errorf("app-manifest: %w", err)
	}
	if !slices.Contains(signers, app.Signer) {
		return fmt.Errorf("app-manifest: %s is signed by %s, not by the certificate of %s (%s)", *apk, strings.Join(signers, ", "), app.Name, app.Signer)
	}
	name := filepath.Base(*apk)
	a, err := artifact(*apk, strings.TrimSuffix(*base, "/")+"/"+name)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Truncate(time.Second)
	m := updates.AppManifest{Platform: *platform, Package: app.Package, VersionCode: meta.Elements[0].VersionCode,
		VersionName: meta.Elements[0].VersionName, MinServer: *minServer, ReleasedAt: now,
		Expires: now.Add(updates.ManifestLife), APK: a, Signer: app.Signer}
	if *previous != "" {
		b, err := os.ReadFile(*previous)
		if err != nil {
			return err
		}
		var p updates.AppManifest
		if err := json.Unmarshal(b, &p); err != nil {
			return fmt.Errorf("app-manifest: %s: %w", *previous, err)
		}
		if p.VersionCode >= m.VersionCode {
			return fmt.Errorf("app-manifest: the channel already has %s (%d); this build is %s (%d)", p.VersionName, p.VersionCode, m.VersionName, m.VersionCode)
		}
	}
	if *notes != "" {
		b, err := os.ReadFile(*notes)
		if err != nil {
			return err
		}
		m.Notes = string(b)
	}
	return writeApp(key, m, *out, stdout)
}

// renewApp signs an app's manifest again with a new expiry date, the build unchanged.
func renewApp(key ed25519.PrivateKey, platform, in, out string, stdout io.Writer) error {
	raw, err := os.ReadFile(in)
	if err != nil {
		return err
	}
	sig, err := os.ReadFile(in + ".sig")
	if err != nil {
		return err
	}
	m, err := updates.VerifyApp(raw, sig, []ed25519.PublicKey{key.Public().(ed25519.PublicKey)}, platform)
	if err != nil {
		return fmt.Errorf("renew: %s is not signed by this key: %w", in, err)
	}
	m.Expires = time.Now().UTC().Truncate(time.Second).Add(updates.ManifestLife)
	return writeApp(key, m, out, stdout)
}

func writeApp(key ed25519.PrivateKey, m updates.AppManifest, out string, stdout io.Writer) error {
	body, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	sig := updates.SignApp(body, key)
	// Check what was made with the public half before anything leaves here.
	if _, err := updates.VerifyApp(body, sig, []ed25519.PublicKey{key.Public().(ed25519.PublicKey)}, m.Platform); err != nil {
		return err
	}
	if err := os.WriteFile(out+".tmp", body, 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(out+".sig", sig, 0o644); err != nil {
		return err
	}
	if err := os.Rename(out+".tmp", out); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s: %s %s (%d), server %s or later, valid until %s\n", out, m.Platform, m.VersionName, m.VersionCode,
		m.MinServer, m.Expires.Format(time.DateOnly))
	return nil
}

// apkCheck refuses an APK that is not signed by the project's certificate for its platform
// (audit V1, 8.3): the package script takes the APKs from any folder it is given.
//
//	protoflix-release apk-check -platform android-tv -apk tv-release.apk
func apkCheck(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("apk-check", flag.ContinueOnError)
	platform := fs.String("platform", "", "android-tv or android-mobile")
	apk := fs.String("apk", "", "the signed APK")
	if err := fs.Parse(args); err != nil {
		return err
	}
	app, ok := clientapps.Apps[*platform]
	if !ok || *apk == "" {
		return fmt.Errorf("apk-check: -platform (%s) and -apk are required", strings.Join(clientapps.Platforms(), " or "))
	}
	signers, err := updates.APKSigners(*apk)
	if err != nil {
		return fmt.Errorf("apk-check: %s: %w", *apk, err)
	}
	if !slices.Contains(signers, app.Signer) {
		return fmt.Errorf("apk-check: %s is signed by %s, not by the certificate of %s (%s)", *apk, strings.Join(signers, ", "), app.Name, app.Signer)
	}
	fmt.Fprintf(stdout, "%s: signed by the %s certificate\n", *apk, app.Name)
	return nil
}
