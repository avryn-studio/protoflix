//go:build windows

package winapp

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Installed is the layout of this machine. The folders come from Windows, not
// from the environment, which whoever starts a program chooses.
func Installed() (Layout, error) {
	programs, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return Layout{}, err
	}
	data, err := windows.KnownFolderPath(windows.FOLDERID_ProgramData, 0)
	if err != nil {
		return Layout{}, err
	}
	return Layout{Programs: filepath.Join(programs, folder), Data: filepath.Join(data, folder)}, nil
}

// MakeFolders makes the folders of Data with their rights, and the settings
// file if there is none. Every account may make a folder in %ProgramData%: one
// already there that is a link, or another account's, is refused.
func MakeFolders(l Layout) error {
	sid := ServiceSID(Service)
	for _, f := range []struct{ path, rights string }{
		{l.Data, DataRights(sid)}, {l.DataDir(), ServerRights(sid)}, {l.UpdateDir(), UpdateRights()},
	} {
		if err := makeFolder(f.path, ownedByAdmins+f.rights); err != nil {
			return err
		}
	}
	return writeNew(l.EnvFile(), DefaultEnv(l), ownedByAdmins+EnvRights(sid))
}

func attributes(sddl string) (*windows.SecurityAttributes, error) {
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return nil, fmt.Errorf("rights %s: %w", sddl, err)
	}
	return &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}, nil
}

// makeFolder makes a folder with its rights from the start, or sets those of
// the one there.
func makeFolder(path, sddl string) error {
	sa, err := attributes(sddl)
	if err != nil {
		return err
	}
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	err = windows.CreateDirectory(p, sa)
	if err == nil {
		return nil
	}
	if !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		return fmt.Errorf("make %s: %w", path, err)
	}
	return secure(p, path, sa.SecurityDescriptor)
}

// secure sets the rights of a folder already there, of that folder only: what
// it holds may have been put there by the server's account, links included, and
// is not gone through.
func secure(p *uint16, path string, want *windows.SECURITY_DESCRIPTOR) error {
	h, err := windows.CreateFile(p, windows.READ_CONTROL|windows.WRITE_DAC|windows.FILE_READ_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return fmt.Errorf("open %s: %w", path, err)
	}
	defer windows.CloseHandle(h)
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return err
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 || info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
		return fmt.Errorf("%s is a link or a file: remove it first", path)
	}
	have, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	owner, _, err := have.Owner()
	if err != nil {
		return err
	}
	expected, _, err := want.Owner()
	if err != nil {
		return err
	}
	if !owner.Equals(expected) && !owner.IsWellKnown(windows.WinLocalSystemSid) && !owner.IsWellKnown(windows.WinBuiltinAdministratorsSid) {
		return fmt.Errorf("%s was made by another account (%s): check what it holds, then remove or rename it", path, owner)
	}
	if err := windows.SetKernelObjectSecurity(h, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, want); err != nil {
		return fmt.Errorf("rights of %s: %w", path, err)
	}
	return nil
}

// writeNew writes a file with its rights unless one is there.
func writeNew(path, text, sddl string) error {
	sa, err := attributes(sddl)
	if err != nil {
		return err
	}
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(p, windows.GENERIC_WRITE, 0, sa, windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	f := os.NewFile(uintptr(h), path)
	_, err = f.WriteString(text)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}
