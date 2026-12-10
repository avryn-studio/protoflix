package playback

import (
	"cmp"
	"context"
	"log/slog"
	"strings"
	"time"

	"protoflix/server/internal/identity"
	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/transcoding"
)

// Refusal is a picture a device took and never showed (ADR 0065): its
// decoder claimed it, got the data and put out nothing. The reference TV's
// Realtek decoder does that with the AMD card's HEVC, 8 or 10 bits
// (2026-12-10). The device is never sent it again: another chain, another
// codec, or a conversion where the file went as it is.
type Refusal struct {
	// Chain: the chain that made the picture; "" the file's own picture,
	// played as it is or remuxed.
	Chain string `json:"chain"`
	// Codec, BitDepth (0: unknown) and HDR ("" for SDR) of what was sent.
	Codec    string `json:"codec"`
	BitDepth int    `json:"bit_depth,omitempty"`
	HDR      string `json:"hdr,omitempty"`
	// Decoder: the device's decoder, as it named itself.
	Decoder string `json:"decoder,omitempty"`
	// SeenAt: the last time; Times: how often.
	SeenAt time.Time `json:"seen_at"`
	Times  int       `json:"times"`
}

// DeviceRefusals is what one device was found refusing, for the administrator.
type DeviceRefusals struct {
	DeviceID   id.ID     `json:"-"`
	DeviceName string    `json:"device_name"`
	Client     string    `json:"client"`
	Refusals   []Refusal `json:"refusals"`
}

// refusesFile: the file's own picture was refused by this device.
func refusesFile(rs []Refusal, v *ma.Stream) bool {
	for _, r := range rs {
		if r.Chain == "" && strings.EqualFold(r.Codec, v.Codec) && (r.BitDepth == 0 || v.BitDepth == 0 || r.BitDepth == v.BitDepth) &&
			(r.HDR == "" || r.HDR == hdrOf(v)) {
			return true
		}
	}
	return false
}

// refusedOutputs: the codecs this chain must not make for this device. H.264
// is never among them: it is what everything falls back to.
func refusedOutputs(rs []Refusal, chain string) map[string]bool {
	var out map[string]bool
	for _, r := range rs {
		if r.Chain != "" && r.Chain == chain && !strings.EqualFold(r.Codec, "h264") {
			if out == nil {
				out = map[string]bool{}
			}
			out[strings.ToLower(r.Codec)] = true
		}
	}
	return out
}

// hdrOf: the stream's HDR as a refusal states it, "" for SDR.
func hdrOf(v *ma.Stream) string {
	if v.HDR == "" || v.HDR == ma.SDR {
		return ""
	}
	return string(v.HDR)
}

// refusalOf: what the session sent, as a refusal; false when there is no
// picture to blame (no video track).
func (s *Service) refusalOf(ctx context.Context, p identity.Principal, r Record) (Refusal, bool) {
	for _, t := range r.Plan.Tracks {
		if t.Kind != "video" {
			continue
		}
		if t.Action == "transcode" {
			ref := Refusal{Codec: cmp.Or(t.OutCodec, "h264"), BitDepth: 8}
			if t.KeepHDR {
				ref.BitDepth, ref.HDR = 10, string(ma.HDR10)
			}
			switch {
			case r.Plan.Placement != nil:
				ref.Chain = r.Plan.Placement.Chain
			case s.runner != nil:
				ref.Chain = s.runner.Hardware().Name
			}
			ref.Chain = cmp.Or(ref.Chain, transcoding.ChainProcessor)
			return ref, true
		}
		ref := Refusal{Codec: t.Codec}
		if m, err := s.media(ctx, p, r.ItemID, &r.VersionID); err == nil {
			if v := first(m.Streams, ma.Video, nil); v != nil {
				ref.BitDepth, ref.HDR = v.BitDepth, hdrOf(v)
			}
		}
		return ref, ref.Codec != ""
	}
	return Refusal{}, false
}

// learn keeps what a device said it never showed. Only "no_picture" counts:
// the player says it only once its decoder had the data (3 s of film in
// hand) and put out nothing, never for a slow network or a server behind.
func (s *Service) learn(ctx context.Context, p identity.Principal, r Record, e *ClientError, now time.Time) {
	if e == nil || e.Code != "no_picture" || r.DeviceID == nil {
		return
	}
	ref, ok := s.refusalOf(ctx, p, r)
	if !ok {
		return
	}
	ref.Decoder, ref.SeenAt = cut(e.Decoder, 100), now
	if err := s.store.AddRefusal(ctx, *r.DeviceID, ref); err != nil {
		s.log.WarnContext(ctx, "playback: a refusal not kept", slog.Any("err", err))
		return
	}
	s.log.InfoContext(ctx, "playback: this device never shows this picture, it is not sent again",
		slog.String("device", r.DeviceID.String()), slog.String("chain", ref.Chain), slog.String("codec", ref.Codec),
		slog.Int("bit_depth", ref.BitDepth), slog.String("hdr", ref.HDR), slog.String("decoder", ref.Decoder))
}

// refusals: what this device refused, for a decision; none without a device.
func (s *Service) refusals(ctx context.Context, p identity.Principal) []Refusal {
	if p.DeviceID == (id.ID{}) {
		return nil
	}
	rs, err := s.store.Refusals(ctx, p.DeviceID)
	if err != nil {
		s.log.WarnContext(ctx, "playback: refusals not read", slog.Any("err", err))
		return nil
	}
	return rs
}

// AllRefusals lists, for the administrator, what each device refused.
func (s *Service) AllRefusals(ctx context.Context, p identity.Principal) ([]DeviceRefusals, error) {
	if p.Role != identity.RoleAdmin {
		return nil, ErrForbidden
	}
	return s.store.AllRefusals(ctx)
}

// ClearRefusals forgets what a device refused: it is sent everything again.
func (s *Service) ClearRefusals(ctx context.Context, p identity.Principal, deviceID id.ID) error {
	if p.Role != identity.RoleAdmin {
		return ErrForbidden
	}
	return s.store.ClearRefusals(ctx, deviceID)
}

// cut keeps at most n characters, printable.
func cut(v string, n int) string {
	v = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, v)
	if r := []rune(v); len(r) > n {
		return string(r[:n])
	}
	return v
}
