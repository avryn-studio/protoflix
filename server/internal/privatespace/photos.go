package privatespace

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"protoflix/server/internal/identity"
	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/storage"
)

const (
	photosFolder = "photos"
	// maxPhoto: a phone's largest is far below; a file this big is something else.
	maxPhoto      = 256 << 20
	maxThumbnails = 2 // at once: each is a process
	// maxPhotoPixels: 150 megapixels, above the largest camera sensors. A picture declaring more is a
	// decompression bomb: a few hundred kilobytes that decode to gigabytes (audit V1, 3.6).
	maxPhotoPixels = 150_000_000
)

// ThumbnailWidths are the sizes served. A fixed list: a client cannot fill the
// disk by asking for every width.
var ThumbnailWidths = []int{320, 1280}

// Refusals of photos.
var (
	ErrPhotoTooLarge = &Error{"photo_too_large", 413, "this picture is larger than 256 MiB"}
	ErrNoThumbnail   = &Error{"thumbnail_unavailable", 404, "no thumbnail of this picture can be made"}
	ErrBadWidth      = &Error{"validation_failed", 422, "width: 320 or 1280"}
	ErrBadCursor     = &Error{"validation_failed", 400, "cursor: invalid"}
)

// Photo as stored.
type Photo struct {
	ID, Account id.ID
	FileName    string
	ContentType string
	Size        int64
	Width       int
	Height      int
	Exif
	SortAt    string
	CreatedAt time.Time
}

// PhotoLocation is where a photo was taken: its owner's eyes only.
type PhotoLocation struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

// PhotoView is a photo as its owner sees it.
type PhotoView struct {
	ID           string         `json:"id"`
	Name         string         `json:"name"`
	ContentType  string         `json:"content_type"`
	SizeBytes    int64          `json:"size_bytes"`
	Width        int            `json:"width"`
	Height       int            `json:"height"`
	TakenAt      *string        `json:"taken_at"`
	Location     *PhotoLocation `json:"location"`
	Camera       string         `json:"camera,omitempty"`
	Orientation  int            `json:"orientation"`
	URL          string         `json:"url"`
	ThumbnailURL string         `json:"thumbnail_url"`
	CreatedAt    time.Time      `json:"created_at"`
}

// PhotoPage is a page of photos, most recent first.
type PhotoPage struct {
	Items      []PhotoView `json:"items"`
	Total      int         `json:"total"`
	NextCursor *string     `json:"next_cursor"`
}

// PhotoFile is a picture ready to serve.
type PhotoFile struct {
	File        *os.File
	ContentType string
	ModTime     time.Time
	ETag        string
}

func isPhotoName(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".heic", ".heif":
		return true
	}
	return false
}

// photoType reads what a file really is. SVG and anything that can carry a
// script never get through: this type is sent to browsers.
func photoType(head []byte) string {
	if len(head) >= 12 && string(head[4:8]) == "ftyp" {
		switch string(head[8:12]) {
		case "heic", "heix", "hevc", "hevx", "mif1", "msf1":
			return "image/heic"
		}
		return ""
	}
	switch ct := http.DetectContentType(head); ct {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
		return ct
	}
	return ""
}

func (s *Service) photoDir(account id.ID) string {
	return filepath.Join(s.accountDir(account), photosFolder)
}

func (s *Service) thumbDir(account id.ID) string {
	return filepath.Join(s.o.ThumbDir, filepath.Base(s.accountDir(account)))
}

// finishPhoto files a whole upload as a photo. What cannot be read as a picture
// goes: the name was only a promise.
func (s *Service) finishPhoto(ctx context.Context, u Upload) error {
	part := s.partPath(u.ID)
	refuse := func() error {
		_ = os.Remove(part)
		_ = s.store.DeleteUpload(ctx, u.ID)
		return ErrNotMedia
	}
	f, err := os.Open(part)
	if err != nil {
		return err
	}
	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	ct := photoType(head[:n])
	var x Exif
	switch ct {
	case "image/jpeg":
		if _, err := f.Seek(0, io.SeekStart); err == nil {
			x = readExif(f)
		}
	case "image/heic":
		if st, err := f.Stat(); err == nil {
			x = readHEIFExif(f, st.Size())
		}
	}
	f.Close()
	if ct == "" {
		return refuse()
	}
	width, height, err := s.pictureSize(ctx, part)
	if err != nil && !errors.Is(err, ErrNotMedia) {
		return err // not checked: kept whole, as in finish
	}
	if err != nil || int64(width)*int64(height) > maxPhotoPixels {
		return refuse()
	}
	dir := s.photoDir(u.Account)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	final, err := storage.Import(dir, part, u.Filename)
	if err != nil {
		return err
	}
	now := s.o.Now().UTC().Truncate(time.Millisecond)
	if x.Orientation == 0 {
		x.Orientation = 1
	}
	sortAt := x.TakenAt
	if sortAt == "" {
		sortAt = now.Format("2006-01-02T15:04:05")
	}
	p := Photo{ID: id.New(), Account: u.Account, FileName: final, ContentType: ct, Size: u.Size, Width: width, Height: height,
		Exif: x, SortAt: sortAt, CreatedAt: now}
	if err := s.store.CreatePhoto(ctx, p); err != nil {
		_ = os.Remove(filepath.Join(dir, final))
		return err
	}
	return s.store.DeleteUpload(ctx, u.ID)
}

// pictureSize asks the analysis what the file holds. Without a prober nothing
// more can be said, and the type read from its first bytes stands. ErrNotMedia:
// no picture in it; any other error says nothing of the file.
func (s *Service) pictureSize(ctx context.Context, file string) (int, int, error) {
	if s.o.Prober == nil {
		return 0, 0, nil
	}
	root, err := storage.OpenRoot(filepath.Dir(file))
	if err != nil {
		return 0, 0, err
	}
	defer root.Close()
	a, err := s.o.Prober.Probe(ctx, root, filepath.Base(file))
	if errors.Is(err, ma.ErrUnreadable) {
		return 0, 0, ErrNotMedia
	}
	if err != nil {
		return 0, 0, err
	}
	for _, st := range a.Streams {
		if st.Kind == ma.Video && st.Width > 0 && st.Height > 0 {
			return st.Width, st.Height, nil
		}
	}
	return 0, 0, ErrNotMedia
}

func photoView(p Photo) PhotoView {
	pid := id.Encode(id.Photo, p.ID)
	v := PhotoView{ID: pid, Name: p.FileName, ContentType: p.ContentType, SizeBytes: p.Size, Width: p.Width, Height: p.Height,
		Camera: p.Camera, Orientation: p.Orientation, CreatedAt: p.CreatedAt,
		URL: "/api/v1/me/library/photos/" + pid + "/file", ThumbnailURL: "/api/v1/me/library/photos/" + pid + "/thumbnail"}
	if p.TakenAt != "" {
		t := p.TakenAt
		v.TakenAt = &t
	}
	if p.Latitude != nil && p.Longitude != nil {
		v.Location = &PhotoLocation{Latitude: *p.Latitude, Longitude: *p.Longitude}
	}
	return v
}

// Photos lists the caller's. Nobody else's can be asked for: the account is
// not a parameter.
func (s *Service) Photos(ctx context.Context, p identity.Principal, cursor string, limit int) (PhotoPage, error) {
	offset := 0
	if cursor != "" {
		n, err := strconv.Atoi(cursor)
		if err != nil || n < 0 {
			return PhotoPage{}, ErrBadCursor
		}
		offset = n
	}
	if limit <= 0 || limit > 200 {
		limit = 60
	}
	rows, total, err := s.store.Photos(ctx, p.AccountID, offset, limit)
	if err != nil {
		return PhotoPage{}, err
	}
	out := PhotoPage{Items: make([]PhotoView, len(rows)), Total: total}
	for i, r := range rows {
		out.Items[i] = photoView(r)
	}
	if next := offset + len(rows); next < total {
		c := strconv.Itoa(next)
		out.NextCursor = &c
	}
	return out, nil
}

// OpenPhoto opens a photo of the caller.
func (s *Service) OpenPhoto(ctx context.Context, p identity.Principal, photoID id.ID) (PhotoFile, error) {
	ph, err := s.store.Photo(ctx, p.AccountID, photoID)
	if err != nil {
		return PhotoFile{}, err
	}
	root, err := os.OpenRoot(s.photoDir(p.AccountID))
	if err != nil {
		return PhotoFile{}, ErrNotFound
	}
	defer root.Close()
	f, err := root.Open(ph.FileName)
	if err != nil {
		return PhotoFile{}, ErrNotFound
	}
	return PhotoFile{File: f, ContentType: ph.ContentType, ModTime: ph.CreatedAt, ETag: fmt.Sprintf(`"%x"`, ph.ID.Bytes()[10:])}, nil
}

// Thumbnail opens a small copy of a photo, made once. It carries no metadata:
// where a photo was taken stays out of what is shared by accident.
func (s *Service) Thumbnail(ctx context.Context, p identity.Principal, photoID id.ID, width int) (PhotoFile, error) {
	if !slices.Contains(ThumbnailWidths, width) {
		return PhotoFile{}, ErrBadWidth
	}
	ph, err := s.store.Photo(ctx, p.AccountID, photoID)
	if err != nil {
		return PhotoFile{}, err
	}
	dir := s.thumbDir(p.AccountID)
	file := filepath.Join(dir, fmt.Sprintf("%x-%d.jpg", ph.ID.Bytes(), width))
	if _, err := os.Stat(file); errors.Is(err, fs.ErrNotExist) {
		if err := s.makeThumbnail(ctx, ph, file, width); err != nil {
			return PhotoFile{}, err
		}
	}
	f, err := os.Open(file)
	if err != nil {
		return PhotoFile{}, ErrNoThumbnail
	}
	return PhotoFile{File: f, ContentType: "image/jpeg", ModTime: ph.CreatedAt, ETag: fmt.Sprintf(`"%x-%d"`, ph.ID.Bytes()[10:], width)}, nil
}

func (s *Service) makeThumbnail(ctx context.Context, ph Photo, file string, width int) error {
	if s.o.MakeThumbnail == nil || s.o.ThumbDir == "" {
		return ErrNoThumbnail
	}
	select {
	case s.thumbs <- struct{}{}:
		defer func() { <-s.thumbs }()
	case <-ctx.Done():
		return ctx.Err()
	}
	if _, err := os.Stat(file); err == nil {
		return nil // made by another request while this one waited
	}
	if _, err := os.Stat(file + ".failed"); err == nil {
		return ErrNoThumbnail // a picture that failed once is not decoded again at each look (audit V1, 3.6)
	}
	b, err := s.o.MakeThumbnail(ctx, s.photoDir(ph.Account), ph.FileName, width)
	if err != nil || !bytes.HasPrefix(b, []byte{0xFF, 0xD8}) {
		s.o.Logger.InfoContext(ctx, "thumbnail not made", "error", err)
		if ctx.Err() == nil && os.MkdirAll(filepath.Dir(file), 0o700) == nil {
			_ = os.WriteFile(file+".failed", nil, 0o600)
		}
		return ErrNoThumbnail
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), "thumb-*.part")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), file)
}

// DeletePhoto removes a photo of the caller from the disk: this cannot be
// undone, the caller has confirmed.
func (s *Service) DeletePhoto(ctx context.Context, p identity.Principal, photoID id.ID, confirm string) error {
	if confirm != "item" {
		return ErrNeedConfirm
	}
	ph, err := s.store.Photo(ctx, p.AccountID, photoID)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(s.photoDir(p.AccountID))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err == nil {
		err = root.Remove(ph.FileName)
		root.Close()
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	for _, w := range ThumbnailWidths {
		_ = os.Remove(filepath.Join(s.thumbDir(p.AccountID), fmt.Sprintf("%x-%d.jpg", ph.ID.Bytes(), w)))
	}
	return s.store.DeletePhoto(ctx, p.AccountID, photoID)
}
