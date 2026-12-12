package review

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime/debug"
	"strings"
	"time"

	"protoflix/server/internal/blueprint"
)

// The trials of a review run a graph that nobody has vouched for yet. The
// engine budgets it, but the review runs where it should never fall: in the
// submission service and on the machine that signs. So, when Isolate is set,
// each trial runs in a child process of the same program, its memory capped and
// its time bounded; if the child dies, the trial says so and blocks.

// ChildArg is the hidden command a program answers to run one trial.
const ChildArg = "__review-trial"

// Isolate runs each trial in a child process. The programs that review modules
// they did not write set it (pfrepo, pfsubmit, the server); tests leave it off.
var Isolate bool

// childLimit is what a trial's child may write to, and its time.
const (
	childMemoryMiB = 512
	childTime      = 20 * time.Second
	maxChildInput  = 4 << 20
	maxChildOutput = 1 << 20
)

type childIn struct {
	ID       string          `json:"id"`
	Graph    json.RawMessage `json:"graph"`
	Env      blueprint.Env   `json:"env"`
	Settings map[string]any  `json:"settings"`
	Surface  string          `json:"surface"`
}

type childOut struct {
	Line     TrialLine `json:"line"`
	Findings []Finding `json:"findings"`
}

// Child runs a trial when the program was started for one: call it first in
// main, and exit with the code it gives.
func Child(args []string) (int, bool) {
	if len(args) < 2 || args[1] != ChildArg {
		return 0, false
	}
	return runChild(os.Stdin, os.Stdout), true
}

func runChild(in io.Reader, out io.Writer) int {
	capMemory(childMemoryMiB + raceMiB)
	debug.SetMemoryLimit((childMemoryMiB - 128) << 20)
	var c childIn
	if err := json.NewDecoder(io.LimitReader(in, maxChildInput)).Decode(&c); err != nil {
		fmt.Fprintln(os.Stderr, "review trial:", err)
		return 2
	}
	g, err := blueprint.ParseBytes(c.Graph)
	if err != nil {
		fmt.Fprintln(os.Stderr, "review trial:", err)
		return 2
	}
	prog, err := blueprint.Check(g, c.Env)
	if err != nil {
		fmt.Fprintln(os.Stderr, "review trial:", err)
		return 2
	}
	var res childOut
	add := func(rule, level, format string, a ...any) {
		res.Findings = append(res.Findings, Finding{Rule: rule, Level: level, Message: fmt.Sprintf(format, a...)})
	}
	ctx, cancel := context.WithTimeout(context.Background(), childTime)
	defer cancel()
	res.Line = trialOf(ctx, c.ID, c.Settings, prog, c.Surface, add)
	if err := json.NewEncoder(out).Encode(res); err != nil {
		return 2
	}
	return 0
}

// trialInChild runs one trial in a child of this program.
func trialInChild(ctx context.Context, c childIn, add func(rule, level, format string, a ...any)) TrialLine {
	line := TrialLine{Surface: c.Surface}
	fail := func(why string) TrialLine {
		line.Error = why
		add("trial", Block, "surface %s: the trial went over its memory or its time (%s)", c.Surface, why)
		return line
	}
	exe, err := os.Executable()
	if err != nil {
		return fail(err.Error())
	}
	in, err := json.Marshal(c)
	if err != nil {
		return fail(err.Error())
	}
	ctx, cancel := context.WithTimeout(ctx, childTime+5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, ChildArg)
	cmd.Stdin = bytes.NewReader(in)
	var out, errOut limitedBuffer
	out.max, errOut.max = maxChildOutput, 64<<10
	cmd.Stdout, cmd.Stderr = &out, &errOut
	// Nothing of the parent's environment but where temporary files go.
	cmd.Env = []string{}
	for _, k := range []string{"TMPDIR", "TEMP", "TMP", "SYSTEMROOT"} {
		if v, ok := os.LookupEnv(k); ok {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}
	if err := cmd.Run(); err != nil {
		return fail(childFailure(err, errOut.Bytes()))
	}
	var res childOut
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		return fail("no answer from the trial")
	}
	for _, f := range res.Findings {
		add(f.Rule, f.Level, "%s", f.Message)
	}
	return res.Line
}

// childFailure says how a child ended and, when it left one, the first line it
// wrote on its errors: "exit status 2" alone told neither memory nor threads
// apart (public CI, 2026-12-12). Only our code and Go's runtime write there.
func childFailure(err error, stderr []byte) string {
	for line := range strings.Lines(string(stderr)) {
		if line = strings.TrimSpace(strings.ToValidUTF8(line, "?")); line != "" {
			if r := []rune(line); len(r) > 200 {
				line = string(r[:200]) + "…"
			}
			return err.Error() + ": " + line
		}
	}
	return err.Error()
}

// limitedBuffer keeps at most max bytes of what is written to it.
type limitedBuffer struct {
	bytes.Buffer
	max int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if room := b.max - b.Len(); room > 0 {
		if len(p) > room {
			b.Buffer.Write(p[:room])
		} else {
			b.Buffer.Write(p)
		}
	}
	return len(p), nil
}
