package main

import (
	"bytes"
	"debug/pe"
	"testing"
)

func TestResourcesAreAnObjectTheLinkerTakes(t *testing.T) {
	b := resourceObject("1.5.0-essai.1", "ProtoFlix")
	f, err := pe.NewFile(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Sections) != 1 || f.Sections[0].Name != ".rsrc" || len(f.Sections[0].Relocs) != 13 {
		t.Fatalf("%+v", f.Sections)
	}
	data, err := f.Sections[0].Data()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Common-Controls", "PerMonitorV2", "1\x00.\x005\x00.\x000\x00-\x00e\x00"} {
		if !bytes.Contains(data, []byte(want)) {
			t.Errorf("%q is missing", want)
		}
	}
}
