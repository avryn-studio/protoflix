//go:build windows

package winapp

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"

	"golang.org/x/sys/windows"
)

// Why a folder is not opened to the server.
var (
	// ErrShare: on another machine, where this PC's rights mean nothing (AddShare).
	ErrShare = errors.New("this folder is on another machine")
	// ErrTooWide: it holds Windows, the programs or a whole account.
	ErrTooWide = errors.New("this folder holds more than films")
)

// MediaFolders reads the folders opened to the server.
func MediaFolders(l Layout) ([]MediaFolder, error) {
	b, err := os.ReadFile(l.MediaFile())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []MediaFolder
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, fmt.Errorf("%s: %w", l.MediaFile(), err)
	}
	return out, nil
}

// OpenFolder lets the server read a folder and all it holds, and write there if asked.
// Nothing else about its rights changes.
func OpenFolder(l Layout, path string, write bool) error {
	path = filepath.Clean(path)
	if err := openable(path); err != nil {
		return err
	}
	if err := setRights(path, mask(write), windows.SET_ACCESS); err != nil {
		return err
	}
	return keepMedia(l, path, &MediaFolder{path, write})
}

func mask(write bool) windows.ACCESS_MASK {
	m := windows.ACCESS_MASK(windows.FILE_GENERIC_READ | windows.FILE_GENERIC_EXECUTE)
	if write {
		m |= windows.FILE_GENERIC_WRITE | windows.DELETE
	}
	return m
}

// CloseFolder takes back what OpenFolder gave. A folder that is gone is forgotten.
func CloseFolder(l Layout, path string) error {
	if err := setRights(path, 0, windows.REVOKE_ACCESS); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return keepMedia(l, path, nil)
}

func keepMedia(l Layout, path string, now *MediaFolder) error {
	all, err := MediaFolders(l)
	if err != nil {
		return err
	}
	all = slices.DeleteFunc(all, func(p MediaFolder) bool { return samePath(p.Path, path) })
	if now != nil {
		all = append(all, *now)
	}
	b, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return err
	}
	return replaceFile(l.MediaFile(), string(b), ownedByAdmins+EnvRights(ServiceSID(Service)))
}

func openable(path string) error {
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !st.IsDir() || !filepath.IsAbs(path) {
		return fmt.Errorf("%s: %w", path, windows.ERROR_DIRECTORY)
	}
	root, err := windows.UTF16PtrFromString(filepath.VolumeName(path) + `\`)
	if err != nil {
		return err
	}
	if len(filepath.VolumeName(path)) != 2 || windows.GetDriveType(root) == windows.DRIVE_REMOTE {
		return ErrShare
	}
	for _, f := range []*windows.KNOWNFOLDERID{windows.FOLDERID_Windows, windows.FOLDERID_ProgramFiles, windows.FOLDERID_ProgramFilesX86,
		windows.FOLDERID_ProgramData, windows.FOLDERID_Profile, windows.FOLDERID_UserProfiles, windows.FOLDERID_Public} {
		dir, err := windows.KnownFolderPath(f, 0)
		if err != nil || dir == "" {
			continue
		}
		inside := f != windows.FOLDERID_Profile && f != windows.FOLDERID_UserProfiles && f != windows.FOLDERID_Public
		if under(dir, path) || inside && under(path, dir) {
			return ErrTooWide
		}
	}
	return nil
}

// setRights changes the server's own entry in the folder's list. Windows passes
// it on to what the folder holds, which takes a while for many files. A disk
// that keeps no rights (exFAT) is open to every account already.
func setRights(path string, rights windows.ACCESS_MASK, mode windows.ACCESS_MODE) error {
	root, err := windows.UTF16PtrFromString(filepath.VolumeName(path) + `\`)
	if err != nil {
		return err
	}
	var flags uint32
	if err := windows.GetVolumeInformation(root, nil, 0, nil, nil, &flags, nil, 0); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if flags&windows.FILE_PERSISTENT_ACLS == 0 {
		return nil
	}
	sid, err := windows.StringToSid(ServiceSID(Service))
	if err != nil {
		return err
	}
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return fmt.Errorf("rights of %s: %w", path, err)
	}
	old, _, err := sd.DACL()
	if err != nil {
		return fmt.Errorf("rights of %s: %w", path, err)
	}
	acl, err := windows.ACLFromEntries([]windows.EXPLICIT_ACCESS{{AccessPermissions: rights, AccessMode: mode,
		Inheritance: windows.SUB_CONTAINERS_AND_OBJECTS_INHERIT,
		Trustee:     windows.TRUSTEE{TrusteeForm: windows.TRUSTEE_IS_SID, TrusteeValue: windows.TrusteeValueFromSID(sid)}}}, old)
	if err != nil {
		return err
	}
	if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
		return fmt.Errorf("rights of %s: %w", path, err)
	}
	runtime.KeepAlive(sd)
	runtime.KeepAlive(sid)
	return nil
}

// Running says whether a service runs.
func Running(name string) bool {
	ok, err := Exists(name)
	return err == nil && ok && !Stopped(name)
}

// under says whether path is dir or in it.
func under(path, dir string) bool {
	for p := filepath.Clean(path); ; {
		if samePath(p, dir) {
			return true
		}
		up := filepath.Dir(p)
		if up == p {
			return false
		}
		p = up
	}
}
