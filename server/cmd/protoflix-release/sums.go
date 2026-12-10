package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// sums writes SHA256SUMS for the files of a release and signs it with the release key
// (audit V1, 8.1): someone who downloads a .deb or a .tar by hand can check it with
// sha256sum and openssl, against the public key published in the repository
// (deploy/package/release-key.pem), without trusting the host that serves the files.
//
//	protoflix-release sums -key release.key -o dir/SHA256SUMS file…
//
// The signature (SHA256SUMS.sig) is the 64 raw bytes of Ed25519 over the file as it is, which
// openssl checks with:
//
//	openssl pkeyutl -verify -pubin -inkey release-key.pem -rawin -in SHA256SUMS -sigfile SHA256SUMS.sig
//
// A line of SHA256SUMS starts with hexadecimal digits: it can never pass for a signed
// manifest, whose signature covers a prefix of its own.
func sums(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("sums", flag.ContinueOnError)
	keyFile := fs.String("key", "", "private key file")
	out := fs.String("o", "SHA256SUMS", "output (the signature goes beside it, .sig)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *keyFile == "" || fs.NArg() == 0 {
		return fmt.Errorf("sums: -key and at least one file are required")
	}
	key, err := readKey(*keyFile)
	if err != nil {
		return fmt.Errorf("sums: %w", err)
	}
	body, err := sumsOf(fs.Args())
	if err != nil {
		return err
	}
	sig := ed25519.Sign(key, body)
	if !ed25519.Verify(key.Public().(ed25519.PublicKey), body, sig) {
		return fmt.Errorf("sums: the signature does not verify")
	}
	if err := os.WriteFile(*out, body, 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(*out+".sig", sig, 0o644); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s: %d files, signed\n", *out, len(fs.Args()))
	return nil
}

// sumsOf gives the lines of sha256sum, sorted by name, for files named by their base name.
func sumsOf(files []string) ([]byte, error) {
	type line struct{ name, sum string }
	var lines []line
	for _, f := range files {
		name := filepath.Base(f)
		if strings.ContainsAny(name, " \n\\") {
			return nil, fmt.Errorf("sums: %q: a name without spaces, newlines or backslashes", name)
		}
		a, err := artifact(f, "")
		if err != nil {
			return nil, err
		}
		lines = append(lines, line{name, a.SHA256})
	}
	slices.SortFunc(lines, func(a, b line) int { return strings.Compare(a.name, b.name) })
	var b strings.Builder
	for _, l := range lines {
		fmt.Fprintf(&b, "%s  %s\n", l.sum, l.name)
	}
	return []byte(b.String()), nil
}

// pubkey prints the public half of a release key as PEM, for openssl and the repository.
func pubkey(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("pubkey", flag.ContinueOnError)
	keyFile := fs.String("key", "", "private key file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	key, err := readKey(*keyFile)
	if err != nil {
		return fmt.Errorf("pubkey: %w", err)
	}
	der, err := x509.MarshalPKIXPublicKey(key.Public())
	if err != nil {
		return err
	}
	sum := sha256.Sum256(key.Public().(ed25519.PublicKey))
	fmt.Fprintf(stdout, "# ProtoFlix release key, sha256 %s\n", hex.EncodeToString(sum[:]))
	return pem.Encode(stdout, &pem.Block{Type: "PUBLIC KEY", Bytes: der})
}
