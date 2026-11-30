package review

import (
	"context"
	"os"
	"testing"
)

// The test binary answers a trial's child too, as pfrepo and pfsubmit do.
func TestMain(m *testing.M) {
	if code, ok := Child(os.Args); ok {
		os.Exit(code)
	}
	os.Exit(m.Run())
}

// Run in a child process, the trials give what they give in this one.
func TestTrialsInAChildProcess(t *testing.T) {
	Isolate = true
	defer func() { Isolate = false }()
	r, err := File(context.Background(), pack(t, copyExample(t, "exemple-surfaces", "x.demo", nil)), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !r.Passed || len(r.Sheet.Trials) == 0 {
		t.Fatalf("%+v", r.Findings)
	}
	for _, tr := range r.Sheet.Trials {
		if !tr.Shown || tr.Steps == 0 {
			t.Errorf("surface %s in the child: %+v", tr.Surface, tr)
		}
	}
}
