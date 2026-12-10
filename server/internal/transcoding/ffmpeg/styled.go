package ffmpeg

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"protoflix/server/internal/transcoding"
)

// Styled subtitles (V2, 2026-12-10): ASS/SSA drawn by libass, the ass filter
// of ProtoFlix's FFmpeg, from the script and the fonts that SubtitleCache
// took out of the file (transcoding.StyledSubtitle).

var _ transcoding.StyledExtractor = Engine{}

// ExtractStyled writes a track's script and its file's font attachments in
// dir, under fixed names: the names the file gives its attachments come from
// whoever made it.
func (e Engine) ExtractStyled(ctx context.Context, src transcoding.SubtitleSource, fonts []int, dir string) error {
	if e.Path == "" {
		return transcoding.ErrStart
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	before := []string{"-nostdin", "-hide_banner", "-loglevel", "error"}
	for _, n := range fonts {
		before = append(before, "-dump_attachment:"+strconv.Itoa(n), transcoding.StyledFont(n))
	}
	after := []string{"-map", "0:" + strconv.Itoa(src.Stream), "-c:s", "copy", "-map_metadata", "-1", "-map_chapters", "-1",
		"-fs", maxSubtitleBytes, "-y", "-f", "ass", transcoding.StyledScript}
	cmd, closeInput, err := command(ctx, e.Path, transcoding.Spec{Root: src.Root, RelPath: src.RelPath}, before, after)
	if err != nil {
		return fmt.Errorf("%w: %v", transcoding.ErrUnreadable, err)
	}
	defer closeInput()
	cmd.Dir = dir
	cmd.Env = environment()
	cmd.WaitDelay = stopGrace
	setProcessOptions(cmd)
	var stderr tail
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return failure(err, cmd, &stderr, false)
	}
	return nil
}

// styledGraph draws the script over the picture at its output size: libass
// sets the text from the script's own canvas (PlayResX/Y) at the size it is
// given, sharp. The run's times start at zero at the seek, the script's at
// the film's start: they are shifted around the filter.
func styledGraph(video int, seek float64, e transcoding.VideoEncode) string {
	shift := strconv.FormatFloat(seek, 'f', 3, 64)
	draw := "ass=f=" + transcoding.StyledScript + ":fontsdir=" + transcoding.StyledFonts
	if seek > 0 {
		draw = "setpts=PTS+" + shift + "/TB," + draw + ",setpts=PTS-" + shift + "/TB"
	}
	chain := pictureFilters(e)
	chain = append(chain, draw, finalFormat(e))
	out := "[0:" + strconv.Itoa(video) + "]"
	for i, f := range chain {
		if i > 0 {
			out += ","
		}
		out += f
	}
	return out + "[v]"
}

// copyStyled puts the script and the fonts into the run's folder, where the
// filter reads them by relative names: the cache is the server's alone, and
// a path in a filter graph would need escaping. A jump starts a new run in
// the same folder: they are there already.
func copyStyled(dir string, st transcoding.StyledSubtitle) error {
	if err := copyOnce(st.Script, filepath.Join(dir, transcoding.StyledScript)); err != nil {
		return err
	}
	fonts := filepath.Join(dir, transcoding.StyledFonts)
	if err := os.MkdirAll(fonts, 0o755); err != nil {
		return err
	}
	for _, f := range st.Fonts {
		if err := copyOnce(f, filepath.Join(fonts, filepath.Base(f))); err != nil {
			return err
		}
	}
	return nil
}

// fontConfig writes the run's Fontconfig setup and returns the variable that
// points FFmpeg's libass at it. libass draws a font the script names and the
// file attaches from fontsdir by itself; any other one (a style's "Arial",
// a sign's font the release forgot) it asks Fontconfig for, and draws
// nothing at all when Fontconfig finds nothing: so on a machine with neither
// /etc/fonts nor system fonts (a bare Linux archive, a slim image, the
// Intel N100 of 2026-12-10, Windows). Here Fontconfig knows the system's
// setup where there is one, and the file's own fonts besides: the fallback
// is then one of them, never nothing.
func fontConfig(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	esc := func(s string) string {
		var b strings.Builder
		_ = xml.EscapeText(&b, []byte(filepath.ToSlash(s)))
		return b.String()
	}
	var c strings.Builder
	c.WriteString(`<?xml version="1.0"?>` + "\n" + `<!DOCTYPE fontconfig SYSTEM "urn:fontconfig:fonts.dtd">` + "\n<fontconfig>\n")
	if runtime.GOOS == "windows" {
		if root := os.Getenv("SystemRoot"); root != "" {
			c.WriteString("  <dir>" + esc(filepath.Join(root, "Fonts")) + "</dir>\n")
		}
	} else {
		c.WriteString(`  <include ignore_missing="yes">/etc/fonts/fonts.conf</include>` + "\n")
	}
	c.WriteString("  <dir>" + esc(filepath.Join(abs, transcoding.StyledFonts)) + "</dir>\n")
	c.WriteString("  <cachedir>" + esc(filepath.Join(abs, "fontconfig")) + "</cachedir>\n</fontconfig>\n")
	file := filepath.Join(abs, "fonts.conf")
	if err := os.WriteFile(file, []byte(c.String()), 0o644); err != nil {
		return "", err
	}
	return "FONTCONFIG_FILE=" + file, nil
}

// copyOnce copies a file unless it is there; a link where the system allows.
func copyOnce(from, to string) error {
	if _, err := os.Stat(to); err == nil {
		return nil
	}
	if os.Link(from, to) == nil {
		// Read by the engine, which may run under the media service's account.
		_ = os.Chmod(to, 0o644)
		return nil
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := to + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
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

// styledScriptTest is the smallest script the self-test draws.
const styledScriptTest = "[Script Info]\nScriptType: v4.00+\nPlayResX: 320\nPlayResY: 180\n\n" +
	"[V4+ Styles]\nFormat: Name, Fontname, Fontsize, PrimaryColour, OutlineColour, BorderStyle, Outline, Alignment\n" +
	"Style: Default,Sans,24,&H00FFFFFF,&H00000000,1,2,2\n\n" +
	"[Events]\nFormat: Layer, Start, End, Style, Text\nDialogue: 0,0:00:00.00,0:00:10.00,Default,{\\pos(160,90)}ProtoFlix\n"

// styledWorks tries the ass filter on a test picture: in ProtoFlix's own
// FFmpeg from 2026-12-10 (libass), not in older ones nor most others.
func (e Engine) styledWorks(ctx context.Context) bool {
	dir, err := os.MkdirTemp("", "protoflix-styled")
	if err != nil {
		return false
	}
	defer os.RemoveAll(dir)
	if os.WriteFile(filepath.Join(dir, transcoding.StyledScript), []byte(styledScriptTest), 0o644) != nil ||
		os.Mkdir(filepath.Join(dir, transcoding.StyledFonts), 0o755) != nil {
		return false
	}
	_ = os.Chmod(dir, 0o755)
	return e.selfTestIn(ctx, dir, []string{"-f", "lavfi", "-i", "testsrc2=size=320x180:rate=24", "-frames:v", "3",
		"-vf", "format=yuv420p,ass=f=" + transcoding.StyledScript + ":fontsdir=" + transcoding.StyledFonts}, "-f", "null", "-") == nil
}
