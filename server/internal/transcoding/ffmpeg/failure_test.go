package ffmpeg

import (
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"testing"

	"protoflix/server/internal/platform/logging"
	"protoflix/server/internal/transcoding"
)

func detail(f logging.Detailed) map[string]string {
	out := map[string]string{}
	for _, a := range f.LogDetail() {
		out[a.Key] = a.Value.String()
	}
	return out
}

func exitErr(t *testing.T) error {
	t.Helper()
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("cmd", "/c", "exit 3")
	} else {
		cmd = exec.Command("sh", "-c", "exit 3")
	}
	err := cmd.Run()
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		t.Fatalf("no exit error: %v", err)
	}
	return err
}

func TestFailureKeepsCommandAndStderrEnd(t *testing.T) {
	var st tail
	for i := 0; i < 30; i++ {
		fmt.Fprintf(&st, "line %d\n", i)
	}
	fmt.Fprint(&st, `file:C:\Films\Secret.mkv: Invalid data found when processing input`+"\n")
	cmd := exec.Command(`C:\pf\ffmpeg.exe`, "-i", `file:C:\Films\Secret.mkv`, "-c:v", "libx264", "out.m3u8")
	err := fmt.Errorf("conversion: %w", failure(exitErr(t), cmd, &st, false))

	if !errors.Is(err, transcoding.ErrUnreadable) {
		t.Fatalf("kind lost: %v", err)
	}
	if !strings.HasSuffix(err.Error(), "line 0") { // the message the server always gave
		t.Fatalf("message = %q", err.Error())
	}
	var d logging.Detailed
	if !errors.As(err, &d) {
		t.Fatal("not Detailed")
	}
	m := detail(d)
	if m["command"] != "ffmpeg -i file:<input> -c:v libx264 out.m3u8" {
		t.Fatalf("command = %q", m["command"])
	}
	if m["exit_code"] != "3" {
		t.Fatalf("exit_code = %q", m["exit_code"])
	}
	if strings.Contains(m["stderr"], "Secret") || !strings.Contains(m["stderr"], "<input>: Invalid data") {
		t.Fatalf("stderr = %q", m["stderr"])
	}
	if strings.Contains(m["stderr"], "line 5\n") || len(strings.Split(m["stderr"], "\n")) != 20 {
		t.Fatalf("stderr not cut to its end: %q", m["stderr"])
	}
}

func TestFailureOfAProcessThatDidNotRun(t *testing.T) {
	var st tail
	err := failure(errors.New("signal: killed"), exec.Command("ffmpeg", "-i", "fd:"), &st, false)
	if !errors.Is(err, transcoding.ErrFailed) || err.Error() != transcoding.ErrFailed.Error()+": signal: killed" {
		t.Fatalf("err = %v", err)
	}
	if m := detail(err.(*Failure)); m["exit"] != "signal: killed" || m["command"] != "ffmpeg -i fd:" {
		t.Fatalf("detail = %v", m)
	}
}
