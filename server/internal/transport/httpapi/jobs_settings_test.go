package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"
)

// The administrator chooses how long failures are kept (V2, administration).
func TestJobSettingsRoutes(t *testing.T) {
	e := newJobsEnv(t)
	admin, adult, _, _ := e.tokens()
	read := func(w interface{ Bytes() []byte }) map[string]int {
		t.Helper()
		var m map[string]int
		if err := json.Unmarshal(w.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	expect(t, e.do(req{method: "GET", path: "/api/v1/admin/jobs/settings", header: adult}), http.StatusForbidden, "forbidden")
	expect(t, e.do(req{method: "PUT", path: "/api/v1/admin/jobs/settings", header: adult, body: `{"keep_failed_days":7}`}), http.StatusForbidden, "forbidden")
	w := e.do(req{method: "GET", path: "/api/v1/admin/jobs/settings", header: admin})
	expect(t, w, http.StatusOK, "")
	if m := read(w.Body); m["keep_failed_days"] != 30 || m["default_keep_failed_days"] != 30 {
		t.Fatalf("default: %v", m)
	}
	for _, bad := range []string{`{"keep_failed_days":0}`, `{"keep_failed_days":366}`, `{}`} {
		w = e.do(req{method: "PUT", path: "/api/v1/admin/jobs/settings", header: admin, body: bad})
		expect(t, w, http.StatusUnprocessableEntity, "validation_failed")
		var pb struct {
			ErrorCodes map[string]string `json:"error_codes"`
		}
		if json.Unmarshal(w.Body.Bytes(), &pb); pb.ErrorCodes["keep_failed_days"] != "keep_failed_days_out_of_range" {
			t.Errorf("%s: %s", bad, w.Body)
		}
	}
	w = e.do(req{method: "PUT", path: "/api/v1/admin/jobs/settings", header: admin, body: `{"keep_failed_days":7}`})
	expect(t, w, http.StatusOK, "")
	w = e.do(req{method: "GET", path: "/api/v1/admin/jobs/settings", header: admin})
	if m := read(w.Body); m["keep_failed_days"] != 7 {
		t.Fatalf("kept: %v", m)
	}
}
