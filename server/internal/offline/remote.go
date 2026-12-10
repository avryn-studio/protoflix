package offline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"protoflix/server/internal/jobs"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/transcoding"
)

// A conversion on a remote worker (ADR 0020, V2 step 3a). The work is split in
// two: the worker reads the source through its own mount, converts, and sends
// the file back (RemoteHandler); the coordinator then keeps it as the copy, as
// Handler does at the end (ApplyRemote). Nothing of the worker touches the
// database or the folder of the copies.

// RemoteHandler runs a conversion on a worker. mapRoot turns the coordinator's
// source folder into this machine's; upload sends the finished file.
func RemoteHandler(conv Converter, mapRoot func(root string) (string, bool), dir string,
	upload func(ctx context.Context, job id.ID, path string) error) jobs.Handler {
	return func(ctx context.Context, l jobs.Lease, progress jobs.Progress) (json.RawMessage, error) {
		var pl payload
		if err := json.Unmarshal(l.Payload, &pl); err != nil {
			return nil, jobs.Permanent("bad_payload", err)
		}
		copyID, err := id.Decode(id.OfflineCopy, pl.Copy)
		if err != nil {
			return nil, jobs.Permanent("bad_payload", err)
		}
		local, ok := mapRoot(pl.Spec.Root)
		if !ok {
			// The coordinator hands out only what this worker said it sees.
			return nil, jobs.Retryable("source_not_here", fmt.Errorf("no local folder for %s", pl.Spec.Root))
		}
		spec := pl.Spec
		spec.Root = local
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
		if !roomFor(dir, 0) {
			return nil, jobs.Retryable("no_space", ErrNoSpace)
		}
		work := filepath.Join(dir, id.Encode(id.OfflineCopy, copyID)+workSuffix)
		_ = os.RemoveAll(work)
		if err := os.Mkdir(work, 0o700); err != nil {
			return nil, err
		}
		defer os.RemoveAll(work)
		part := id.Encode(id.OfflineCopy, copyID) + ".part.mp4"
		if err := conv.Convert(ctx, spec, work, part, func(f float64) { progress(f * 0.98) }); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if errors.Is(err, transcoding.ErrUnreadable) || l.Attempt >= l.MaxAttempts {
				return nil, jobs.Permanent("conversion_failed", err)
			}
			return nil, err
		}
		if err := upload(ctx, l.JobID, filepath.Join(work, part)); err != nil {
			return nil, err
		}
		progress(1)
		return nil, nil
	}
}

// PrepareRemote: a worker takes a conversion only when it sees its source folder.
func PrepareRemote(_ context.Context, raw json.RawMessage, roots []string) (json.RawMessage, bool) {
	var pl payload
	return raw, json.Unmarshal(raw, &pl) == nil && slices.Contains(roots, pl.Spec.Root)
}

// ApplyRemote keeps, on the coordinator, the file a worker made: it becomes the
// copy, ready, unless the copy was removed meanwhile.
func ApplyRemote(store Store, dir string, now func() time.Time) func(ctx context.Context, j jobs.Job, _ json.RawMessage, output string) (json.RawMessage, error) {
	return func(ctx context.Context, j jobs.Job, _ json.RawMessage, output string) (json.RawMessage, error) {
		var pl payload
		if err := json.Unmarshal(j.Payload, &pl); err != nil {
			return nil, jobs.Permanent("bad_payload", err)
		}
		copyID, err := id.Decode(id.OfflineCopy, pl.Copy)
		if err != nil {
			return nil, jobs.Permanent("bad_payload", err)
		}
		if ok, err := store.Exists(ctx, copyID); err != nil || !ok {
			return nil, err // removed meanwhile: the file goes with the upload
		}
		if output == "" {
			return nil, jobs.Retryable("no_output", errors.New("the worker sent no file"))
		}
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return nil, err
		}
		final := filepath.Join(dir, fileName(copyID))
		if err := moveFile(output, final); err != nil {
			return nil, err
		}
		st, err := os.Stat(final)
		if err != nil {
			return nil, err
		}
		if err := store.MarkReady(ctx, copyID, st.Size(), now().UTC()); err != nil {
			return nil, err
		}
		return json.RawMessage(fmt.Sprintf(`{"size_bytes":%d}`, st.Size())), nil
	}
}

// FailedRemote marks the copy failed once its conversion ended for good on a worker.
func FailedRemote(store Store) func(ctx context.Context, j jobs.Job, e jobs.JobError) {
	return func(ctx context.Context, j jobs.Job, e jobs.JobError) {
		var pl payload
		if json.Unmarshal(j.Payload, &pl) != nil {
			return
		}
		if copyID, err := id.Decode(id.OfflineCopy, pl.Copy); err == nil {
			_ = store.MarkFailed(ctx, copyID, "conversion_failed")
		}
	}
}

// RoomFor says whether dir's disk keeps its margin with n more bytes.
func RoomFor(dir string, n int64) bool { return roomFor(dir, n) }

// moveFile renames, or copies when the uploads and the copies are on two disks.
func moveFile(from, to string) error {
	if err := os.Rename(from, to); err == nil {
		return nil
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := to + ".part"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o640)
	if err != nil {
		return err
	}
	if _, err := out.ReadFrom(in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, to)
}
