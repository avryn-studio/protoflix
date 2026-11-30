package guardian

import (
	"context"
	"sort"
	"time"

	"protoflix/server/internal/platform/id"
)

// Overview is GET /api/v1/admin/guardian (schema GuardianOverview).
type Overview struct {
	Checksums ChecksumView `json:"checksums"`
	Alerts    []EventView  `json:"alerts"`
	Recent    []EventView  `json:"recent"`
	Disks     []DiskView   `json:"disks"`
	SmartDir  string       `json:"smart_dir,omitempty"`
}

// ChecksumView sums up the checksums.
type ChecksumView struct {
	Enabled        bool      `json:"enabled"`
	RateMiB        int       `json:"rate_mib"`
	VerifyDays     int       `json:"verify_days"`
	Files          int       `json:"files"`
	Bytes          int64     `json:"bytes"`
	Hashed         int       `json:"hashed"`
	HashedBytes    int64     `json:"hashed_bytes"`
	Due            int       `json:"due"`
	DueBytes       int64     `json:"due_bytes"`
	Mismatch       int       `json:"mismatch"`
	Unreadable     int       `json:"unreadable"`
	LastVerifiedAt *string   `json:"last_verified_at,omitempty"`
	Pass           PassState `json:"pass"`
}

// EventView is an event as the admin reads it.
type EventView struct {
	ID           string  `json:"id"`
	Kind         string  `json:"kind"`
	Severity     string  `json:"severity"`
	FileID       string  `json:"file_id,omitempty"`
	SourceID     string  `json:"source_id,omitempty"`
	Path         string  `json:"path,omitempty"`
	DiskID       string  `json:"disk_id,omitempty"`
	DiskLabel    string  `json:"disk_label,omitempty"`
	Detail       string  `json:"detail,omitempty"`
	At           string  `json:"at"`
	Acknowledged bool    `json:"acknowledged"`
	ResolvedAt   *string `json:"resolved_at,omitempty"`
}

// DiskView is a disk with its health and what its death would cost.
type DiskView struct {
	ID         string      `json:"id"`
	Key        string      `json:"key"`
	Kind       string      `json:"kind"`
	Label      string      `json:"label"`
	State      string      `json:"state"` // present, absent
	ServerData bool        `json:"server_data"`
	Health     Health      `json:"health"`
	Sources    []string    `json:"sources"`
	Redundant  bool        `json:"redundant"`
	LastSeenAt string      `json:"last_seen_at"`
	Loss       LossSummary `json:"loss"`
	Alerts     int         `json:"alerts"`
}

// ProblemFileView is a file in trouble.
type ProblemFileView struct {
	FileID     string `json:"file_id"`
	SourceID   string `json:"source_id"`
	Path       string `json:"path"`
	SizeBytes  int64  `json:"size_bytes"`
	State      string `json:"state"`
	Detail     string `json:"detail,omitempty"`
	VerifiedAt string `json:"verified_at"`
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func eventView(e Event) EventView {
	v := EventView{ID: id.Encode(id.GuardianEvent, e.ID), Kind: e.Kind, Severity: e.Severity, Path: e.RelPath,
		DiskLabel: e.DiskLabel, Detail: e.Detail, At: stamp(e.At), Acknowledged: e.AcknowledgedAt != nil}
	if e.FileID != nil {
		v.FileID = id.Encode(id.File, *e.FileID)
	}
	if e.SourceID != nil {
		v.SourceID = id.Encode(id.Source, *e.SourceID)
	}
	if e.DiskID != nil {
		v.DiskID = id.Encode(id.Disk, *e.DiskID)
	}
	if e.ResolvedAt != nil {
		v.ResolvedAt = ptr(stamp(*e.ResolvedAt))
	}
	return v
}

var severityRank = map[string]int{Critical: 0, Warning: 1, Info: 2}

// Overview returns what the guardian page shows.
func (s *Service) Overview(ctx context.Context) (Overview, error) {
	now := s.now()
	c, err := s.o.Store.Counts(ctx, now)
	if err != nil {
		return Overview{}, err
	}
	ov := Overview{SmartDir: s.o.SmartDir, Alerts: []EventView{}, Recent: []EventView{}, Disks: []DiskView{},
		Checksums: ChecksumView{Enabled: s.Enabled(), RateMiB: s.o.RateMiB, VerifyDays: int(s.o.VerifyEvery / (24 * time.Hour)),
			Files: c.Files, Bytes: c.Bytes, Hashed: c.Hashed, HashedBytes: c.HashedB, Due: c.Due, DueBytes: c.DueBytes,
			Mismatch: c.Mismatch, Unreadable: c.Unreadable, Pass: s.Pass()}}
	if c.LastPassAt != nil {
		ov.Checksums.LastVerifiedAt = ptr(stamp(*c.LastPassAt))
	}
	alerts, err := s.o.Store.Alerts(ctx, 200)
	if err != nil {
		return Overview{}, err
	}
	sort.SliceStable(alerts, func(a, b int) bool { return severityRank[alerts[a].Severity] < severityRank[alerts[b].Severity] })
	perDisk := map[id.ID]int{}
	for _, a := range alerts {
		ov.Alerts = append(ov.Alerts, eventView(a))
		if a.DiskID != nil {
			perDisk[*a.DiskID]++
		}
	}
	recent, err := s.o.Store.RecentEvents(ctx, 30)
	if err != nil {
		return Overview{}, err
	}
	for _, e := range recent {
		ov.Recent = append(ov.Recent, eventView(e))
	}
	disks, err := s.o.Store.Disks(ctx)
	if err != nil {
		return Overview{}, err
	}
	links, err := s.o.Store.Links(ctx)
	if err != nil {
		return Overview{}, err
	}
	files, err := s.o.Store.LossFiles(ctx)
	if err != nil {
		return Overview{}, err
	}
	loss := computeLoss(files, links)
	latest := time.Time{}
	for _, d := range disks {
		if d.LastSeen.After(latest) {
			latest = d.LastSeen
		}
	}
	for _, d := range disks {
		v := DiskView{ID: id.Encode(id.Disk, d.ID), Key: d.Key, Kind: d.Kind, Label: d.Label, State: "present", ServerData: d.ServerData,
			Health: d.Health, Sources: []string{}, LastSeenAt: stamp(d.LastSeen), Alerts: perDisk[d.ID], Redundant: true}
		if v.Health.Volumes == nil {
			v.Health.Volumes = []VolumeHealth{}
		}
		if d.LastSeen.Before(latest) {
			v.State = "absent"
		}
		any := false
		for _, l := range links {
			if l.DiskID == d.ID {
				v.Sources = append(v.Sources, id.Encode(id.Source, l.SourceID))
				v.Redundant = v.Redundant && l.Redundant
				any = true
			}
		}
		v.Redundant = v.Redundant && any
		if r := loss[d.ID]; r != nil {
			v.Loss = r.LossSummary
		}
		ov.Disks = append(ov.Disks, v)
	}
	return ov, nil
}

// DiskLoss returns the works one disk's death would cost.
func (s *Service) DiskLoss(ctx context.Context, diskID id.ID) (LossDetail, error) {
	disks, err := s.o.Store.Disks(ctx)
	if err != nil {
		return LossDetail{}, err
	}
	found := false
	for _, d := range disks {
		found = found || d.ID == diskID
	}
	if !found {
		return LossDetail{}, ErrNotFound
	}
	links, err := s.o.Store.Links(ctx)
	if err != nil {
		return LossDetail{}, err
	}
	files, err := s.o.Store.LossFiles(ctx)
	if err != nil {
		return LossDetail{}, err
	}
	if r := computeLoss(files, links)[diskID]; r != nil {
		return *r, nil
	}
	return LossDetail{LostWorks: []LossWork{}, WeakenedWorks: []LossWork{}}, nil
}

// ProblemFiles lists the files whose last read went wrong.
func (s *Service) ProblemFiles(ctx context.Context) ([]ProblemFileView, error) {
	list, err := s.o.Store.ProblemFiles(ctx, 500)
	if err != nil {
		return nil, err
	}
	out := make([]ProblemFileView, 0, len(list))
	for _, p := range list {
		out = append(out, ProblemFileView{FileID: id.Encode(id.File, p.FileID), SourceID: id.Encode(id.Source, p.SourceID), Path: p.RelPath,
			SizeBytes: p.Size, State: p.State, Detail: p.Detail, VerifiedAt: stamp(p.VerifiedAt)})
	}
	return out, nil
}
