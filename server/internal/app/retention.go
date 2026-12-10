package app

import (
	"context"
	"fmt"
	"time"

	"protoflix/server/internal/sqlitedb"
)

// What the server forgets on its own, once a day with the job history (audit V1, 1.3, 1.14
// and 13.1). Nothing was ever removed: revoked sessions, devices gone for years, the audit
// log, every playback ever started. The tables grew without end and kept, for each account,
// a record far longer than anything needs.
const (
	// A session revoked or expired: a month, to read in the admin why it ended.
	keepDeadSessions = 30 * 24 * time.Hour
	// A device with no session left (dead ones go after keepDeadSessions), unseen for more
	// than a year: its remembered accounts, quick code and pairings go with it.
	keepIdleDevices = 400 * 24 * time.Hour
	// The audit log and finished playback sessions (with their events): a year.
	keepAudit    = 365 * 24 * time.Hour
	keepPlayback = 365 * 24 * time.Hour
	// Guardian events that are settled (acknowledged or resolved), and plain information.
	keepSettledGuardian = 365 * 24 * time.Hour
	keepGuardianInfo    = 90 * 24 * time.Hour
	// Finished scans of a folder: three months of counts to compare. The latest one of each
	// folder stays, however old: it is what the admin shows.
	keepScanRuns = 90 * 24 * time.Hour
	// A file gone from the disk stays marked deleted for a year (a disk unplugged and found
	// again keeps its history), then goes with what hangs on it: analysis, markers, playback
	// sessions, offline copies (whose converted file the offline folder sweeps the next day).
	keepDeletedFiles = 365 * 24 * time.Hour
)

// purgeBatch bounds each delete, so the single writer is never held for long.
const purgeBatch = 2000

type purgeRule struct {
	name  string
	query string // deletes at most ?2 rows, older than ?1 (Unix ms)
	keep  time.Duration
}

var purgeRules = []purgeRule{
	{"dead_sessions", `DELETE FROM account_sessions WHERE rowid IN (SELECT rowid FROM account_sessions
		WHERE (state = 'revoked' OR absolute_expires_at < ?1 OR idle_expires_at < ?1) AND last_used_at < ?1 LIMIT ?2)`, keepDeadSessions},
	{"idle_devices", `DELETE FROM devices WHERE rowid IN (SELECT d.rowid FROM devices d
		WHERE d.last_seen_at < ?1 AND NOT EXISTS (SELECT 1 FROM account_sessions s WHERE s.device_id = d.id) LIMIT ?2)`, keepIdleDevices},
	{"audit_events", `DELETE FROM audit_events WHERE rowid IN (SELECT rowid FROM audit_events WHERE at < ?1 LIMIT ?2)`, keepAudit},
	{"playback_sessions", `DELETE FROM playback_sessions WHERE rowid IN (SELECT rowid FROM playback_sessions
		WHERE ended_at IS NOT NULL AND ended_at < ?1 LIMIT ?2)`, keepPlayback},
	{"guardian_settled", `DELETE FROM guardian_events WHERE rowid IN (SELECT rowid FROM guardian_events
		WHERE (acknowledged_at IS NOT NULL OR resolved_at IS NOT NULL) AND at < ?1 LIMIT ?2)`, keepSettledGuardian},
	{"guardian_info", `DELETE FROM guardian_events WHERE rowid IN (SELECT rowid FROM guardian_events
		WHERE severity = 'info' AND at < ?1 LIMIT ?2)`, keepGuardianInfo},
	{"scan_runs", `DELETE FROM scan_runs WHERE rowid IN (SELECT r.rowid FROM scan_runs r
		WHERE r.state <> 'running' AND r.finished_at < ?1
		AND EXISTS (SELECT 1 FROM scan_runs n WHERE n.source_id = r.source_id AND n.started_at > r.started_at) LIMIT ?2)`, keepScanRuns},
	{"deleted_files", `DELETE FROM media_files WHERE rowid IN (SELECT rowid FROM media_files
		WHERE presence = 'deleted' AND presence_since < ?1 LIMIT ?2)`, keepDeletedFiles},
}

// purgeHistory applies the rules at now and returns how many rows each removed.
func purgeHistory(ctx context.Context, db *sqlitedb.DB, now time.Time) (map[string]int64, error) {
	out := map[string]int64{}
	for _, r := range purgeRules {
		before := now.Add(-r.keep).UnixMilli()
		for {
			res, err := db.Writer().ExecContext(ctx, r.query, before, purgeBatch)
			if err != nil {
				return out, fmt.Errorf("purge %s: %w", r.name, err)
			}
			n, _ := res.RowsAffected()
			out[r.name] += n
			if n < purgeBatch {
				break
			}
		}
	}
	return out, nil
}
