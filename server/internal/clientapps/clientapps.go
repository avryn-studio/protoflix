// Package clientapps knows the native apps a server hands to its devices (ADR 0023, 0033, 0063):
// the one its package carries, and the newer one it may have taken from the project's channel.
// The two are read the same way, and the newer is the one served.
package clientapps

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// App is one native app.
type App struct {
	Platform string // as the API names it: android-tv
	Package  string // Android's application id
	Name     string // as people see it
	// Signer is the SHA-256 of the certificate the project signs it with, as the download page
	// publishes it: a build signed otherwise is never taken from the channel.
	Signer string
}

// Apps are the apps this server knows, by platform.
var Apps = map[string]App{
	"android-tv":     {"android-tv", "dev.protoflix.tv", "Android TV", "0b755fa8ee21a2be41201b54321040443fa9821d84fcd630649247c7cf123e37"},
	"android-mobile": {"android-mobile", "dev.protoflix.mobile", "Android", "605c16ca67250251ab5f53c6c14832816703dbb6a1f6fb8f1a7d06fe7682cc59"},
}

// Platforms lists them in a fixed order.
func Platforms() []string { return []string{"android-tv", "android-mobile"} }

// Local is a build on this machine.
type Local struct {
	Platform    string
	VersionCode int64
	VersionName string
	// APK is the file's path; Size and ModTime say when it changed.
	APK     string
	Size    int64
	ModTime time.Time
	// Taken: it came from the channel, not with the server's package.
	Taken bool
}

// ErrNone is a platform with no build here.
var ErrNone = errors.New("clientapps: no build of this app here")

// meta is the build's output-metadata.json, as Gradle writes it; a taken build is written the same way.
type meta struct {
	Elements []struct {
		VersionCode int64  `json:"versionCode"`
		VersionName string `json:"versionName"`
	} `json:"elements"`
}

// Carried reads the build of the server's package: <platform>.apk and <platform>.json in dir.
func Carried(dir, platform string) (*Local, error) {
	if _, ok := Apps[platform]; !ok || dir == "" {
		return nil, ErrNone
	}
	return read(dir, platform+".apk", platform+".json", platform, false)
}

// TakenDir is the folder of a build taken from the channel: <dir>/<platform>-<versionCode>, written
// whole elsewhere, then renamed into place, so that it is never seen half written.
func TakenDir(dir, platform string, code int64) string {
	return filepath.Join(dir, platform+"-"+strconv.FormatInt(code, 10))
}

// Taken reads the newest build taken from the channel in dir, and lists the folders of older ones.
func Taken(dir, platform string) (*Local, []string, error) {
	if _, ok := Apps[platform]; !ok || dir == "" {
		return nil, nil, ErrNone
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, ErrNone
	}
	var best *Local
	var older []string
	for _, e := range entries {
		code, ok := strings.CutPrefix(e.Name(), platform+"-")
		n, err := strconv.ParseInt(code, 10, 64)
		if !ok || err != nil || n <= 0 || !e.IsDir() {
			continue
		}
		b, err := read(filepath.Join(dir, e.Name()), TakenAPK, TakenMeta, platform, true)
		if err != nil || b.VersionCode != n {
			continue
		}
		if best == nil || b.VersionCode > best.VersionCode {
			if best != nil {
				older = append(older, filepath.Dir(best.APK))
			}
			best = b
		} else {
			older = append(older, filepath.Dir(b.APK))
		}
	}
	if best == nil {
		return nil, older, ErrNone
	}
	return best, older, nil
}

// Served is the build handed to devices: the newer of the carried one and the taken one.
func Served(carriedDir, takenDir, platform string) (*Local, error) {
	c, cerr := Carried(carriedDir, platform)
	t, _, terr := Taken(takenDir, platform)
	switch {
	case cerr != nil && terr != nil:
		return nil, ErrNone
	case terr != nil:
		return c, nil
	case cerr != nil || t.VersionCode > c.VersionCode:
		return t, nil
	}
	return c, nil
}

// WriteMeta writes a taken build's metadata, in the format Carried reads.
func WriteMeta(path string, code int64, name string) error {
	b, err := json.Marshal(map[string]any{"elements": []map[string]any{{"versionCode": code, "versionName": name}}})
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o640)
}

// TakenAPK and TakenMeta are the files' names in a taken build's folder.
const (
	TakenAPK  = "app.apk"
	TakenMeta = "app.json"
)

func read(dir, apk, metaFile, platform string, taken bool) (*Local, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, ErrNone
	}
	defer root.Close()
	st, err := root.Stat(apk)
	if err != nil || !st.Mode().IsRegular() {
		return nil, ErrNone
	}
	raw, err := root.ReadFile(metaFile)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, ErrNone
		}
		return nil, err
	}
	var m meta
	if err := json.Unmarshal(raw, &m); err != nil || len(m.Elements) == 0 || m.Elements[0].VersionCode <= 0 {
		return nil, ErrNone
	}
	return &Local{Platform: platform, VersionCode: m.Elements[0].VersionCode, VersionName: m.Elements[0].VersionName,
		APK: filepath.Join(dir, apk), Size: st.Size(), ModTime: st.ModTime(), Taken: taken}, nil
}
