package sqlstore_test

import (
	"testing"
	"time"

	"protoflix/server/internal/offline"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/playback"
)

// A conversion that ended without its handler (cancelled from the tasks, given
// up after restarts, gone from the queue) leaves a failed copy, not one
// "preparing" for good, and asking again makes another.
func TestACopyWhoseJobIsOverIsFailed(t *testing.T) {
	ends := map[string]func(e *env, job id.ID){
		"cancelled": func(e *env, job id.ID) {
			if _, err := e.queue.Cancel(e.ctx, job); err != nil {
				e.t.Fatal(err)
			}
		},
		"given up": func(e *env, job id.ID) {
			e.exec(`UPDATE jobs SET state = 'dead_letter', finished_at = 1 WHERE id = ?`, job.Bytes())
		},
		"gone": func(e *env, job id.ID) { e.exec(`DELETE FROM jobs WHERE id = ?`, job.Bytes()) },
	}
	for name, end := range ends {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.mode = playback.Transcode
			p := e.account(true)
			v, err := e.svc.Ask(e.ctx, p, offline.Request{Item: e.item})
			if err != nil {
				t.Fatal(err)
			}
			cid, _ := id.Decode(id.OfflineCopy, v.ID)
			if got, err := e.svc.Get(e.ctx, p, cid); err != nil || got.State != offline.Preparing {
				t.Fatalf("waiting its turn: %v %+v", err, got)
			}
			c, err := e.store.Get(e.ctx, p.AccountID, cid)
			if err != nil {
				t.Fatal(err)
			}
			end(e, *c.Job)
			// Asked again before anything else looked at it.
			again, err := e.svc.Ask(e.ctx, p, offline.Request{Item: e.item})
			if err != nil || again.ID == v.ID || again.State != offline.Preparing {
				t.Fatalf("asked again: %v %+v", err, again)
			}
			cid, _ = id.Decode(id.OfflineCopy, again.ID)
			if c, err = e.store.Get(e.ctx, p.AccountID, cid); err != nil {
				t.Fatal(err)
			}
			end(e, *c.Job)
			if got, err := e.svc.Get(e.ctx, p, cid); err != nil || got.State != offline.Failed || got.Error != "conversion_failed" {
				t.Fatalf("after: %v %+v", err, got)
			}
			if list, err := e.svc.List(e.ctx, p); err != nil || len(list) != 1 || list[0].State != offline.Failed {
				t.Fatalf("list: %v %+v", err, list)
			}
		})
	}
}

// Kept but never tied to a job (the server stopped in between): failed after
// a minute, not while it is being queued.
func TestACopyNeverQueuedIsFailed(t *testing.T) {
	e := newEnv(t)
	p := e.account(true)
	c := offline.Copy{ID: id.New(), Account: p.AccountID, Item: e.item, File: e.media.FileID, Version: e.media.VersionID,
		Mode: offline.ModeConverted, Quality: "high", State: offline.Preparing, CreatedAt: e.now}
	if _, _, err := e.store.Add(e.ctx, c); err != nil {
		t.Fatal(err)
	}
	if got, err := e.svc.Get(e.ctx, p, c.ID); err != nil || got.State != offline.Preparing {
		t.Fatalf("being queued: %v %+v", err, got)
	}
	e.now = e.now.Add(2 * time.Minute)
	if got, err := e.svc.Get(e.ctx, p, c.ID); err != nil || got.State != offline.Failed || got.Error != "not_queued" {
		t.Fatalf("after: %v %+v", err, got)
	}
}
