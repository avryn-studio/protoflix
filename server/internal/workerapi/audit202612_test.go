package workerapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"testing"

	"protoflix/server/internal/jobs"
	"protoflix/server/internal/platform/id"
)

// A worker that loses its job while its file is still arriving leaves nothing behind: the file of the
// worker that has the job now is never written into (audit 2026-12).
func TestAnUploadThatOutlivesItsJobIsDropped(t *testing.T) {
	b := newBench(t, func(_ context.Context, p json.RawMessage, _ []string) (json.RawMessage, bool) { return p, true })
	_, token := b.enroll(t, "a")
	c := b.client(t, token)
	if _, err := c.Hello(t.Context()); err != nil {
		t.Fatal(err)
	}
	j := b.enqueue(t, "convert", `{}`)
	if got, err := c.Claim(t.Context(), jobs.WorkerInfo{}, []string{"convert"}, 1); err != nil || len(got) != 1 {
		t.Fatal(got, err)
	}
	r, w := io.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- c.do(t.Context(), "PUT", "/internal/v1/jobs/"+id.Encode(id.Job, j)+"/output", r, 1000, nil)
	}()
	if _, err := w.Write(make([]byte, 500)); err != nil {
		t.Fatal(err)
	}
	if err := c.Fail(t.Context(), jobs.WorkerInfo{}, j, jobs.JobError{Code: "conversion_failed"}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(make([]byte, 500)); err != nil {
		t.Fatal(err)
	}
	w.Close()
	if err := <-done; !errors.Is(err, jobs.ErrLeaseLost) {
		t.Errorf("the late file was taken: %v", err)
	}
	if left, _ := os.ReadDir(b.dir); len(left) != 0 {
		t.Errorf("left behind: %v", left[0].Name())
	}
}
