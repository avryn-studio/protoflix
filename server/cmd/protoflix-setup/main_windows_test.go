package main

import (
	"errors"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestDecide(t *testing.T) {
	for _, c := range []struct {
		have, want string
		what       action
		refused    bool
	}{
		{"", "1.5.0", fresh, false},
		{"1.5.0", "1.5.0", repair, false},
		{"1.4.2", "1.5.0", upgrade, false},
		{"1.6.0", "1.5.0", 0, true},
		{"1.5.0", "1.5.0-rc.1", 0, true},
	} {
		got, err := decide(c.have, c.want)
		var r refused
		if errors.As(err, &r) != c.refused || got != c.what {
			t.Errorf("%q to %q: %v, %v", c.have, c.want, got, err)
		}
	}
}

func TestParse(t *testing.T) {
	if o, err := parse([]string{"uninstall", "/QUIET", "/purge"}); err != nil || !o.uninstall || !o.quiet || !o.purge {
		t.Errorf("%+v %v", o, err)
	}
	if o, err := parse([]string{"restart"}); err != nil || o.service != "restart" || o.uninstall || o.folders {
		t.Errorf("%+v %v", o, err)
	}
	for _, bad := range [][]string{{"/purge"}, {"/s"}} {
		if _, err := parse(bad); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}

// A window left open at its last page held back the next one.
func TestAnOpenWindowGivesItsPlace(t *testing.T) {
	was := lockName
	defer func() { lockName = was }()
	lockName = `Local\ProtoFlixSetupTest`
	h, err := windows.CreateMutex(nil, false, utf16(lockName))
	if err != nil {
		t.Fatal(err)
	}
	var r refused
	for _, replace := range []bool{false, true} {
		if err := alone(replace); !errors.As(err, &r) {
			t.Errorf("replace %v: a setup at work was not respected: %v", replace, err)
		}
	}
	go func() {
		time.Sleep(200 * time.Millisecond) // the window closed
		_ = windows.CloseHandle(h)
	}()
	if err := alone(true); err != nil {
		t.Errorf("the place given was not taken: %v", err)
	}
}
