package main

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// The container image is published as plain files (ADR 0027): the read side
// of the registry protocol is only GETs, so a static site serves it, with no
// registry daemon and nothing to log into. The files are laid out as
// registryHandler, and the Caddy site of docs/operations/publishing.md, serve them:
//
//	v2/<repo>/blobs/sha256_<hex>
//	v2/<repo>/manifests/index/<tag or sha256_<hex>>   an image index
//	v2/<repo>/manifests/image/<tag or sha256_<hex>>   an image of one platform
//
// "sha256_" because a colon has no place in a Windows file name; the site
// turns the colon of the request into it.

const (
	mediaIndex       = "application/vnd.oci.image.index.v1+json"
	mediaManifest    = "application/vnd.oci.image.manifest.v1+json"
	mediaDockerList  = "application/vnd.docker.distribution.manifest.list.v2+json"
	mediaDockerImage = "application/vnd.docker.distribution.manifest.v2+json"
)

var hexRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

type descriptor struct {
	MediaType   string            `json:"mediaType"`
	Digest      string            `json:"digest"`
	Size        int64             `json:"size"`
	Platform    *platform         `json:"platform,omitempty"`
	Annotations map[string]string `json:"annotations,omitempty"`
}

type platform struct {
	OS           string `json:"os"`
	Architecture string `json:"architecture"`
}

type ociIndex struct {
	MediaType string       `json:"mediaType"`
	Manifests []descriptor `json:"manifests"`
}

type ociManifest struct {
	MediaType string       `json:"mediaType"`
	Config    descriptor   `json:"config"`
	Layers    []descriptor `json:"layers"`
}

// layout is an OCI image layout, read from the tar buildx writes.
type layout struct {
	index json.RawMessage
	blobs map[string][]byte // by "sha256:<hex>"
}

func readLayout(file string) (*layout, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	l := &layout{blobs: map[string][]byte{}}
	tr := tar.NewReader(f)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		name := path.Clean(h.Name)
		b, err := io.ReadAll(io.LimitReader(tr, 4<<30))
		if err != nil {
			return nil, err
		}
		switch {
		case name == "index.json":
			l.index = b
		case strings.HasPrefix(name, "blobs/sha256/"):
			hx := strings.TrimPrefix(name, "blobs/sha256/")
			sum := sha256.Sum256(b)
			if !hexRe.MatchString(hx) || hex.EncodeToString(sum[:]) != hx {
				return nil, fmt.Errorf("image: %s does not match its digest", name)
			}
			l.blobs["sha256:"+hx] = b
		}
	}
	if l.index == nil {
		return nil, errors.New("image: no index.json: not an OCI layout")
	}
	return l, nil
}

func isIndex(mt string) bool    { return mt == mediaIndex || mt == mediaDockerList }
func isManifest(mt string) bool { return mt == mediaManifest || mt == mediaDockerImage }

// platforms gives the image of each architecture, and the top of the image:
// what the tags name.
func (l *layout) platforms() (map[string]string, descriptor, error) {
	var top ociIndex
	if err := json.Unmarshal(l.index, &top); err != nil {
		return nil, descriptor{}, err
	}
	if len(top.Manifests) != 1 {
		return nil, descriptor{}, fmt.Errorf("image: %d images in the layout, one expected", len(top.Manifests))
	}
	root := top.Manifests[0]
	out := map[string]string{}
	add := func(d descriptor) error {
		if d.Annotations["vnd.docker.reference.type"] == "attestation-manifest" {
			return nil
		}
		arch := ""
		if d.Platform != nil {
			arch = d.Platform.Architecture
		}
		if arch == "" || arch == "unknown" {
			var m ociManifest
			if err := json.Unmarshal(l.blobs[d.Digest], &m); err != nil {
				return err
			}
			var cfg platform
			if err := json.Unmarshal(l.blobs[m.Config.Digest], &cfg); err != nil {
				return err
			}
			arch = cfg.Architecture
		}
		if arch == "" || arch == "unknown" {
			return nil
		}
		out[arch] = d.Digest
		return nil
	}
	switch {
	case isIndex(root.MediaType):
		var ix ociIndex
		if err := json.Unmarshal(l.blobs[root.Digest], &ix); err != nil {
			return nil, root, err
		}
		for _, d := range ix.Manifests {
			if err := add(d); err != nil {
				return nil, root, err
			}
		}
	case isManifest(root.MediaType):
		if err := add(root); err != nil {
			return nil, root, err
		}
	default:
		return nil, root, fmt.Errorf("image: %s", root.MediaType)
	}
	if len(out) == 0 {
		return nil, root, errors.New("image: no platform")
	}
	return out, root, nil
}

// check refuses a layout that lacks a blob its images name: what would be
// published could not be pulled.
func (l *layout) check(root descriptor) error {
	seen := map[string]bool{}
	var walk func(d descriptor) error
	walk = func(d descriptor) error {
		if seen[d.Digest] {
			return nil
		}
		seen[d.Digest] = true
		b, ok := l.blobs[d.Digest]
		if !ok {
			return fmt.Errorf("image: blob %s is missing", d.Digest)
		}
		switch {
		case isIndex(d.MediaType):
			var ix ociIndex
			if err := json.Unmarshal(b, &ix); err != nil {
				return err
			}
			for _, c := range ix.Manifests {
				if err := walk(c); err != nil {
					return err
				}
			}
		case isManifest(d.MediaType):
			var m ociManifest
			if err := json.Unmarshal(b, &m); err != nil {
				return err
			}
			if err := walk(m.Config); err != nil {
				return err
			}
			for _, c := range m.Layers {
				if err := walk(c); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return walk(root)
}

func fileName(digest string) string { return strings.Replace(digest, "sha256:", "sha256_", 1) }

// publishImage writes the layout's files into a registry folder, under the
// tags given, and returns the digest of each architecture's image.
func publishImage(file, dir, repo string, tags []string) (map[string]string, error) {
	l, err := readLayout(file)
	if err != nil {
		return nil, err
	}
	archs, root, err := l.platforms()
	if err != nil {
		return nil, err
	}
	if err := l.check(root); err != nil {
		return nil, err
	}
	base := filepath.Join(dir, "v2", repo)
	for _, sub := range []string{"blobs", "manifests/index", "manifests/image"} {
		if err := os.MkdirAll(filepath.Join(base, sub), 0o755); err != nil {
			return nil, err
		}
	}
	kinds := map[string]string{}
	var walk func(d descriptor)
	walk = func(d descriptor) {
		switch {
		case isIndex(d.MediaType):
			kinds[d.Digest] = "index"
			var ix ociIndex
			_ = json.Unmarshal(l.blobs[d.Digest], &ix)
			for _, c := range ix.Manifests {
				walk(c)
			}
		case isManifest(d.MediaType):
			kinds[d.Digest] = "image"
		}
	}
	walk(root)
	for dg, b := range l.blobs {
		if err := writeIfNew(filepath.Join(base, "blobs", fileName(dg)), b); err != nil {
			return nil, err
		}
		if k, ok := kinds[dg]; ok {
			if err := writeIfNew(filepath.Join(base, "manifests", k, fileName(dg)), b); err != nil {
				return nil, err
			}
		}
	}
	// A tag names one kind: the other's file, from an earlier release, goes.
	for _, t := range tags {
		k, other := kinds[root.Digest], "image"
		if k == "image" {
			other = "index"
		}
		_ = os.Remove(filepath.Join(base, "manifests", other, t))
		if err := os.WriteFile(filepath.Join(base, "manifests", k, t), l.blobs[root.Digest], 0o644); err != nil {
			return nil, err
		}
	}
	return archs, nil
}

func writeIfNew(p string, b []byte) error {
	if st, err := os.Stat(p); err == nil && st.Size() == int64(len(b)) {
		return nil
	}
	return os.WriteFile(p, b, 0o644)
}

var tagRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)

func imageCmd(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("image", flag.ContinueOnError)
	in := fs.String("oci", "", "OCI layout tar (docker buildx build --output type=oci,dest=…)")
	out := fs.String("o", "registry", "registry folder")
	repo := fs.String("repo", "protoflix", "repository name")
	tags := fs.String("tags", "latest", "comma-separated tags")
	digests := fs.String("digests", "", "file to write the digest of each architecture to (JSON)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *in == "" {
		return errors.New("image: -oci is required")
	}
	var list []string
	for t := range strings.SplitSeq(*tags, ",") {
		if t = strings.TrimSpace(t); t != "" {
			if !tagRe.MatchString(t) {
				return fmt.Errorf("image: bad tag %q", t)
			}
			list = append(list, t)
		}
	}
	archs, err := publishImage(*in, *out, *repo, list)
	if err != nil {
		return err
	}
	b, _ := json.MarshalIndent(archs, "", "  ")
	if *digests != "" {
		if err := os.WriteFile(*digests, b, 0o644); err != nil {
			return err
		}
	}
	fmt.Fprintf(stdout, "%s\n", b)
	return nil
}

// registryHandler serves a registry folder as the Caddy site does: for trials.
func registryHandler(dir string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Docker-Distribution-API-Version", "registry/2.0")
		p := strings.Replace(r.URL.Path, "sha256:", "sha256_", 1)
		if p == "/v2/" || p == "/v2" {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, "{}")
			return
		}
		parts := strings.Split(strings.Trim(p, "/"), "/")
		if len(parts) != 4 || parts[0] != "v2" || strings.Contains(p, "..") {
			http.NotFound(w, r)
			return
		}
		repo, kind, name := parts[1], parts[2], parts[3]
		switch kind {
		case "blobs":
			w.Header().Set("Content-Type", "application/octet-stream")
			http.ServeFile(w, r, filepath.Join(dir, "v2", repo, "blobs", name))
			return
		case "manifests":
			for k, mt := range map[string]string{"index": mediaIndex, "image": mediaManifest} {
				f := filepath.Join(dir, "v2", repo, "manifests", k, name)
				b, err := os.ReadFile(f)
				if err != nil {
					continue
				}
				sum := sha256.Sum256(b)
				w.Header().Set("Content-Type", mt)
				w.Header().Set("Docker-Content-Digest", "sha256:"+hex.EncodeToString(sum[:]))
				http.ServeContent(w, r, "", fileTime(f), bytes.NewReader(b))
				return
			}
		}
		http.NotFound(w, r)
	})
}

func serveCmd(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	dir := fs.String("dir", ".", "folder of the release files and the registry")
	addr := fs.String("addr", "127.0.0.1:5000", "address")
	if err := fs.Parse(args); err != nil {
		return err
	}
	files := http.FileServer(http.Dir(*dir))
	reg := registryHandler(*dir)
	fmt.Fprintf(stdout, "serving %s on %s\n", *dir, *addr)
	return http.ListenAndServe(*addr, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v2") {
			reg.ServeHTTP(w, r)
			return
		}
		files.ServeHTTP(w, r)
	}))
}

func fileTime(p string) (t time.Time) {
	if st, err := os.Stat(p); err == nil {
		t = st.ModTime()
	}
	return t
}
