package guardian

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Smart is what the guardian keeps of a smartctl --json report.
type Smart struct {
	At            time.Time `json:"at"`
	Passed        *bool     `json:"passed,omitempty"`
	TemperatureC  *int64    `json:"temperature_c,omitempty"`
	PowerOnHours  *int64    `json:"power_on_hours,omitempty"`
	Reallocated   *int64    `json:"reallocated,omitempty"`
	Pending       *int64    `json:"pending,omitempty"`
	Uncorrectable *int64    `json:"uncorrectable,omitempty"`
	MediaErrors   *int64    `json:"media_errors,omitempty"` // NVMe
	PercentUsed   *int64    `json:"percent_used,omitempty"` // NVMe wear
	// Unavailable says why smartctl could not read the disk (often a USB
	// enclosure that does not pass SMART through).
	Unavailable string `json:"unavailable,omitempty"`

	device string // /dev/sdb, to match a report to a disk
	serial string
}

// smartctlReport is the part of smartctl --json output read here.
type smartctlReport struct {
	Smartctl struct {
		ExitStatus int `json:"exit_status"`
		Messages   []struct {
			String   string `json:"string"`
			Severity string `json:"severity"`
		} `json:"messages"`
	} `json:"smartctl"`
	Device struct {
		Name string `json:"name"`
	} `json:"device"`
	SerialNumber string `json:"serial_number"`
	LocalTime    struct {
		TimeT int64 `json:"time_t"`
	} `json:"local_time"`
	SmartStatus *struct {
		Passed bool `json:"passed"`
	} `json:"smart_status"`
	Temperature *struct {
		Current *int64 `json:"current"`
	} `json:"temperature"`
	PowerOnTime *struct {
		Hours *int64 `json:"hours"`
	} `json:"power_on_time"`
	ATA *struct {
		Table []struct {
			ID  int `json:"id"`
			Raw struct {
				Value int64 `json:"value"`
			} `json:"raw"`
		} `json:"table"`
	} `json:"ata_smart_attributes"`
	NVMe *struct {
		MediaErrors    *int64 `json:"media_errors"`
		PercentageUsed *int64 `json:"percentage_used"`
	} `json:"nvme_smart_health_information_log"`
}

// parseSmart reads one report; modTime dates it when it carries no time.
func parseSmart(b []byte, modTime time.Time) (*Smart, bool) {
	var r smartctlReport
	if err := json.Unmarshal(b, &r); err != nil || r.Device.Name == "" {
		return nil, false
	}
	s := &Smart{At: modTime.UTC(), device: r.Device.Name, serial: strings.TrimSpace(r.SerialNumber)}
	if r.LocalTime.TimeT > 0 {
		s.At = time.Unix(r.LocalTime.TimeT, 0).UTC()
	}
	if r.SmartStatus != nil {
		s.Passed = ptr(r.SmartStatus.Passed)
	} else {
		// Bit 1: the device could not be opened or did not answer SMART.
		s.Unavailable = "no SMART answer"
		for _, m := range r.Smartctl.Messages {
			if m.Severity == "error" && m.String != "" {
				s.Unavailable = m.String
				break
			}
		}
	}
	if r.Temperature != nil {
		s.TemperatureC = r.Temperature.Current
	}
	if r.PowerOnTime != nil {
		s.PowerOnHours = r.PowerOnTime.Hours
	}
	if r.ATA != nil {
		for _, a := range r.ATA.Table {
			v := a.Raw.Value & 0xffffffff // vendors pack more in the high bytes
			switch a.ID {
			case 5:
				s.Reallocated = ptr(v)
			case 197:
				s.Pending = ptr(v)
			case 198:
				s.Uncorrectable = ptr(v)
			}
		}
	}
	if r.NVMe != nil {
		s.MediaErrors, s.PercentUsed = r.NVMe.MediaErrors, r.NVMe.PercentageUsed
	}
	return s, true
}

// smartReports are the reports dropped in the SMART folder.
type smartReports []*Smart

// readSmart reads every *.json report of dir; a missing folder is no report.
func readSmart(dir string) smartReports {
	if dir == "" {
		return nil
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	var out smartReports
	for _, f := range files {
		fi, err := os.Stat(f)
		if err != nil || fi.Size() > 4<<20 {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		if s, ok := parseSmart(b, fi.ModTime()); ok {
			out = append(out, s)
		}
	}
	return out
}

// find returns the report of a disk: by serial number first (names change
// at boot), then by device name.
func (rs smartReports) find(d Disk) *Smart {
	for _, s := range rs {
		if s.serial != "" && (s.serial == d.Serial || strings.Contains(d.Key, s.serial)) {
			return s
		}
	}
	for _, s := range rs {
		if d.Name != "" && filepath.Base(s.device) == d.Name {
			return s
		}
	}
	return nil
}
