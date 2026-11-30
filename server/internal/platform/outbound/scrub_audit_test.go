package outbound

import (
	"errors"
	"net/url"
	"strings"
	"testing"
)

// A debrid link carries its token in the path, with the file's name: neither reaches the logs
// (audit V1, 7.3). The error stays the same error.
func TestErrorsLoseThePathAndTheQuery(t *testing.T) {
	u, _ := url.Parse("https://dl.example.net/d/ABCDEF123456/Le%20Secret.mkv?key=s3cret")
	cause := errors.New(`Get "https://dl.example.net/d/ABCDEF123456/Le%20Secret.mkv?key=s3cret": connection refused`)
	got := scrub(cause, u)
	for _, leak := range []string{"ABCDEF123456", "Secret", "s3cret"} {
		if strings.Contains(got.Error(), leak) {
			t.Fatalf("%q left in %q", leak, got)
		}
	}
	if !strings.Contains(got.Error(), "dl.example.net") || !errors.Is(got, cause) {
		t.Fatalf("scrubbed too much, or lost its cause: %q", got)
	}
}
