package downloads

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/platform/id"
)

// spaceEnv opens a private space to the adult of newEnv.
func spaceEnv(t *testing.T, quota int64) (*env, string, *int64) {
	t.Helper()
	e := newEnv(t)
	dir := filepath.Join(t.TempDir(), "espace")
	used := new(int64)
	e.adult.Policy.PrivateQuotaBytes = quota
	e.adult.Policy.DownloadsAllowed = true
	e.s.SetPrivate(PrivateSpace{
		Target: func(ctx context.Context, p identity.Principal) (id.ID, error) {
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return id.Nil, err
			}
			l, _, err := e.libs.EnsurePrivate(ctx, p.AccountID, dir)
			return l.ID, err
		},
		Room: func(context.Context, id.ID) (int64, error) { return quota - *used, nil },
	})
	return e, dir, used
}

func (e *env) runPrivate(link string) (Download, error) {
	e.t.Helper()
	d, err := e.s.Add(e.ctx, e.adult, Request{Kind: "url", Source: link, Private: true})
	if err != nil {
		e.t.Fatal(err)
	}
	pl, _ := json.Marshal(fetchPayload{DownloadID: id.Encode(id.Download, d.ID)})
	_, herr := e.s.handleFetch(e.ctx, jobs.Lease{Payload: pl, Attempt: 1, MaxAttempts: 8}, func(float64) {})
	return e.store.rows[d.ID], herr
}

func mkvServer(t *testing.T, size int) string {
	t.Helper()
	body := bytes.Repeat([]byte{1}, size)
	return serve(t, func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "video/x-matroska")
		if r.URL.Path == "/hidden.mkv" { // no announced size
			rw.(http.Flusher).Flush()
		}
		rw.Write(body)
	})
}

func TestDownloadArrivesInTheOwnSpace(t *testing.T) {
	e, dir, _ := spaceEnv(t, 1<<20)
	d, err := e.runPrivate(mkvServer(t, 5000) + "/Mes Vacances.mkv")
	if err != nil || d.State != Completed {
		t.Fatalf("%+v %v", d, err)
	}
	st, err := os.Stat(filepath.Join(dir, d.ImportedAs))
	if err != nil || st.Size() != 5000 {
		t.Fatalf("%v %v", st, err)
	}
	if entries, _ := os.ReadDir(e.root); len(entries) != 0 {
		t.Errorf("reached the shared library: %v", entries)
	}
}

func TestQuotaStopsADownload(t *testing.T) {
	e, dir, used := spaceEnv(t, 10000)
	*used = 8000
	base := mkvServer(t, 5000)
	for _, link := range []string{"/announced.mkv", "/hidden.mkv"} {
		d, err := e.runPrivate(base + link)
		if d.State != Failed || d.ErrCode != "private_quota_exceeded" || err == nil {
			t.Fatalf("%s: %+v, %v", link, d, err)
		}
		e.noFile(d)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("something arrived: %v", entries)
	}
	*used = 0
	if d, err := e.runPrivate(base + "/fine.mkv"); d.State != Completed || err != nil {
		t.Fatalf("with room: %+v %v", d, err)
	}
}

func TestNoQuotaNoRight(t *testing.T) {
	e, _, _ := spaceEnv(t, 0)
	e.s.SetPrivate(PrivateSpace{}) // as when the space is not available
	if _, err := e.s.Add(e.ctx, e.adult, Request{Kind: "url", Source: "http://x.test/a.mkv", Private: true}); err != errDestination {
		t.Errorf("%v", err)
	}
	if MayDownloadToOwn(e.adult) {
		t.Error("no quota: no right")
	}
	e.adult.Policy.PrivateQuotaBytes = 1
	if !MayDownloadToOwn(e.adult) {
		t.Error("quota and the right")
	}
	e.adult.Policy.DownloadsAllowed = false
	if MayDownloadToOwn(e.adult) {
		t.Error("quota alone is not the right to download")
	}
	e.admin.Policy.PrivateQuotaBytes = 0
	if MayDownloadToOwn(e.admin) {
		t.Error("an administrator without quota has no space either")
	}
}

func TestAdministratorDoesNotSeeAPrivateDownload(t *testing.T) {
	e, _, _ := spaceEnv(t, 1<<20)
	d, err := e.runPrivate(mkvServer(t, 100) + "/Secret.mkv")
	if err != nil {
		t.Fatal(err)
	}
	shared, err := e.s.Add(e.ctx, e.adult, Request{Kind: "url", Source: "http://x.test/partage.mkv", Library: e.lib.ID})
	if err != nil {
		t.Fatal(err)
	}
	list, err := e.s.List(e.ctx, e.admin)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != shared.ID {
		t.Errorf("administrator's list: %+v", list)
	}
	if _, err := e.s.Pause(e.ctx, e.admin, d.ID); err != errNotFound {
		t.Errorf("pause: %v", err)
	}
	if err := e.s.Delete(e.ctx, e.admin, d.ID); err != errNotFound {
		t.Errorf("delete: %v", err)
	}
	if a := e.s.audience(d); a.Admins {
		t.Error("events reach administrators")
	}
	if a := e.s.audience(shared); !a.Admins {
		t.Error("a shared library's events no longer reach them")
	}
	mine, err := e.s.List(e.ctx, e.adult)
	if err != nil || len(mine) != 2 {
		t.Errorf("owner's list: %+v %v", mine, err)
	}
}

func TestRightLostOnTheWay(t *testing.T) {
	e, _, _ := spaceEnv(t, 1<<20)
	e.s.o.MayDownload = func(context.Context, id.ID, id.ID) (bool, error) { return false, nil }
	d, err := e.runPrivate(mkvServer(t, 100) + "/a.mkv")
	if d.State != Failed || d.ErrCode != "download_forbidden" || err == nil {
		t.Errorf("%+v %v", d, err)
	}
}
