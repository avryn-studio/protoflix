//go:build windows

package winapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Shares reads the shares of the installation.
func Shares(l Layout) ([]Share, error) {
	b, err := os.ReadFile(l.SharesFile())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Share
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, fmt.Errorf("%s: %w", l.SharesFile(), err)
	}
	return out, nil
}

// AddShare keeps a share, in the place of the one at the same address.
func AddShare(l Layout, path, user, password string) error {
	sealed, err := seal([]byte(password))
	if err != nil {
		return err
	}
	all, err := Shares(l)
	if err != nil {
		return err
	}
	all = slices.DeleteFunc(all, func(s Share) bool { return samePath(s.Path, path) })
	return writeShares(l, append(all, Share{Path: path, User: user, Sealed: sealed}))
}

// RemoveShare forgets a share, and says whether it was there.
func RemoveShare(l Layout, path string) (bool, error) {
	all, err := Shares(l)
	if err != nil {
		return false, err
	}
	n := len(all)
	all = slices.DeleteFunc(all, func(s Share) bool { return samePath(s.Path, path) })
	if len(all) == n {
		return false, nil
	}
	return true, writeShares(l, all)
}

func writeShares(l Layout, all []Share) error {
	b, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return err
	}
	return replaceFile(l.SharesFile(), string(b), ownedByAdmins+EnvRights(ServiceSID(Service)))
}

// replaceFile writes a file whole, with its rights.
func replaceFile(path, text, sddl string) error {
	tmp := path + ".tmp"
	if err := os.Remove(tmp); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := writeNew(tmp, text, sddl); err != nil {
		return err
	}
	return rename(tmp, path)
}

// seal and unseal use the machine's key, as the administrator who gives the
// password and the service that uses it are two accounts. The rights of the
// file keep the others out.
func seal(b []byte) ([]byte, error) {
	var out windows.DataBlob
	if err := windows.CryptProtectData(blob(b), nil, nil, 0, nil, windows.CRYPTPROTECT_LOCAL_MACHINE|windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, fmt.Errorf("seal the password: %w", err)
	}
	return take(out), nil
}

func unseal(b []byte) ([]byte, error) {
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(blob(b), nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, fmt.Errorf("the password was sealed by another machine, add the share again: %w", err)
	}
	return take(out), nil
}

func blob(b []byte) *windows.DataBlob {
	if len(b) == 0 {
		b = make([]byte, 1)[:0]
	}
	return &windows.DataBlob{Size: uint32(len(b)), Data: unsafe.SliceData(b)}
}

func take(b windows.DataBlob) []byte {
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(b.Data)))
	return append([]byte{}, unsafe.Slice(b.Data, b.Size)...)
}

var (
	mpr                  = windows.NewLazySystemDLL("mpr.dll")
	wNetAddConnection2   = mpr.NewProc("WNetAddConnection2W")
	wNetCancelConnection = mpr.NewProc("WNetCancelConnection2W")
)

type netResource struct {
	scope, kind, display, usage uint32
	local, remote, comment      *uint16
	provider                    *uint16
}

const (
	resourceDisk     = 1
	connectTemporary = 4
)

func connect(path, user, password string) error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	u, err := windows.UTF16PtrFromString(user)
	if err != nil {
		return err
	}
	w, err := windows.UTF16PtrFromString(password)
	if err != nil {
		return err
	}
	r := netResource{kind: resourceDisk, remote: p}
	if n, _, _ := wNetAddConnection2.Call(uintptr(unsafe.Pointer(&r)), uintptr(unsafe.Pointer(w)), uintptr(unsafe.Pointer(u)), connectTemporary); n != 0 {
		return windows.Errno(n)
	}
	return nil
}

// ErrNotTried: this session already talks to that machine under another name,
// and Windows allows one.
var ErrNotTried = errors.New("another account is already connected to this machine")

// TryShare opens a share in this session, then lets it go: a wrong password is
// said to the person who types it, and not in a log.
func TryShare(path, user, password string) error {
	err := connect(path, user, password)
	if errors.Is(err, windows.ERROR_SESSION_CREDENTIAL_CONFLICT) {
		return ErrNotTried
	}
	if err != nil {
		return err
	}
	_, err = os.ReadDir(path)
	if p, perr := windows.UTF16PtrFromString(path); perr == nil {
		_, _, _ = wNetCancelConnection.Call(uintptr(unsafe.Pointer(p)), 0, 0)
	}
	return err
}

const sharesEvery = 30 * time.Second

// KeepShares opens the shares for this process's session, the service's, and
// opens again those that are lost, until ctx ends. The file is read each time:
// a share added is there within half a minute. first is closed after the first
// round.
func KeepShares(ctx context.Context, l Layout, say func(path string, err error), first chan<- struct{}) {
	last := map[string]string{}
	for {
		all, err := Shares(l)
		if err != nil {
			all = nil
			if last[""] != err.Error() {
				last[""] = err.Error()
				say(l.SharesFile(), err)
			}
		}
		for _, s := range all {
			err := open(s)
			now := "open"
			if err != nil {
				now = err.Error()
			}
			if last[s.Path] != now { // said when it changes
				last[s.Path] = now
				say(s.Path, err)
			}
		}
		if first != nil {
			close(first)
			first = nil
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(sharesEvery):
		}
	}
}

func open(s Share) error {
	if _, err := os.Stat(s.Path + `\`); err == nil {
		return nil
	}
	password, err := unseal(s.Sealed)
	if err != nil {
		return err
	}
	return connect(s.Path, s.User, string(password))
}
