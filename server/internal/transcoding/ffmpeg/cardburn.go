package ffmpeg

import (
	"context"
	"strconv"
	"strings"

	"protoflix/server/internal/transcoding"
)

// Bitmap subtitles (PGS, VobSub, DVB) drawn on the card. The picture stays
// there from the decoder to the encoder; only the subtitle, a small picture
// that changes a few times a minute, is sent to the card, where overlay_cuda
// or overlay_vaapi draws it. Before, the whole picture came down to memory
// for the processor's overlay: 30 s of Heart 4K on the RTX took 5.31 s and
// 49 s of processor, where Jellyfin, drawing on the card, took 1.38 s
// (engine/ffmpeg/README.md, the laptop, 2026-12-01).

// cardBurn: this conversion draws its bitmap subtitle on the card
// (Hardware.OverlayCard). Not when the HDR is kept: the overlays take 8-bit
// pictures only.
func cardBurn(e transcoding.VideoEncode) bool {
	if e.BurnSubtitle == nil || e.BurnStyled != nil || !e.CardOverlay || !e.HWDecode || e.KeepHDR {
		return false
	}
	if e.Hardware == hardwareNVIDIA {
		return nvidiaGPUFrames(e)
	}
	return vaapiGPUFrames(e)
}

// burnOnCard: what nvidiaGPUFrames and vaapiGPUFrames ask of a subtitle:
// none, or one the card draws.
func burnOnCard(e transcoding.VideoEncode) bool {
	return e.BurnSubtitle == nil || e.BurnStyled == nil && e.CardOverlay && !e.KeepHDR
}

// cardBurnGraph: the card's chain on the video, the subtitle sent to the
// card and drawn there at the size burnGraph gives it. video and sub are the
// graph's input labels ("[0:0]"). The position is rounded to even pixels:
// the chroma of NV12 is shared by pairs of lines and columns.
//
// VA-API: the subtitle goes up at the size of its canvas, and overlay_vaapi
// scales it in the blend (w, h). Scaled first by the processor (bicubic,
// bgra to bgra), a disc's 3840x2160 canvas cost about 100 ms a picture on the
// N100, and sub2video repeats its picture about every 0.2 s: 30 s of Heart
// took 34.6 s of processor, against 2.9 s without subtitles. Sent at its size
// and scaled by the card: 4.8 s, the same pictures at the same times (39 dB
// where the subtitle shows, from the scaler). Sending its 33 MB costs about
// 7 ms. The repeats are kept: without them, overlay_vaapi holds the video
// until the subtitle's next picture (engine/ffmpeg/README.md, « PGS dessinés
// sur la carte »). overlayCardWorks tries this scaling at startup: a driver
// that cannot scale in the blend leaves the subtitle to the processor.
// Where the canvas, fitted to the width, overflows the picture (a disc's 16:9
// canvas on a 2.4:1 rip), only the part burnGraph would show goes up: Intel's
// driver refuses a blend that leaves the picture ("invalid parameter", N100,
// 2026-12-10), and the chain fell back to the processor. Cropping the canvas
// costs no copy.
//
// Nvidia: overlay_cuda cannot scale, and blends a transparent picture only
// over planar 4:2:0 (yuv420p), not NV12 ("Can't overlay yuva420p on nv12",
// FFmpeg 9.1); NVENC takes it as it is. The subtitle is scaled on the
// processor straight to yuva420p, the cheap path of swscale.
func cardBurnGraph(video, sub string, e transcoding.VideoEncode) string {
	w, h := strconv.Itoa(e.Width), strconv.Itoa(e.Height)
	place := "x='trunc((W-w)/4)*2':y='trunc((H-h)*3/8)*2':eof_action=pass"
	if e.Hardware == hardwareNVIDIA {
		chain := []string{nvidiaScale(e, "yuv420p")}
		if nvidiaCardTones(e) {
			chain = append(nvidiaFilters(e), "scale_cuda=format=yuv420p")
		}
		return video + strings.Join(chain, ",") + "[base];" +
			sub + "scale=w=" + w + ":h='trunc(if(lt(iw/ih,1.6)," + h + "," + w + "*ih/iw)/2)*2':flags=bicubic,format=yuva420p,hwupload[sub];" +
			"[base][sub]overlay_cuda=" + place + "[v]"
	}
	after := ""
	if qsvEncode(e) {
		after = "," + strings.Join(qsvFiltersFor(e), ",")
	}
	return video + strings.Join(vaapiFilters(e), ",") + "[base];" +
		sub + "crop=w=iw:h='trunc(if(lt(iw/ih,1.6),ih,min(ih,iw*" + h + "/" + w + "))/2)*2':y='trunc((ih-oh)*3/8)*2'," +
		"format=bgra,hwupload[sub];" +
		"[base][sub]overlay_vaapi=w=" + w + ":h='trunc(if(lt(overlay_iw/overlay_ih,1.6)," + h + "," + w + "*overlay_ih/overlay_iw)/2)*2':" +
		place + after + "[v]"
}

// cardBurnCodec: the encoder after cardBurnGraph.
func cardBurnCodec(e transcoding.VideoEncode) []string {
	if qsvEncode(e) {
		return qsvCodec(e)
	}
	return codecArgs(e)
}

// overlayCardWorks tries cardBurnGraph at startup, on h264.mkv in dir (a
// stream the card made): a translucent box drawn over it, encoded by the
// card. enc names the chain.
func (e Engine) overlayCardWorks(ctx context.Context, dir string, enc transcoding.VideoEncode) bool {
	return e.overlayCardWorksOn(ctx, dir, "h264.mkv", enc)
}

// overlayCardWorksOn: the same on another sample in dir.
func (e Engine) overlayCardWorksOn(ctx context.Context, dir, sample string, enc transcoding.VideoEncode) bool {
	sub := 1
	enc.Width, enc.Height, enc.Bitrate, enc.HWDecode, enc.BurnSubtitle, enc.CardOverlay = 320, 180, 5e5, true, &sub, true
	var dec []string
	if enc.Hardware == hardwareNVIDIA {
		dec = nvidiaDecoderArgs(enc)
	} else {
		dec = vaapiDecoderArgs(enc)
	}
	args := append(dec, "-i", sample, "-f", "lavfi", "-i", "color=c=red@0.5:size=640x80:rate=24,format=rgba",
		"-frames:v", "5", "-filter_complex", cardBurnGraph("[0:v]", "[1:v]", enc), "-map", "[v]")
	return e.selfTestIn(ctx, dir, append(args, cardBurnCodec(enc)...), "-f", "null", "-") == nil
}
