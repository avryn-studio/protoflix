package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"

	"protoflix/server/internal/platform/winapp"
)

var (
	classShellLink = windows.GUID{Data1: 0x00021401, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iShellLink     = windows.GUID{Data1: 0x000214F9, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iPersistFile   = windows.GUID{Data1: 0x0000010B, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
)

// shortcut is one of those this program makes, for every account.
type shortcut struct{ path, program, args, about string }

func shortcuts() ([]shortcut, error) {
	menu, err := windows.KnownFolderPath(windows.FOLDERID_CommonPrograms, 0)
	if err != nil {
		return nil, err
	}
	desk, err := windows.KnownFolderPath(windows.FOLDERID_PublicDesktop, 0)
	if err != nil {
		return nil, err
	}
	about := tr("Ouvrir ProtoFlix, et démarrer son serveur s'il est arrêté", "Open ProtoFlix, and start its server if it is stopped")
	return []shortcut{
		{filepath.Join(menu, "ProtoFlix.lnk"), winapp.Tray, winapp.TrayOpen, about},
		{filepath.Join(desk, "ProtoFlix.lnk"), winapp.Tray, winapp.TrayOpen, about},
		{filepath.Join(menu, tr("ProtoFlix - Dossiers et NAS.lnk", "ProtoFlix - Folders and NAS.lnk")), winapp.Admin, winapp.SetupFolders,
			tr("Ouvrir à ProtoFlix un dossier de films ou un NAS", "Open a folder of films or a NAS to ProtoFlix")},
	}, nil
}

// makeShortcuts puts ProtoFlix on the desktop and in the Start menu, with its page
// of folders.
func makeShortcuts(l winapp.Layout) error {
	list, err := shortcuts()
	for _, s := range list {
		err = errors.Join(err, writeShortcut(s.path, filepath.Join(l.Programs, s.program), s.args, filepath.Join(l.Programs, winapp.Icon), s.about))
	}
	return err
}

func removeShortcuts() error {
	list, err := shortcuts()
	for _, s := range list {
		if rerr := os.Remove(s.path); rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
			err = errors.Join(err, rerr)
		}
	}
	return err
}

func writeShortcut(path, program, args, iconFile, about string) error {
	const (
		inProcess                                                  = 1
		release                                                    = 2
		setDescription, setArguments, setIcon, setPath, saveToFile = 7, 11, 17, 20, 6
	)
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err == nil {
		defer windows.CoUninitialize()
	}
	var link, file unsafe.Pointer
	if hr, _, _ := coCreate.Call(uintptr(unsafe.Pointer(&classShellLink)), 0, inProcess, uintptr(unsafe.Pointer(&iShellLink)), uintptr(unsafe.Pointer(&link))); hr != 0 {
		return fmt.Errorf("shortcut: 0x%x", uint32(hr))
	}
	defer method(link, release)
	for _, hr := range []uintptr{
		method(link, setPath, uintptr(unsafe.Pointer(utf16(program)))),
		method(link, setArguments, uintptr(unsafe.Pointer(utf16(args)))),
		method(link, setIcon, uintptr(unsafe.Pointer(utf16(iconFile))), 0),
		method(link, setDescription, uintptr(unsafe.Pointer(utf16(about)))),
	} {
		if hr != 0 {
			return fmt.Errorf("shortcut: 0x%x", uint32(hr))
		}
	}
	if hr := method(link, 0, uintptr(unsafe.Pointer(&iPersistFile)), uintptr(unsafe.Pointer(&file))); hr != 0 {
		return fmt.Errorf("shortcut: 0x%x", uint32(hr))
	}
	defer method(file, release)
	if hr := method(file, saveToFile, uintptr(unsafe.Pointer(utf16(path))), 1); hr != 0 {
		return fmt.Errorf("shortcut %s: 0x%x", path, uint32(hr))
	}
	return nil
}
