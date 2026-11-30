package studio

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
)

// The images of a draft: what its surfaces show with « Image du module ». They are
// kept beside the draft, checked as an installed module's are (ADR 0030: PNG, JPEG
// or WebP by their bytes, 512 KiB at most), and go into its package.

const (
	maxAsset  = 512 << 10
	maxAssets = 32
)

var assetName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}\.(png|jpg|jpeg|webp)$`)

// ErrNoAsset: no such image.
var ErrNoAsset = errors.New("studio: no such image")

// FilesDir holds a draft's files: its assets folder, as in a module's package.
func (s *Studio) FilesDir(id string) string { return filepath.Join(s.dir, "files", id) }

func (s *Studio) assetsDir(id string) string { return filepath.Join(s.FilesDir(id), "assets") }

// Asset is an image of a draft.
type Asset struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// Assets lists a draft's images.
func (s *Studio) Assets(id string) ([]Asset, error) {
	if !idPattern.MatchString(id) {
		return nil, ErrNotFound
	}
	entries, err := os.ReadDir(s.assetsDir(id))
	if errors.Is(err, os.ErrNotExist) {
		return []Asset{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []Asset{}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() || !assetName.MatchString(e.Name()) {
			continue
		}
		out = append(out, Asset{Name: e.Name(), Size: info.Size()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// PutAsset keeps an image, refused unless its bytes say PNG, JPEG or WebP.
func (s *Studio) PutAsset(id, name string, r io.Reader) error {
	if !idPattern.MatchString(id) {
		return ErrNotFound
	}
	if !assetName.MatchString(name) {
		return invalid("an image is named in lower case and ends in .png, .jpg or .webp")
	}
	if _, err := s.Get(id); err != nil {
		return err
	}
	b, err := io.ReadAll(io.LimitReader(r, maxAsset+1))
	if err != nil {
		return err
	}
	if len(b) > maxAsset {
		return &Error{Code: "too_large", Message: fmt.Sprintf("an image of %d bytes at most", maxAsset), Status: 413}
	}
	if kind := http.DetectContentType(b); !slices.Contains([]string{"image/png", "image/jpeg", "image/webp"}, kind) {
		return invalid("only PNG, JPEG and WebP images, by their content")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	list, _ := os.ReadDir(s.assetsDir(id))
	if _, err := os.Stat(filepath.Join(s.assetsDir(id), name)); errors.Is(err, os.ErrNotExist) && len(list) >= maxAssets {
		return &Error{Code: "too_many", Message: fmt.Sprintf("%d images at most", maxAssets), Status: 409}
	}
	if err := os.MkdirAll(s.assetsDir(id), 0o700); err != nil {
		return err
	}
	tmp := filepath.Join(s.assetsDir(id), "."+name+".tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(s.assetsDir(id), name))
}

// GetAsset reads an image, with its type.
func (s *Studio) GetAsset(id, name string) ([]byte, string, error) {
	if !idPattern.MatchString(id) || !assetName.MatchString(name) {
		return nil, "", ErrNoAsset
	}
	root, err := os.OpenRoot(s.assetsDir(id))
	if err != nil {
		return nil, "", ErrNoAsset
	}
	defer root.Close()
	f, err := root.Open(name)
	if err != nil {
		return nil, "", ErrNoAsset
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxAsset+1))
	if err != nil || len(b) > maxAsset {
		return nil, "", ErrNoAsset
	}
	return b, http.DetectContentType(b), nil
}

// DeleteAsset removes an image.
func (s *Studio) DeleteAsset(id, name string) error {
	if !idPattern.MatchString(id) || !assetName.MatchString(name) {
		return ErrNoAsset
	}
	if err := os.Remove(filepath.Join(s.assetsDir(id), name)); errors.Is(err, os.ErrNotExist) {
		return ErrNoAsset
	} else if err != nil {
		return err
	}
	return nil
}
