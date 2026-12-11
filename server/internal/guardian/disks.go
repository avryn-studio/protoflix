package guardian

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"protoflix/server/internal/platform/id"
)

// Disk kinds (guardian_disks.kind).
const (
	KindDisk    = "disk"    // a physical disk
	KindVolume  = "volume"  // a file system whose disks cannot be told
	KindNetwork = "network" // a share
)

// Space thresholds (ADR 0032 §8).
const (
	lowSpaceWarning  = 0.10
	lowSpaceCritical = 0.03
	smartStaleAfter  = 48 * time.Hour
)

// Volume is the file system holding a path, and the disks it depends on.
type Volume struct {
	Key        string // stable: "net:nas:/films", "vol:C:"…
	Kind       string // KindDisk when Disks are known
	MountPoint string
	FSType     string
	Device     string // what is mounted: /dev/sdb1, nas:/films
	ReadOnly   bool
	Free       int64
	Total      int64
	SpaceKnown bool
	// Redundant: software RAID 1, 4, 5, 6 or 10: one disk lost, nothing lost.
	Redundant bool
	RaidLevel string
	Degraded  int // missing disks of the RAID
	Disks     []Disk
}

// Disk is a physical disk, as Linux shows it to anyone.
type Disk struct {
	Key        string // by-id name, else wwid, else model and serial
	Name       string // sdb, nvme0n1
	Model      string
	Serial     string
	SizeBytes  int64
	Rotational bool
	Removable  bool
	ReadOnly   bool
	IOErrors   *int64 // SCSI and USB disks (device/ioerr_cnt)
}

// Health is the last state read of a disk (guardian_disks.health).
type Health struct {
	Name       string         `json:"name,omitempty"`
	Model      string         `json:"model,omitempty"`
	Serial     string         `json:"serial,omitempty"`
	SizeBytes  int64          `json:"size_bytes,omitempty"`
	Rotational bool           `json:"rotational,omitempty"`
	Removable  bool           `json:"removable,omitempty"`
	ReadOnly   bool           `json:"read_only,omitempty"`
	IOErrors   *int64         `json:"io_errors,omitempty"`
	Volumes    []VolumeHealth `json:"volumes"`
	Smart      *Smart         `json:"smart,omitempty"`
}

// VolumeHealth is a file system on a disk.
type VolumeHealth struct {
	MountPoint string `json:"mount_point"`
	FSType     string `json:"fs_type,omitempty"`
	Device     string `json:"device,omitempty"`
	ReadOnly   bool   `json:"read_only,omitempty"`
	FreeBytes  *int64 `json:"free_bytes,omitempty"`
	TotalBytes *int64 `json:"total_bytes,omitempty"`
	Redundant  bool   `json:"redundant,omitempty"`
	RaidLevel  string `json:"raid_level,omitempty"`
	Degraded   int    `json:"degraded,omitempty"`
}

// DiskRecord is a disk the guardian knows.
type DiskRecord struct {
	ID         id.ID
	Key        string
	Kind       string
	Label      string
	ServerData bool
	Health     Health
	FirstSeen  time.Time
	LastSeen   time.Time
}

// SourceLink ties a source to a disk it depends on.
type SourceLink struct {
	SourceID  id.ID
	DiskID    id.ID // set by the store
	DiskKey   string
	Redundant bool
}

// DiskResult sums up a disk pass.
type DiskResult struct {
	Disks   int `json:"disks"`
	Absent  int `json:"absent"`
	Located int `json:"sources_located"`
}

// ProbeDisks ties every online source and the server's data to their
// disks, reads their health and raises or closes alerts (job guardian.disks).
func (s *Service) ProbeDisks(ctx context.Context) (DiskResult, error) {
	var res DiskResult
	now := s.now()
	srcs, err := s.o.Sources(ctx)
	if err != nil {
		return res, err
	}
	before, err := s.o.Store.Disks(ctx)
	if err != nil {
		return res, err
	}
	prev := make(map[string]DiskRecord, len(before))
	for _, d := range before {
		prev[d.Key] = d
	}
	smart := readSmart(s.o.SmartDir)
	own := readOwnErrors(s.o.SmartDir)

	seen := map[string]*DiskRecord{}
	var order []string
	add := func(v Volume, serverData bool) []string {
		vh := VolumeHealth{MountPoint: v.MountPoint, FSType: v.FSType, Device: v.Device, ReadOnly: v.ReadOnly,
			Redundant: v.Redundant, RaidLevel: v.RaidLevel, Degraded: v.Degraded}
		if v.SpaceKnown {
			vh.FreeBytes, vh.TotalBytes = ptr(v.Free), ptr(v.Total)
		}
		var keys []string
		put := func(key, kind, label string, h Health) {
			r, ok := seen[key]
			if !ok {
				r = &DiskRecord{Key: key, Kind: kind, Label: label, Health: h}
				seen[key], order = r, append(order, key)
			}
			r.ServerData = r.ServerData || serverData
			// Every source on the disk is linked, its volume listed once.
			keys = append(keys, key)
			for _, have := range r.Health.Volumes {
				if have.MountPoint == vh.MountPoint {
					return
				}
			}
			r.Health.Volumes = append(r.Health.Volumes, vh)
		}
		if len(v.Disks) == 0 {
			label := v.Device
			if label == "" {
				label = v.MountPoint
			}
			put(v.Key, v.Kind, label, Health{})
			return keys
		}
		for _, d := range v.Disks {
			h := Health{Name: d.Name, Model: d.Model, Serial: d.Serial, SizeBytes: d.SizeBytes, Rotational: d.Rotational,
				Removable: d.Removable, ReadOnly: d.ReadOnly, IOErrors: withoutOwn(d.IOErrors, own[d.Name]), Smart: smart.find(d)}
			label := d.Model
			if label == "" {
				label = d.Name
			}
			put(d.Key, KindDisk, label, h)
		}
		return keys
	}

	var links []SourceLink
	var online []id.ID
	for _, src := range srcs {
		if !src.Online {
			continue
		}
		v, err := s.o.Locate(src.Root)
		if err != nil {
			s.log.DebugContext(ctx, "guardian: source not located", slog.String("source", id.Encode(id.Source, src.ID)), slog.Any("error", err))
			continue
		}
		online = append(online, src.ID)
		res.Located++
		for _, k := range add(v, false) {
			links = append(links, SourceLink{SourceID: src.ID, DiskKey: k, Redundant: v.Redundant})
		}
	}
	if s.o.DataDir != "" {
		if v, err := s.o.Locate(s.o.DataDir); err == nil {
			add(v, true)
		}
	}
	list := make([]DiskRecord, 0, len(order))
	for _, k := range order {
		list = append(list, *seen[k])
	}
	saved, err := s.o.Store.SaveDisks(ctx, list, links, online, now)
	if err != nil {
		return res, err
	}
	res.Disks = len(saved)
	for _, d := range saved {
		if err := s.evaluate(ctx, d, prev[d.Key], d.LastSeen.Equal(now), now); err != nil {
			return res, err
		}
		if !d.LastSeen.Equal(now) {
			res.Absent++
		}
	}
	s.o.Publish()
	return res, nil
}

// evaluate raises or closes the alerts of one disk.
func (s *Service) evaluate(ctx context.Context, d, before DiskRecord, present bool, now time.Time) error {
	diskID := d.ID
	if !present {
		// Known, linked to sources, and no longer seen: those sources are
		// offline. The rest of its health is as last read.
		return s.condition(ctx, EventDiskAbsent, Critical, &diskID, "last seen "+d.LastSeen.Format(time.RFC3339), true)
	}
	if err := s.condition(ctx, EventDiskAbsent, Critical, &diskID, "", false); err != nil {
		return err
	}
	h := d.Health
	ro := h.ReadOnly
	var roMount string
	worst, worstAt := 1.0, ""
	for _, v := range h.Volumes {
		if v.ReadOnly {
			ro, roMount = true, v.MountPoint
		}
		if v.FreeBytes != nil && v.TotalBytes != nil && *v.TotalBytes > 0 {
			if f := float64(*v.FreeBytes) / float64(*v.TotalBytes); f < worst {
				worst, worstAt = f, v.MountPoint
			}
		}
	}
	if err := s.condition(ctx, EventReadOnly, Critical, &diskID, roMount, ro); err != nil {
		return err
	}
	sev := ""
	switch {
	case worst < lowSpaceCritical:
		sev = Critical
	case worst < lowSpaceWarning:
		sev = Warning
	}
	if err := s.condition(ctx, EventLowSpace, sev, &diskID, fmt.Sprintf("%s: %.1f %% free", worstAt, worst*100), sev != ""); err != nil {
		return err
	}
	grew := h.IOErrors != nil && before.Health.IOErrors != nil && *h.IOErrors > *before.Health.IOErrors
	if grew {
		if err := s.event(ctx, EventIOErrors, Warning, nil, &diskID, fmt.Sprintf("%d → %d", *before.Health.IOErrors, *h.IOErrors)); err != nil {
			return err
		}
		s.log.WarnContext(ctx, "guardian: a disk reports new I/O errors", slog.String("disk", d.Label), slog.Int64("errors", *h.IOErrors))
	}
	sm := h.Smart
	failing := sm != nil && sm.Passed != nil && !*sm.Passed
	if err := s.condition(ctx, EventSmartFailing, Critical, &diskID, "SMART overall assessment: failed", failing); err != nil {
		return err
	}
	stale := sm != nil && !sm.At.IsZero() && now.Sub(sm.lastLook()) > smartStaleAfter
	if err := s.condition(ctx, EventSmartStale, Warning, &diskID, "report of "+smartAt(sm), stale); err != nil {
		return err
	}
	detail, worse := degrading(sm, before.Health.Smart)
	switch {
	case worse:
		// Worse than last time: a new alert, even if the last one was seen.
		if _, err := s.o.Store.Resolve(ctx, []string{EventSmartDegrading}, nil, &diskID, now); err != nil {
			return err
		}
		if err := s.event(ctx, EventSmartDegrading, Warning, nil, &diskID, detail); err != nil {
			return err
		}
	case detail != "":
		if err := s.condition(ctx, EventSmartDegrading, Warning, &diskID, detail, true); err != nil {
			return err
		}
	case sm != nil:
		if err := s.condition(ctx, EventSmartDegrading, Warning, &diskID, "", false); err != nil {
			return err
		}
	}
	return nil
}

func smartAt(sm *Smart) string {
	if sm == nil {
		return ""
	}
	return sm.At.Format(time.RFC3339)
}

// condition keeps one open alert of a kind while the cause lasts, at its
// current severity, and closes it when the cause goes away.
func (s *Service) condition(ctx context.Context, kind, sev string, diskID *id.ID, detail string, active bool) error {
	open, isOpen, err := s.o.Store.OpenEvent(ctx, kind, nil, diskID)
	if err != nil {
		return err
	}
	if !active {
		if isOpen {
			_, err = s.o.Store.Resolve(ctx, []string{kind}, nil, diskID, s.now())
		}
		return err
	}
	if isOpen && open.Severity == sev {
		return nil
	}
	if isOpen {
		if _, err := s.o.Store.Resolve(ctx, []string{kind}, nil, diskID, s.now()); err != nil {
			return err
		}
	}
	if sev == Critical {
		s.log.WarnContext(ctx, "guardian: disk alert", slog.String("kind", kind), slog.String("detail", detail))
	}
	return s.event(ctx, kind, sev, nil, diskID, detail)
}

// degrading lists the bad sectors SMART reports, and whether there are
// more than at the last read.
func degrading(now, before *Smart) (detail string, worse bool) {
	if now == nil {
		return "", false
	}
	var b Smart
	if before != nil {
		b = *before
	}
	var parts []string
	for _, c := range []struct {
		name string
		a, b *int64
	}{{"reallocated", now.Reallocated, b.Reallocated}, {"pending", now.Pending, b.Pending},
		{"uncorrectable", now.Uncorrectable, b.Uncorrectable}, {"media errors", now.MediaErrors, b.MediaErrors}} {
		if c.a == nil || *c.a == 0 {
			continue
		}
		if c.b != nil && *c.a > *c.b {
			worse = true
			parts = append(parts, fmt.Sprintf("%s: %d → %d", c.name, *c.b, *c.a))
			continue
		}
		parts = append(parts, fmt.Sprintf("%s: %d", c.name, *c.a))
	}
	return strings.Join(parts, ", "), worse
}
