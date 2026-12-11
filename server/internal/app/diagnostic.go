package app

import (
	"context"
	"log/slog"
	"time"

	"protoflix/server/internal/diagnostic"
	"protoflix/server/internal/errorreport"
	"protoflix/server/internal/guardian"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/modules"
	"protoflix/server/internal/platform/buildinfo"
	"protoflix/server/internal/platform/logging"
	"protoflix/server/internal/playback"
	"protoflix/server/internal/system"
)

// newDiagnostic builds the diagnostic bundle from the services that describe
// the server (ADR 0053). Each part is mapped field by field here; the
// package reduces every text again.
func newDiagnostic(log *slog.Logger, started time.Time, sys *system.Service, play *playback.Service, mods *modules.Service, guard *guardian.Service, reports *errorreport.Service) *diagnostic.Service {
	o := diagnostic.Options{
		Build: func() diagnostic.Build {
			b := buildinfo.Get()
			return diagnostic.Build{Version: b.Version, Commit: b.Commit, Date: b.Date, GoVersion: b.GoVersion}
		},
		Recent:  logging.RecentOf(log),
		Files:   logging.FilesOf(log),
		Started: started,
	}
	if reports != nil {
		o.Report = reports.Report
	}
	if sys != nil {
		o.Engine = func(ctx context.Context) diagnostic.Engine {
			r := sys.Report(ctx)
			return diagnostic.Engine{State: r.Engine.State, Version: r.Engine.Version, Software: r.Encoding.Software,
				Hardware: r.Encoding.Hardware, Database: r.Database.State}
		}
		o.Storage = func(ctx context.Context) []diagnostic.Storage {
			var out []diagnostic.Storage
			for _, st := range sys.Report(ctx).Storage {
				out = append(out, diagnostic.Storage{ID: st.ID, UsedBytes: st.UsedBytes, FreeBytes: st.FreeBytes, TotalBytes: st.TotalBytes})
			}
			return out
		}
	}
	if play != nil {
		o.Chains = func(ctx context.Context) []diagnostic.Chain {
			v, err := play.PlacementSettings(ctx, identity.Principal{Role: identity.RoleAdmin})
			if err != nil {
				return nil
			}
			var out []diagnostic.Chain
			for _, c := range v.Chains {
				out = append(out, diagnostic.Chain{Name: c.Name, Label: c.Label, Kind: c.Kind, Driver: c.Driver, Integrated: c.Integrated,
					Enabled: c.Enabled, Abilities: c.Abilities, MaxRuns: c.MaxRuns, Runs: c.Runs, Load: c.Load})
			}
			return out
		}
	}
	if mods != nil {
		o.Modules = func(ctx context.Context) []diagnostic.Module {
			vs, err := mods.List(ctx)
			if err != nil {
				return nil
			}
			var out []diagnostic.Module
			for _, v := range vs {
				m := diagnostic.Module{ID: v.ID, State: v.State, Support: v.Support}
				if v.Installation != nil {
					m.Version = v.Installation.Version
				}
				out = append(out, m)
			}
			return out
		}
	}
	if guard != nil {
		o.Disks = func(ctx context.Context) []diagnostic.Disk {
			ov, err := guard.Overview(ctx)
			if err != nil {
				return nil
			}
			var out []diagnostic.Disk
			for _, d := range ov.Disks {
				h := d.Health
				dk := diagnostic.Disk{Kind: d.Kind, State: d.State, Model: h.Model, SizeBytes: h.SizeBytes, Rotational: h.Rotational,
					Removable: h.Removable, ReadOnly: h.ReadOnly, ServerData: d.ServerData, Redundant: d.Redundant, IOErrors: h.IOErrors,
					Alerts: d.Alerts, Volumes: len(h.Volumes)}
				if sm := h.Smart; sm != nil {
					dk.Smart = &diagnostic.Smart{Passed: sm.Passed, TemperatureC: sm.TemperatureC, PowerOnHours: sm.PowerOnHours,
						Reallocated: sm.Reallocated, Pending: sm.Pending, Uncorrectable: sm.Uncorrectable, MediaErrors: sm.MediaErrors,
						PercentUsed: sm.PercentUsed, Unavailable: sm.Unavailable != ""}
				}
				out = append(out, dk)
			}
			return out
		}
	}
	return diagnostic.New(o)
}
