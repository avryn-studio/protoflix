package review

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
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

// A child that fails says why in the finding, not only how it ended.
func TestAFailedChildSaysWhy(t *testing.T) {
	var findings []Finding
	line := trialInChild(context.Background(), childIn{ID: "x.demo", Graph: json.RawMessage(`"not a graph"`), Surface: "row"},
		func(rule, level, _ string, a ...any) {
			findings = append(findings, Finding{Rule: rule, Level: level})
		})
	if !strings.Contains(line.Error, "exit status 2: review trial: ") || len(findings) != 1 || findings[0].Level != Block {
		t.Errorf("%q %+v", line.Error, findings)
	}

	end := errors.New("exit status 2")
	for stderr, want := range map[string]string{
		"": "exit status 2",
		"\n \nruntime/cgo: pthread_create failed: Resource temporarily unavailable\nSIGABRT: abort\n": "exit status 2: runtime/cgo: pthread_create failed: Resource temporarily unavailable",
		strings.Repeat("é", 300): "exit status 2: " + strings.Repeat("é", 200) + "…",
	} {
		if got := childFailure(end, []byte(stderr)); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
