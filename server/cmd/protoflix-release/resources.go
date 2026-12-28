package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"unicode/utf16"

	"protoflix/server/internal/platform/brandart"
)

// windowsManifest gives the programs today's controls, sharp on dense screens.
const windowsManifest = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
<assemblyIdentity type="win32" name="AVRYN.ProtoFlix" version="1.0.0.0" processorArchitecture="amd64"/>
<dependency><dependentAssembly><assemblyIdentity type="win32" name="Microsoft.Windows.Common-Controls" version="6.0.0.0" processorArchitecture="amd64" publicKeyToken="6595b64144ccf1df" language="*"/></dependentAssembly></dependency>
<trustInfo xmlns="urn:schemas-microsoft-com:asm.v3"><security><requestedPrivileges><requestedExecutionLevel level="asInvoker" uiAccess="false"/></requestedPrivileges></security></trustInfo>
<compatibility xmlns="urn:schemas-microsoft-com:compatibility.v1"><application><supportedOS Id="{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}"/></application></compatibility>
<application xmlns="urn:schemas-microsoft-com:asm.v3"><windowsSettings>
<dpiAware xmlns="http://schemas.microsoft.com/SMI/2005/WindowsSettings">true</dpiAware>
<dpiAwareness xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">PerMonitorV2</dpiAwareness>
<longPathAware xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">true</longPathAware>
</windowsSettings></application>
</assembly>
`

// windowsResources writes what Windows shows of a program (its icon, its name,
// its version) as an object the Go linker takes from the folder of the command.
func windowsResources(args []string, _ io.Writer) error {
	fs := flag.NewFlagSet("windows-resources", flag.ContinueOnError)
	version := fs.String("version", "", "version of the release")
	about := fs.String("about", "ProtoFlix", "what the program is, shown by Windows")
	out := fs.String("o", "", "output, named *_windows_amd64.syso")
	icon := fs.String("icon", "", "write the .ico file here as well")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *version == "" || *out == "" {
		return fmt.Errorf("windows-resources: -version and -o are required")
	}
	if *icon != "" {
		if err := os.WriteFile(*icon, brandart.Icon(), 0o644); err != nil {
			return err
		}
	}
	return os.WriteFile(*out, resourceObject(*version, *about), 0o644)
}

type resource struct {
	kind, id uint32
	data     []byte
}

func resourceObject(version, about string) []byte {
	const icon, group, info, manifest = 3, 14, 16, 24
	sizes, pngs := brandart.IconImages()
	var all []resource
	dir := binary.LittleEndian.AppendUint16([]byte{0, 0, 1, 0}, uint16(len(sizes)))
	for i, n := range sizes {
		id := uint32(i + 1)
		all = append(all, resource{icon, id, pngs[i]})
		dir = binary.LittleEndian.AppendUint16(append(dir, brandart.IconEntry(n, len(pngs[i]))...), uint16(id))
	}
	all = append(all, resource{group, 1, dir}, resource{info, 1, versionInfo(version, about)}, resource{manifest, 1, []byte(windowsManifest)})
	return coff(all)
}

// coff lays the resources out in the three levels Windows expects (kind, number,
// language), as the only section of an object file.
func coff(all []resource) []byte {
	le := binary.LittleEndian
	var kinds []uint32
	count := map[uint32]int{}
	for _, r := range all { // already in order
		if count[r.kind]++; count[r.kind] == 1 {
			kinds = append(kinds, r.kind)
		}
	}
	table := func(b []byte, n int) []byte { return le.AppendUint16(append(b, make([]byte, 14)...), uint16(n)) }
	entry := func(b []byte, id, at uint32) []byte { return le.AppendUint32(le.AppendUint32(b, id), at) }
	const sub, neutral = 1 << 31, 0x0409
	// Offsets of the four parts: numbers, languages, descriptions, contents.
	numbers := 16 + 8*len(kinds)
	languages := numbers + 16*len(kinds) + 8*len(all)
	descriptions := languages + 24*len(all)
	contents := descriptions + 16*len(all)

	sec := table(nil, len(kinds))
	at := numbers
	for _, k := range kinds {
		sec = entry(sec, k, uint32(at)|sub)
		at += 16 + 8*count[k]
	}
	i := 0
	for _, k := range kinds {
		sec = table(sec, count[k])
		for range count[k] {
			sec = entry(sec, all[i].id, uint32(languages+24*i)|sub)
			i++
		}
	}
	for i := range all {
		sec = entry(table(sec, 1), neutral, uint32(descriptions+16*i))
	}
	var data, moved []byte
	for i, r := range all {
		sec = le.AppendUint32(sec, uint32(contents+len(data)))
		sec = le.AppendUint32(sec, uint32(len(r.data)))
		sec = append(sec, make([]byte, 8)...)
		data = append(data, r.data...)
		data = append(data, make([]byte, -len(r.data)&7)...)
		// The address is known at the link: ADDR32NB on the section's symbol.
		moved = le.AppendUint16(le.AppendUint32(le.AppendUint32(moved, uint32(descriptions+16*i)), 0), 3)
	}
	sec = append(sec, data...)

	const head = 20 + 40
	out := le.AppendUint16(nil, 0x8664)
	out = le.AppendUint16(out, 1)
	out = le.AppendUint32(out, 0)
	out = le.AppendUint32(out, uint32(head+len(sec)+len(moved)))
	out = le.AppendUint32(out, 1)
	out = append(out, 0, 0, 0, 0)
	out = append(out, ".rsrc\x00\x00\x00"...)
	for _, v := range []uint32{0, 0, uint32(len(sec)), head, uint32(head + len(sec)), 0} {
		out = le.AppendUint32(out, v)
	}
	out = le.AppendUint16(out, uint16(len(all)))
	out = le.AppendUint16(out, 0)
	out = le.AppendUint32(out, 0x40000040) // data, read only
	out = append(append(out, sec...), moved...)
	out = append(out, ".rsrc\x00\x00\x00"...)
	out = le.AppendUint32(out, 0)
	out = append(out, 1, 0, 0, 0, 3, 0) // section 1, static
	return le.AppendUint32(out, 4)      // no long names
}

// versionInfo is what the properties of a file and the task manager show.
func versionInfo(version, about string) []byte {
	le := binary.LittleEndian
	wide := func(s string) []byte {
		var b []byte
		for _, u := range append(utf16.Encode([]rune(s)), 0) {
			b = le.AppendUint16(b, u)
		}
		return b
	}
	pad := func(b []byte) []byte { return append(b, make([]byte, -len(b)&3)...) }
	node := func(name string, text bool, value []byte, children ...[]byte) []byte {
		size, kind := len(value), uint16(0)
		if text {
			size, kind = size/2, 1
		}
		b := le.AppendUint16([]byte{0, 0}, uint16(size))
		b = pad(append(le.AppendUint16(b, kind), wide(name)...))
		b = append(b, value...)
		for _, c := range children {
			b = append(pad(b), c...)
		}
		le.PutUint16(b, uint16(len(b)))
		return b
	}
	var n [4]uint32
	number, _, _ := strings.Cut(version, "-")
	for i, p := range strings.SplitN(number, ".", 4) {
		v, _ := strconv.ParseUint(p, 10, 16)
		n[i] = uint32(v)
	}
	var fixed []byte
	high, low := n[0]<<16|n[1], n[2]<<16|n[3]
	for _, v := range []uint32{0xFEEF04BD, 1 << 16, high, low, high, low, 0x3f, 0, 0x40004, 1, 0, 0, 0} {
		fixed = le.AppendUint32(fixed, v)
	}
	var texts [][]byte
	for _, kv := range [][2]string{{"CompanyName", "AVRYN"}, {"FileDescription", about}, {"FileVersion", version},
		{"LegalCopyright", "AVRYN, AGPL-3.0"}, {"ProductName", "ProtoFlix"}, {"ProductVersion", version}} {
		texts = append(texts, node(kv[0], true, wide(kv[1])))
	}
	return node("VS_VERSION_INFO", false, fixed,
		node("StringFileInfo", true, nil, node("040904b0", true, nil, texts...)),
		node("VarFileInfo", true, nil, node("Translation", false, bytes.Clone([]byte{0x09, 0x04, 0xb0, 0x04}))))
}
