// Package transcoding runs the media conversions a playback plan asks for
// (docs/media/transcoding-engine.md): it knows nothing of FFmpeg's syntax,
// which stays in transcoding/ffmpeg, and nothing of users or rights, which
// stay in playback.
//
// HLS fMP4 output: video copied or encoded in software (H.264), audio copied
// or converted to AAC. One working directory per run, removed when the run
// ends; every directory left by a previous process is removed at startup.
package transcoding

import (
	"context"
	"errors"
	"io"
	"strconv"
	"time"
)

// Output names, fixed: no value from a client reaches a path.
const (
	PlaylistName = "index.m3u8"
	InitName     = "init.mp4"
)

// Spec is a typed description of one run: never a command line.
type Spec struct {
	Root, RelPath string // confined source and file inside it
	Seek          time.Duration
	VideoIndex    int // stream index; -1: none
	VideoCodec    string
	Encode        *VideoEncode // nil: the video is copied
	AudioIndex    int          // stream index; -1: none
	AudioCopy     bool
	AudioChannels int // AAC channels when not copied
	// AudioSampleRate: the source's samples a second (0: unknown). Above
	// 48 kHz the AAC is made at 48 kHz (AACRateArgs).
	AudioSampleRate int
	// AudioBitrate: the AAC's bits/s, chosen by the playback decision
	// (AACBitrateFor); 0: AACBitrate for its channels.
	AudioBitrate int64
	// AudioDownmix: the source has more channels than AudioChannels.
	AudioDownmix bool
	// AudioVoiceBoost: in that fold to stereo, the centre (dialogue) at full
	// level instead of -3 dB.
	AudioVoiceBoost bool
	// Follow: the file is still downloading (ADR 0048); read as it grows,
	// from its start. Nil: whole.
	Follow *Follow
	// Remote: the file is another server's (ADR 0050, conversion where it
	// is received), read by ranges; Root and RelPath only name it. Nil: a
	// file of this server.
	Remote *RemoteFile `json:"-"`
	// Chain: the chain this conversion was planned for, when every chain is
	// used (ADR 0061); "": the one chain, as before. It runs there or not at
	// all. Hybrid: decoded on the processor, encoded by that card. Load and
	// Memory: what it takes there (Load, CardMemory).
	Chain  string
	Hybrid bool
	Load   float64
	Memory int64
	// KeepUp: the Manager may lower the picture's size during the run when
	// the conversion is measured slower than real time (the "never pause"
	// setting, keepup.go). Nil: never; the size stays as asked.
	KeepUp *KeepUp
	// Part: this run continues the same playlist after a lower size was
	// chosen (set by the Manager, read by the engine). Nil: a run of its own.
	Part *Part
}

// KeepUp lists the sizes a run may step down to, the planned one first.
type KeepUp struct {
	Rungs []Rung
	// InRun: set by the Manager when the engine can lower the size without
	// stopping the run (Hardware.ResizeInRun, a run on the processor): the run
	// is then a Resizer, and its own playlist joins the sizes. False: the
	// Manager stops the run and starts a Part.
	InRun bool
	// Graph: the run's whole filter chain is made again at the new size
	// (Hardware.ResizeGraph), not only its output scaled.
	Graph bool
}

// Rung is one size of the picture, with its cost relative to the others
// (forecast time per frame, any unit; 0: unknown, the Manager then assumes
// a part of the work does not shrink with the picture).
type Rung struct {
	Width   int     `json:"width"`
	Height  int     `json:"height"`
	Bitrate int64   `json:"bitrate"`
	Cost    float64 `json:"cost,omitempty"`
}

// Part continues a playlist: the engine writes its own init segment and
// playlist (InitPart, PlaylistPart), numbers its segments from FirstSegment,
// and its media times start at TimeOffset (the playlist's time where it
// begins), so that they follow those of the parts before it. The playlist the
// Manager makes still marks a discontinuity (the picture's size changes).
//
// SoundEnd is where the sound of the parts before it ends, on the same clock
// (0: unknown). A stopped part's last segment holds its picture up to
// TimeOffset, but its sound only up to the encoder's delay before it: the
// muxer interleaves by decoding time, and NVENC's B-frames put the last 0.11
// to 0.13 s of sound in the segment that is never kept. The new part's sound
// starts there, not at TimeOffset, or players meet a hole in the sound at
// each join (Media3 on the TV: UnexpectedDiscontinuityException, 2026-12-06).
type Part struct {
	N            int
	FirstSegment int
	TimeOffset   time.Duration
	SoundEnd     time.Duration
}

// InitPart is the init segment of part n (0: InitName).
func InitPart(n int) string {
	if n <= 0 {
		return InitName
	}
	return "init" + strconv.Itoa(n) + ".mp4"
}

// PlaylistPart is the playlist the engine writes for part n (0: PlaylistName).
// The Manager serves PlaylistName, made of every part.
func PlaylistPart(n int) string {
	if n <= 0 {
		return PlaylistName
	}
	return "part" + strconv.Itoa(n) + ".m3u8"
}

// Follow describes a file still arriving.
// RemoteFile is a file read from elsewhere, by ranges.
type RemoteFile struct {
	Size int64
	// Open reads the file from its start; Seek moves where the next Read
	// asks for. One for each request FFmpeg makes.
	Open func(ctx context.Context) (io.ReadSeekCloser, error)
}

type Follow struct {
	// Total is its whole size: reading stops there.
	Total int64
	// Over says whether the download has ended (done, failed or removed):
	// asked at the end of what is there, now and then.
	Over func() bool
	// Head, From and At are set by the engine for a seek into Matroska: the
	// file's head (0..Head) is followed by what starts at From, a cluster
	// whose time is At.
	Head, From int64
	At         time.Duration
}

// VideoEncode describes a video encode: 8-bit H.264, or HEVC Main 10 when
// the HDR is kept.
type VideoEncode struct {
	Width, Height int
	// SourceWidth, SourceHeight: the picture before the encode; 0 when unknown
	// (a plan made before they were recorded).
	SourceWidth, SourceHeight int
	// SourceFrameRate, SourceBitDepth: the source's pictures a second and bits
	// per sample; 0 when unknown. With its size, what a conversion costs the
	// card (Hardware.EncodeCost).
	SourceFrameRate float64
	SourceBitDepth  int
	// SourceBitrate: the source video's bits a second, 0 when unknown: what
	// its decoding costs the card (CostModel).
	SourceBitrate int64
	Bitrate       int64
	Deinterlace   bool
	// BurnSubtitle is a subtitle stream drawn into the picture: a bitmap one,
	// or a styled text one (BurnStyled).
	BurnSubtitle *int
	// BurnStyled: that stream is ASS/SSA, drawn by libass from its script
	// and the file's own fonts, taken out beforehand (SubtitleCache.Styled).
	BurnStyled *StyledSubtitle
	// ToneMap turns HDR into SDR; HWDecode decodes on the hardware. Both need
	// a Hardware chain.
	ToneMap, HWDecode bool
	// Hybrid: decoded on the processor because the card's decoder is taken
	// (Manager, Options.Hybrid), HWDecode then false. On a VAAPI card the
	// picture is uploaded and the card's chain goes on as with its own
	// decoder; elsewhere the processor's filters run before the encoder.
	Hybrid bool
	// SoftToneMap does the tone mapping on the processor.
	SoftToneMap bool
	// HEVC: HEVC Main out instead of H.264, from the card (step C of
	// engine/ffmpeg/PLAN.md). Needs Hardware.EncodesHEVC.
	HEVC bool
	// KeepHDR: HEVC Main 10 out, the HDR10 picture kept as it is (colours,
	// mastering display, light levels), for a client that shows HDR. Decoded,
	// scaled and encoded on the card: needs Hardware.KeepsHDR10 and HWDecode.
	KeepHDR bool
	// SDR10: the client plays HEVC Main 10 in SDR. Where the card maps the
	// tones with ProtoFlix's filter and it can give them in 10 bits
	// (CardTonesP010), the SDR picture goes out as HEVC Main 10, never
	// rounded to 8 bits: four times less banding in gradients, +3.3 dB of
	// luma at 5 % less bitrate (engine/ffmpeg/README.md, Q-10). Set by the
	// playback decision; the encoder decides whether it applies.
	SDR10 bool
	// TonePeakNits: those tones come from a table made for this peak, not from
	// filters computing each pixel (0). HDR10 only.
	TonePeakNits float64
	// ToneFilter: HDR10 tones by tonemap_protoflix, with TonePeakNits when
	// known, else the frame's own; neither the table nor the chain.
	ToneFilter bool
	// ToneHLG: that filter, on an HLG picture (no peak: BT.2100's 1000 nits).
	ToneHLG bool
	// ToneDynamic: that filter's white follows each scene's measured peak,
	// TonePeakNits its ceiling (HDR10).
	ToneDynamic bool
	// ToneDoVi: that filter, on Dolby Vision profile 5: reshaped by each
	// frame's RPU, its peak the RPU's (ToneDynamic: each frame's level 1).
	ToneDoVi bool
	// Hardware names the chain to use ("": software). Set by the Manager.
	Hardware string
	// ZScale: this FFmpeg has zscale, which reduces a picture several times
	// faster than scale. Set by the Manager.
	ZScale bool
	// CardTones: the card maps the tones itself, with ProtoFlix's filter
	// (Hardware.ToneFilterCUDA, Hardware.ToneFilterVulkan,
	// Hardware.ToneFilterVulkanVAAPI). Set by the Manager.
	CardTones bool
	// CardTonesP010: those tones come out in 10 bits for HEVC Main 10
	// (Hardware.ToneFilterP010). Set by the Manager.
	CardTonesP010 bool
	// NVENC11: the Nvidia driver is older than the 13.0 API (570): the
	// encoders built on the 11.1 one, h264_nvenc11 and hevc_nvenc11
	// (Hardware.NVENC11). Set by the Manager.
	NVENC11 bool
	// HEVCBFrames: the Nvidia card's HEVC takes B-frames
	// (Hardware.HEVCBFrames). Set by the Manager.
	HEVCBFrames bool
	// CardTonesVAAPI: and through Vulkan between VAAPI's decoder and encoder
	// (Hardware.ToneFilterVulkanVAAPI), not Vulkan from end to end. Set by
	// the Manager.
	CardTonesVAAPI bool
	// CardTonesVAAPIDirect: and without the copy (Hardware.ToneFilterVulkanVAAPIDirect).
	// Set by the Manager.
	CardTonesVAAPIDirect bool
	// QSV: the H.264 encoder is Intel's QSV, after a chain all on the card
	// (Hardware.EncoderQSV). Set by the Manager.
	QSV bool
	// CardOverlay: the card draws a bitmap subtitle itself (Hardware.OverlayCard).
	// Set by the Manager.
	CardOverlay bool
	// CardDeinterlace: VAAPI deinterlaces on the card (Hardware.DeinterlaceCard).
	// Set by the Manager.
	CardDeinterlace bool
	// LowPower, LowPowerHEVC: VAAPI's low-power encoder for H.264, for HEVC
	// (Hardware.LowPower, Hardware.LowPowerHEVC). Set by the Manager.
	LowPower, LowPowerHEVC bool
	// CardTonesDoVi: and reshapes Dolby Vision profile 5 there
	// (Hardware.CardToneDoVi). Set by the Manager.
	CardTonesDoVi bool
	// FrameQueue1: one picture queued between the decoder, the filters and the
	// encoder, not two (Hardware.FrameQueue1).
	FrameQueue1 bool
	// MFCDeviceOnly: the MFC decoder's pictures go to the G2D without cache
	// maintenance (Hardware.MFCDeviceOnly). Set by the Manager.
	MFCDeviceOnly bool
	// G2DDeviceOnly: nor do the G2D's, on their way to the MFC encoder
	// (Hardware.G2DDeviceOnly). Set by the Manager.
	G2DDeviceOnly bool
	// Faster: one of x264's faster settings, for a processor the forecast says
	// cannot keep up with the usual one. 0: the usual one; 1: the same
	// with a coarser motion search; 2: superfast (Hardware.SoftwareEncodeFaster).
	Faster int
	// SliceThreads: the source is HEVC with WPP; decoded on the processor, its
	// threads take rows of one picture rather than whole pictures.
	SliceThreads bool
}

// Source describes a video stream to the hardware's decoder.
type Source struct {
	Codec, Profile, PixFmt string
	BitDepth               int
	Width, Height          int
	Interlaced             bool
}

// Hardware is what this machine was seen doing. The zero value: software only.
type Hardware struct {
	Name    string // "": none
	Encoder string // for diagnostics
	// SharedTurns: its conversions share one video engine in equal turns, so
	// a viewer who waits is let first by those far ahead (favour.go).
	SharedTurns bool
	// ToneMap: HDR10 can be mapped to SDR.
	ToneMap bool
	// ToneMapNeedsMastering: only for a film that states its mastering
	// display (HDRPeakNits known), as Intel's VAAPI mapping needs it.
	ToneMapNeedsMastering bool
	// HEVCHeight16: the card's HEVC comes out at its size only for heights
	// that are multiples of 16. Else the driver codes the height rounded up to
	// 16 in its own headers, beside FFmpeg's rounded to 8, and a player decodes
	// eight lines too many, or six too few: no one crop suits both (Mesa 26,
	// AMD Renoir, 2026-11-23). The Manager then encodes HEVC at the height
	// rounded down to 16 (802 to 800, 1080 to 1072: under 1 %, never over the
	// client's). Found at startup.
	HEVCHeight16 bool
	// ToneFilterCUDA: the Nvidia card maps HDR10 and HLG with ProtoFlix's own
	// filter (tonemap_protoflix_cuda), the picture never leaving it. Dolby
	// Vision profile 5 too, where CardToneDoVi says so.
	ToneFilterCUDA bool
	// ToneFilterP010: that filter gives SDR in 10 bits (p010=1), which the
	// card encodes as HEVC Main 10 (VideoEncode.SDR10).
	ToneFilterP010 bool
	// NVENC11: the driver refuses the encoders of the 13.0 API (older than
	// 570), and those built on the 11.1 API work (engine/ffmpeg patch 0100).
	NVENC11 bool
	// HEVCBFrames: NVENC's HEVC encodes with B-frames, tried at startup:
	// Turing and after, but not its GTX 1650 (TU117), nor Pascal. The fast
	// preset has none by itself and needs them (nvidiaCodec).
	HEVCBFrames bool
	// ToneFilterVulkan: on a VAAPI chain, the same card decodes, scales, maps
	// HDR10 and HLG with ProtoFlix's own filter (tonemap_protoflix_vulkan) and
	// encodes, through Vulkan: VAAPI's frames cannot be handed to Vulkan there
	// (Mesa, AMD), so a conversion that maps tones runs through Vulkan from end
	// to end. Dolby Vision profile 5 too, where CardToneDoVi says so.
	ToneFilterVulkan bool
	// ToneFilterVulkanVAAPI: where Vulkan cannot encode at a bitrate (Intel:
	// Mesa's ANV offers constant quality only), VAAPI decodes and scales, the
	// picture is handed to Vulkan on the card for ProtoFlix's filter, brought
	// to memory, and given back to VAAPI's encoder. Handed back without the
	// copy, the picture came out wrong (Intel N100) or with broken frames
	// (AMD). On the N100: 4K HDR10 to 1080p at 3.3× real time against 2.3× on
	// its processor (2026-11-28). Only where ToneFilterVulkan is not.
	ToneFilterVulkanVAAPI bool
	// ToneFilterVulkanVAAPIDirect: and without the copy through memory, where
	// this FFmpeg's filter writes into VAAPI's surfaces (vaapi_out).
	ToneFilterVulkanVAAPIDirect bool
	// VADrivers: whose VA drivers this VAAPI chain runs on, "protoflix"
	// (those our FFmpeg carries, ADR 0054) or "system"; "" without VAAPI.
	VADrivers string
	// CardToneDoVi: that card filter also reshapes Dolby Vision profile 5 by
	// each frame's RPU, as the processor's does (2026-11-24). No test picture
	// carries an RPU: the filter's help says it.
	CardToneDoVi bool
	// SoftToneMap: FFmpeg maps HDR to SDR on the processor, for what the
	// hardware does not, or on a server without any.
	SoftToneMap bool
	// ToneTable: those tones can come from a table, about twice as fast.
	ToneTable bool
	// ToneFilter: ProtoFlix's own FFmpeg maps HDR10 in one pass
	// (tonemap_protoflix, engine/ffmpeg), faster than the table, same curve.
	ToneFilter bool
	// ToneFilterHLG: that filter maps HLG too (built after 2026-11-11).
	ToneFilterHLG bool
	// ToneFilterDynamic: and measures each scene's peak (same build).
	ToneFilterDynamic bool
	// ToneFilterDoVi: and reshapes Dolby Vision profile 5 (same build).
	ToneFilterDoVi bool
	// StyledSubtitles: the engine draws ASS/SSA with libass (its ass filter
	// passed a self-test): styled text subtitles can be burned in.
	StyledSubtitles bool
	// EncodesHEVC: the card encodes HEVC Main, and decodes what it made.
	EncodesHEVC bool
	// EncoderHEVC names that encoder (hevc_vaapi, hevc_v4l2m2m).
	EncoderHEVC string
	// HEVCMaxBitrate: above it, the card's HEVC is no better than its H.264,
	// so it is used only when the stream is held to this rate or less (0: at
	// any rate). Its H.264 then keeps the hardware's extra share of bits.
	HEVCMaxBitrate int64
	// KeepsHDR10: HDR10 can be encoded again as HDR10, HEVC Main 10 on the
	// card, its mastering display and light levels carried to the stream.
	KeepsHDR10 bool
	// DecodesBeforeSoftToneMap: the decoder still works ahead of those tones.
	DecodesBeforeSoftToneMap bool
	// MaxHeight bounds the output (0: none): beyond, the encoder falls behind.
	// Without a hardware chain, it comes from timing the software encoder here.
	MaxHeight int
	// Without a hardware chain, the processor as timed here, in pixels a
	// second (0 or absent: not timed). SoftwareEncode is what x264 holds as
	// the server runs it, its margin taken; SoftwareDecode what each source
	// codec decodes in (FFmpeg names: h264, hevc; hevc8 for 8-bit HEVC), as a film, not a test
	// picture. Together they forecast whether a conversion keeps up.
	SoftwareEncode float64
	SoftwareDecode map[string]float64
	// SoftwareEncodeFaster: SoftwareEncode with x264's faster settings
	// (VideoEncode.Faster 1 and 2), timed the same way.
	SoftwareEncodeFaster [2]float64
	// SoftwareScale: source pixels a second zscale brings down to an output
	// size; SoftwareTone: output pixels a second through ProtoFlix's tone
	// filter, scene peaks measured (0: not timed, or no such filter). On a
	// small old server they cost as much as the encoder (engine/ffmpeg).
	SoftwareScale float64
	SoftwareTone  float64
	// LowPower: VAAPI encodes H.264 with the card's low-power encoder
	// (VDEnc, -low_power 1), where it has one and it takes the server's
	// bitrate. It is a block of its own, where the full encoder computes on
	// the shader cores the tones and the scaling use too. On an Intel N100
	// (iHD 26.3.5, 2026-11-28): 4K HDR10 to 1080p with the tones on the card
	// at 6.5× real time against 3.9×, six viewers at once against four, for
	// 0.2 dB less at equal bitrate. LowPowerHEVC: the same for HEVC.
	LowPower, LowPowerHEVC bool
	// EncoderQSV: on an Intel card, H.264 is encoded through QSV (oneVPL), in
	// its 'veryfast' preset, where the chain stays on the card: the same
	// block as VAAPI's low-power encoder, driven 5 to 7 % faster (Intel
	// N100, 2026-11-28). Needs this FFmpeg's libvpl and Intel's runtime.
	EncoderQSV bool
	// ResizeInRun: this FFmpeg lowers a conversion's size while it runs,
	// with a new init segment in its playlist (engine/ffmpeg patches 0090 and
	// 0091), tried at startup. On the processor only: its automatic scaling
	// takes no hardware frames. Without it, "never pause" stops the run and
	// starts another (keepup.go).
	ResizeInRun bool
	// ResizeGraph: with the size, a change within the run gives FFmpeg the
	// whole new filter chain (engine/ffmpeg patch 0103): the tones and the
	// scaler before them run at the new size, so HDR mapped to SDR is lowered
	// within the run too. Without it, tones keep the restart.
	ResizeGraph bool
	// FrameQueue1: this FFmpeg takes -frame_queue_size (engine/ffmpeg patch
	// 0080). On a VAAPI card, a 4K picture queued on its way from the decoder
	// holds a 19 to 25 MB surface: one instead of two, 17 to 26 MB less of the
	// card's memory per conversion on an Intel N100, the same stream to the
	// bit and the same speed, alone or seven at once (2026-11-30,
	// engine/ffmpeg/README.md). On Nvidia, one 4K copy less out of NVDEC:
	// 24 MB, the same stream and speed (2026-12-05).
	FrameQueue1 bool
	// MFCDeviceOnly: this FFmpeg takes -capture_cpu 0 on the Pixel's MFC
	// decoders (engine/ffmpeg patch 0101): when scale_g2d is the first filter,
	// the processor never touches the decoded pictures, and the kernel no
	// longer cleans and invalidates 25 MB of caches per 4K picture (with
	// Pixel Server's exynos_mfc that accepts V4L2 cache hints; an older one
	// ignores them). Pixel 6 Pro, Interstellar 4K HDR10 to 1080p: 27 % less
	// processor for the whole system, the same pictures to the bit
	// (2026-12-11, engine/ffmpeg/README.md).
	MFCDeviceOnly bool
	// G2DDeviceOnly: this FFmpeg takes output_cpu=0 on scale_g2d
	// (engine/ffmpeg patch 0110): the pictures it hands to the MFC encoder come
	// from the uncached heap, where the kernel has one (Pixel Server's
	// tas-sans-cache; the usual heap otherwise), and neither chip cleans nor
	// invalidates their caches. Half of FFmpeg's processor time on the video,
	// the same stream to the bit (Pixel 6 Pro, 2026-12-12,
	// engine/ffmpeg/README.md). Not when subtitles are drawn on them: right
	// all the same, but slow for the processor to read.
	G2DDeviceOnly bool
	// OverlayCard: the card draws bitmap subtitles (PGS, VobSub) on the
	// picture itself (overlay_cuda, overlay_vaapi): it never leaves the card,
	// only the subtitle is sent there.
	OverlayCard bool
	// DeinterlaceCard: VAAPI deinterlaces on the card (deinterlace_vaapi), so
	// an interlaced film (TV in 1080i, DVD, Blu-ray in 1080i) is decoded,
	// deinterlaced, scaled and encoded there, rather than all on the
	// processor.
	DeinterlaceCard bool
	// MaxEncodes: how many it holds together (0: the Manager's default).
	MaxEncodes int
	// MaxPlaybacks: playbacks on the card at most, working or stopped ahead
	// of their players (0: parkedShare times its places). Below that where
	// the decoder, not the places, is the limit. GTX 1080 (Pascal, one NVDEC):
	// about 11 times real time in all on 4K HEVC 10-bit; eleven viewers on
	// eight places waited 3 s in all over 20 minutes, twelve waited up to
	// 382 s each (engine/ffmpeg/README.md, « Windows : la GTX 1080 face à la
	// RTX 3050 », 2026-12-06).
	MaxPlaybacks int
	// LeanCard: this FFmpeg keeps a conversion's card memory low (engine/ffmpeg
	// patches 0093 to 0097, the series applied whole: tried by 0097's option,
	// scale_cuda's fused). Nvidia: 4K HDR10 to 1080p takes 424 to 448 MiB of an
	// RTX 3050, not 539 to 630 (CardMemory), and eight hold on its 4 GB, each
	// stream the same to the bit as alone (engine/ffmpeg/README.md, 2026-12-05).
	LeanCard bool
	// HybridDecode: beyond MaxEncodes, the card can still encode conversions
	// decoded on the processor (Options.Hybrid). Nvidia: scaled and
	// tone-mapped there too, the card then holding 157 MB for one instead of
	// 803, NVDEC's surfaces being most of it (RTX 3050, 4K HDR10;
	// engine/ffmpeg/README.md, 2026-11-29). VAAPI: the decoded picture is
	// uploaded, the rest of the card's chain unchanged; on an Intel N100 the
	// video engine decodes and encodes, and decoding is half its time.
	HybridDecode bool
	// HybridMax: with HybridDecode, at most this many decoded on the processor
	// at once for the card's own sake, its memory (0: no bound of its own; a
	// quarter of the processors still applies). Nvidia: a second one beside the
	// five a 4 GB RTX 3050 holds failed, "Cannot allocate memory"
	// (engine/ffmpeg/README.md, 2026-11-30); and with its own, never more than
	// the eight NVENC sessions a GeForce opens (2026-12-06).
	HybridMax int
	// DecodePlaces: with hybrid conversions on, at most this many of the
	// card's MaxEncodes places decode on the card, the others on the
	// processor (hybrid), each of them given back and taken again like any
	// (release.go); and the playbacks are parkedShare times the places, not
	// MaxPlaybacks. 0: hybrid conversions come beyond MaxEncodes, up to
	// HybridMax. For a card whose places are all its encoder opens and whose
	// decoder is the limit: a GTX 1080 holds eight NVENC sessions, and six
	// decoded there with two by the processor made 13.9 times real time in
	// all, eight decoded there 10.9 (engine/ffmpeg/README.md, 2026-12-06).
	DecodePlaces int
	// HybridRoom asks the card, just before a conversion is made hybrid,
	// whether its memory still has room for one more encoder (nil: not known,
	// HybridMax alone). No room: the conversion goes all on the processor.
	HybridRoom func(ctx context.Context) bool `json:"-"`
	// EncodeCost: what one conversion takes of the card, the whole card being
	// 1 (nil: each counts the same, MaxEncodes of them). Conversions start while
	// their sum stays within the card; MaxEncodes stays the ceiling. On an
	// Intel N100, from the video engine's time (vaapi.go).
	EncodeCost func(Spec) float64 `json:"-"`
	// MaxReduction: the smallest output is the source divided by this, per
	// axis (0: no limit).
	MaxReduction int
	// Decodes says what the hardware decodes (nil: nothing).
	Decodes func(Source) bool `json:"-"`
}

// Resizer is a run whose picture can be made smaller while it goes on
// (KeepUp.InRun): nothing is decoded again, where a new run had to decode
// from the keyframe before its start. Resize asks for that size and bitrate
// from the first segment boundary the run has surely not reached yet, and
// returns that boundary's media time. The run's playlist then marks a
// discontinuity and names a new init segment (InitPart(1), then 2...).
type Resizer interface {
	Resize(width, height int, bitrate int64) (time.Duration, error)
}

// Abandoner is a run that can stop without tidying its output, when another
// run replaces it.
type Abandoner interface {
	Abandon()
}

// Pauser is a run that can wait without losing its work.
type Pauser interface {
	Pause()
	Resume()
}

// Run is one execution. Stop is safe to call several times.
type Run interface {
	// Done is closed when the process has ended.
	Done() <-chan struct{}
	// Err is the outcome, once Done is closed; nil on a clean end or a
	// requested stop.
	Err() error
	Stop()
	// Position is how far the output has been produced.
	Position() time.Duration
	// Speed is the production speed, in times real time; 0 when unknown.
	Speed() float64
	// Offset is the media time of the output's start: the target of a seek,
	// or the keyframe before it when the video is copied.
	Offset() time.Duration
}

// Engine starts runs. Implementations write only inside dir.
type Engine interface {
	Start(ctx context.Context, spec Spec, dir string) (Run, error)
	// SelfTest proves the encoder works here by encoding a few frames:
	// listing an encoder proves nothing (drivers, libraries).
	SelfTest(ctx context.Context) error
	// Hardware finds the hardware chain, by using it: never by listing it.
	Hardware(ctx context.Context) Hardware
}

// Waker is an engine whose hardware may sleep between uses: a laptop's Nvidia
// card powers down 5 s after its last use, and waking it adds 1.6 s to the
// first picture (engine/ffmpeg/README.md, the hybrid laptop). Wake wakes it,
// for a playback about to start; it returns once it is awake or ctx ends.
type Waker interface {
	Wake(ctx context.Context, hardware string)
}

// Failure classes (§3.3 of the engine document).
var (
	ErrUnreadable = errors.New("transcoding: the file could not be read")
	ErrFailed     = errors.New("transcoding: the conversion failed")
)

// ConvertSpec describes an offline copy (mobile plan, step 7): one MP4 file a
// phone plays without a network. What can be kept is copied; the rest becomes
// H.264 and AAC, the pair every phone decodes.
type ConvertSpec struct {
	Root, RelPath string
	VideoIndex    int  // stream index; -1: none
	CopyVideo     bool // the picture already fits: kept as it is
	// Height is the encoded picture's height (0: the source's); the width follows.
	Height       int
	VideoBitrate int64 // bits/s, when encoded
	Deinterlace  bool
	ToneMap      bool // HDR made SDR on the processor
	// HLG: that HDR is HLG, not PQ.
	HLG bool
	// DoVi: Dolby Vision profile 5, reshaped by each frame's RPU where
	// ProtoFlix's tone filter can.
	DoVi          bool
	AudioIndex    int // stream index; -1: none
	CopyAudio     bool
	AudioChannels int // AAC channels, when encoded
	// AudioSampleRate: the source's samples a second (0: unknown).
	AudioSampleRate int
	// Duration of the source: the fraction done is measured against it.
	Duration time.Duration
}

// AACRateArgs: the AAC's sample rate. A source above 48 kHz (88.2, 96 or
// 192 kHz music, hi-res film tracks) is made at 48 kHz: FFmpeg's AAC is
// tuned for 48 kHz and nothing above it is heard, while at 96 kHz the same
// bitrate is spread over twice the frames and a band no one hears
// (PLAN-V2.md, D4). 44.1 and 48 kHz, and lower rates, stay as they are: no
// resampling where none is needed.
func AACRateArgs(sourceRate int) []string {
	if sourceRate > 48000 {
		return []string{"-ar", "48000"}
	}
	return nil
}

// AACBitrate is the bitrate of the AAC a conversion makes for this many
// channels when the client's link sets no limit: 192 kb/s in stereo, 640 kb/s
// in 5.1 (some 107 kb/s a channel above stereo), as Jellyfin's libfdk_aac. The
// 5.1 went from 384 kb/s to 640 kb/s on 2026-11-28: on an Intel N100,
// FFmpeg's encoder takes 1.83 s for 30 s of 5.1 against 1.77 s.
func AACBitrate(channels int) int64 {
	return AACBitrateFor(channels, 0)
}

// AACBitrateFor is the AAC bitrate for this many channels on a link limited
// to linkLimit bits/s (0: no limit known). The sound counts against the
// link, the picture gets what is left: on a tight link 640 kb/s of 5.1 takes
// bits from the video (a 720p on a 2.9 Mb/s link stalled with 384 kb/s on
// top, the Pixel, 2026-11-27). So above stereo, 640 kb/s for 5.1 from
// 8 Mb/s or without a limit, and the former 64 kb/s a channel (384 kb/s for
// 5.1) below. Stereo stays at 192 kb/s.
func AACBitrateFor(channels int, linkLimit int64) int64 {
	switch {
	case channels <= 2:
		return 192000
	case linkLimit > 0 && linkLimit < 8_000_000:
		return int64(channels) * 64000
	}
	return int64(channels) * 640000 / 6
}
