package livetv

import (
	"bufio"
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"
)

/*
 * A small HLS client, for the channels of IPTV playlists (feed.go). It does
 * what FFmpeg's HLS demuxer did with them, and no more:
 *
 *   - a master playlist: the first variant, as FFmpeg gave it (the server maps
 *     0:v:0 and 0:a:0, the streams of the first variant), skipping a variant
 *     whose CODECS are audio only while another has video;
 *   - a live media playlist: start three segments from its end (FFmpeg's
 *     live_start_index), reload it every target duration (half that when it
 *     did not change), take each new segment once, in order; one lost (404,
 *     timeout) is skipped, as FFmpeg skipped it;
 *   - EXT-X-KEY METHOD=AES-128 (the key fetched by the server, IV given or the
 *     media sequence number), EXT-X-MAP (fMP4: the init section once, again when
 *     it changes), EXT-X-BYTERANGE, discontinuities (TS timestamps that jump are
 *     FFmpeg's to mend, as before);
 *   - a VOD playlist (ENDLIST) is read through, then the stream ends.
 *
 *   - a master playlist: the first variant with a picture whose sound is in its
 *     own segments (an EXT-X-MEDIA audio rendition with a URI cannot come
 *     through the one pipe); else the first with a picture, mute;
 *   - low-latency playlists (EXT-X-PART): read by whole segments.
 *
 * Not done (the channel fails, or plays without them): SAMPLE-AES and DRM keys
 * (docs/design/tv-en-direct-par-tube.md says why), separate audio or subtitle
 * renditions when no variant carries its sound.
 */

// hlsKey is the encryption of a run of segments.
type hlsKey struct {
	uri string
	iv  []byte // nil: the segment's media sequence number
	// unsupported: SAMPLE-AES or a DRM system; the segments cannot be read.
	unsupported bool
}

// hlsMap is an init section (EXT-X-MAP).
type hlsMap struct {
	uri string
	rng *byteRange
	key *hlsKey
}

type hlsSegment struct {
	uri  string
	seq  uint64
	rng  *byteRange
	key  *hlsKey
	init *hlsMap
}

// hlsPlaylist is a master playlist (variants) or a media one (segments).
type hlsPlaylist struct {
	variants []string // master: variant addresses, the chosen one first
	target   time.Duration
	segments []hlsSegment
	end      bool
}

// parseHLS reads a playlist; addresses are resolved against base.
func parseHLS(body []byte, base *url.URL) (*hlsPlaylist, error) {
	sc := bufio.NewScanner(bytes.NewReader(body))
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	if !sc.Scan() || !strings.HasPrefix(strings.TrimPrefix(strings.TrimSpace(sc.Text()), "\ufeff"), "#EXTM3U") {
		return nil, errors.New("livetv: not an HLS playlist")
	}
	pl := &hlsPlaylist{target: 6 * time.Second}
	type variant struct {
		uri   string
		audio bool   // its codecs are all audio ones
		group string // its AUDIO group (EXT-X-MEDIA)
	}
	var (
		variants   []variant
		inVariant  bool
		variantAud bool
		variantGrp string
		apart      = map[string]bool{} // AUDIO groups whose sound has its own playlist
		seq        uint64
		key        *hlsKey
		init       *hlsMap
		rng        *byteRange
		lastEnd    = map[string]int64{} // where the previous range of a resource ended
		pendingRng *byteRange
		pendingOff bool // the range had no offset: after the previous one
	)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "#") {
			u, err := resolve(base, line)
			if err != nil {
				return nil, err
			}
			if inVariant {
				variants = append(variants, variant{u, variantAud, variantGrp})
				inVariant = false
				continue
			}
			if pendingRng != nil {
				rng = pendingRng
				if pendingOff {
					rng.offset = lastEnd[u]
				}
				lastEnd[u] = rng.offset + rng.length
				pendingRng = nil
			}
			pl.segments = append(pl.segments, hlsSegment{uri: u, seq: seq, rng: rng, key: key, init: init})
			if len(pl.segments) > 20000 {
				return nil, errors.New("livetv: HLS playlist too long")
			}
			seq++
			rng = nil
			continue
		}
		tag, value, _ := strings.Cut(line, ":")
		switch tag {
		case "#EXT-X-STREAM-INF":
			inVariant = true
			a := attributes(value)
			variantAud, variantGrp = audioOnly(a["CODECS"]), a["AUDIO"]
		case "#EXT-X-MEDIA":
			// A rendition with its own URI is sound the variant does not carry:
			// the pipe takes one stream, so such a variant would play mute.
			if a := attributes(value); strings.EqualFold(a["TYPE"], "AUDIO") && a["URI"] != "" {
				apart[a["GROUP-ID"]] = true
			}
		case "#EXT-X-TARGETDURATION":
			if n, err := strconv.ParseFloat(value, 64); err == nil && n > 0 && n <= 120 {
				pl.target = time.Duration(n * float64(time.Second))
			}
		case "#EXT-X-MEDIA-SEQUENCE":
			n, err := strconv.ParseUint(value, 10, 64)
			if err != nil {
				return nil, errors.New("livetv: invalid HLS media sequence")
			}
			seq = n
		case "#EXT-X-ENDLIST":
			pl.end = true
		case "#EXT-X-BYTERANGE":
			r, hasOff, err := parseByteRange(value)
			if err != nil {
				return nil, err
			}
			pendingRng, pendingOff = r, !hasOff
		case "#EXT-X-KEY":
			k, err := parseKey(attributes(value), base)
			if err != nil {
				return nil, err
			}
			key = k
		case "#EXT-X-MAP":
			a := attributes(value)
			u, err := resolve(base, a["URI"])
			if err != nil || a["URI"] == "" {
				return nil, errors.New("livetv: invalid EXT-X-MAP")
			}
			m := &hlsMap{uri: u, key: key}
			if v, ok := a["BYTERANGE"]; ok {
				r, hasOff, err := parseByteRange(v)
				if err != nil || !hasOff {
					return nil, errors.New("livetv: invalid EXT-X-MAP byte range")
				}
				m.rng = r
			}
			init = m
		}
	}
	if err := sc.Err(); err != nil {
		return nil, errors.New("livetv: unreadable HLS playlist")
	}
	if len(variants) > 0 {
		// The first variant with a picture, its sound in its own segments if
		// one has it; else the first with a picture (mute), else the first.
		chosen, picture := -1, -1
		for i, v := range variants {
			if v.audio {
				continue
			}
			if picture < 0 {
				picture = i
			}
			if v.group == "" || !apart[v.group] {
				chosen = i
				break
			}
		}
		if chosen < 0 {
			chosen = max(picture, 0)
		}
		pl.variants = append([]string{variants[chosen].uri}, func() []string {
			var rest []string
			for i, v := range variants {
				if i != chosen {
					rest = append(rest, v.uri)
				}
			}
			return rest
		}()...)
	}
	return pl, nil
}

// audioOnly: a CODECS list naming only audio codecs. An empty list may be
// anything.
func audioOnly(codecs string) bool {
	if codecs == "" {
		return false
	}
	for _, c := range strings.Split(codecs, ",") {
		c = strings.ToLower(strings.TrimSpace(c))
		if !strings.HasPrefix(c, "mp4a") && !strings.HasPrefix(c, "ac-3") && !strings.HasPrefix(c, "ec-3") &&
			!strings.HasPrefix(c, "opus") && !strings.HasPrefix(c, "flac") && !strings.HasPrefix(c, "mp3") {
			return false
		}
	}
	return true
}

func parseByteRange(v string) (r *byteRange, hasOffset bool, err error) {
	l, o, has := strings.Cut(strings.TrimSpace(v), "@")
	n, err1 := strconv.ParseInt(l, 10, 64)
	var off int64
	var err2 error
	if has {
		off, err2 = strconv.ParseInt(o, 10, 64)
	}
	if err1 != nil || err2 != nil || n <= 0 || off < 0 || n > maxSegmentBytes || off > math.MaxInt64-n {
		return nil, false, errors.New("livetv: invalid HLS byte range")
	}
	return &byteRange{offset: off, length: n}, has, nil
}

func parseKey(a map[string]string, base *url.URL) (*hlsKey, error) {
	method := a["METHOD"]
	if method == "NONE" {
		return nil, nil
	}
	if format := a["KEYFORMAT"]; method != "AES-128" || (format != "" && format != "identity") {
		return &hlsKey{unsupported: true}, nil
	}
	u, err := resolve(base, a["URI"])
	if err != nil || a["URI"] == "" {
		return nil, errors.New("livetv: invalid EXT-X-KEY")
	}
	k := &hlsKey{uri: u}
	if iv := a["IV"]; iv != "" {
		raw := strings.TrimPrefix(strings.TrimPrefix(iv, "0x"), "0X")
		b, err := hex.DecodeString(raw)
		if err != nil || len(b) != aes.BlockSize {
			return nil, errors.New("livetv: invalid EXT-X-KEY IV")
		}
		k.iv = b
	}
	return k, nil
}

// attributes reads an HLS attribute list: NAME=value,NAME="quoted, value".
func attributes(s string) map[string]string {
	out := map[string]string{}
	for s != "" {
		name, rest, ok := strings.Cut(s, "=")
		if !ok {
			break
		}
		name = strings.TrimSpace(name)
		var value string
		if strings.HasPrefix(rest, `"`) {
			end := strings.IndexByte(rest[1:], '"')
			if end < 0 {
				value, rest = rest[1:], ""
			} else {
				value, rest = rest[1:1+end], rest[2+end:]
			}
			_, rest, _ = strings.Cut(rest, ",")
		} else {
			value, rest, _ = strings.Cut(rest, ",")
		}
		out[name] = strings.TrimSpace(value)
		s = rest
	}
	return out
}

// hls follows a playlist read at reqURL (final: where it came from, after
// redirects) and writes its segments into w.
func (f *feeder) hls(ctx context.Context, reqURL string, final *url.URL, body []byte, w io.Writer) error {
	pl, err := parseHLS(body, final)
	if err != nil {
		return err
	}
	if len(pl.variants) > 0 {
		reqURL = pl.variants[0]
		if pl, err = f.playlist(ctx, reqURL); err != nil {
			return err
		}
		if len(pl.variants) > 0 {
			return errors.New("livetv: HLS variant is itself a master playlist")
		}
	}
	return f.follow(ctx, reqURL, pl, w)
}

// playlist fetches and reads a media playlist.
func (f *feeder) playlist(ctx context.Context, u string) (*hlsPlaylist, error) {
	ctx, cancel := context.WithTimeout(ctx, f.limits.Stall)
	defer cancel()
	resp, err := f.get(ctx, u, nil, f.limits.Stall)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := readBounded(resp.Body, maxHLSBytes)
	if err != nil {
		return nil, err
	}
	return parseHLS(body, resp.Request.URL)
}

// hlsState is what a stream remembers between segments.
type hlsState struct {
	keys map[string][]byte
	init *hlsMap // the init section last written
}

// follow takes a media playlist's segments in order, reloading it while it is
// live.
func (f *feeder) follow(ctx context.Context, reqURL string, pl *hlsPlaylist, w io.Writer) error {
	st := &hlsState{keys: map[string][]byte{}}
	var next uint64
	started := false
	target := pl.target
	lastProgress := time.Now()
	fails := 0
	var lastErr error
	for {
		reloaded := time.Now()
		fresh := 0
		if pl != nil {
			target = pl.target
			segs := pl.segments
			if !started && len(segs) > 0 {
				start := 0
				if !pl.end && len(segs) > 3 {
					start = len(segs) - 3
				}
				next, started = segs[start].seq, true
			}
			// Behind the playlist's window: what was missed is gone.
			if len(segs) > 0 && segs[0].seq > next {
				next = segs[0].seq
			}
			for _, s := range segs {
				if s.seq < next {
					continue
				}
				err := f.segment(ctx, st, s, w)
				next, fresh = s.seq+1, fresh+1
				var pe pipeError
				switch {
				case errors.As(err, &pe):
					return err
				case ctx.Err() != nil:
					return ctx.Err()
				case err != nil:
					fails++
					lastErr = err
					if fails >= maxSegmentFails {
						return lastErr
					}
				default:
					fails = 0
					lastProgress = time.Now()
				}
			}
			if pl.end && len(segs) > 0 && next > segs[len(segs)-1].seq {
				return nil // a recording read through
			}
		}
		stuck := f.limits.NoProgress
		if 4*target > stuck {
			stuck = 4 * target
		}
		if time.Since(lastProgress) > stuck {
			if lastErr != nil {
				return lastErr
			}
			return errSourceStalled
		}
		wait := target
		if fresh == 0 {
			wait = target / 2
		}
		if err := sleep(ctx, time.Until(reloaded.Add(wait))); err != nil {
			return err
		}
		var err error
		if pl, err = f.playlist(ctx, reqURL); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			lastErr, pl = err, nil // tried again after a while, up to stuck
		}
	}
}

// segment fetches one segment (and its init section when new), decrypts it
// and writes it.
func (f *feeder) segment(ctx context.Context, st *hlsState, s hlsSegment, w io.Writer) error {
	if s.init != nil && !sameMap(st.init, s.init) {
		data, err := f.fetchOnce(ctx, s.init.uri, s.init.rng, maxInitBytes)
		if err == nil && s.init.key != nil {
			data, err = f.decrypt(ctx, st, s.init.key, s.seq, data)
		}
		if err != nil {
			return err
		}
		if _, err := w.Write(data); err != nil {
			return pipeError{err}
		}
		st.init = s.init
	}
	data, err := f.fetchOnce(ctx, s.uri, s.rng, maxSegmentBytes)
	if err == nil && s.key != nil {
		data, err = f.decrypt(ctx, st, s.key, s.seq, data)
	}
	if err != nil {
		return err
	}
	if _, err := w.Write(data); err != nil {
		return pipeError{err}
	}
	return nil
}

// fetchOnce fetches a segment, once more after a failure that may pass (not a
// 404).
func (f *feeder) fetchOnce(ctx context.Context, u string, rng *byteRange, max int64) ([]byte, error) {
	data, err := f.fetch(ctx, u, rng, max, f.limits.Segment)
	var se statusError
	if err == nil || ctx.Err() != nil || errors.Is(err, errSourceTooBig) || (errors.As(err, &se) && se.permanent()) {
		return data, err
	}
	return f.fetch(ctx, u, rng, max, f.limits.Segment)
}

func sameMap(a, b *hlsMap) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.uri != b.uri || (a.rng == nil) != (b.rng == nil) {
		return false
	}
	return a.rng == nil || *a.rng == *b.rng
}

// decrypt undoes AES-128-CBC with PKCS#7 padding.
func (f *feeder) decrypt(ctx context.Context, st *hlsState, k *hlsKey, seq uint64, data []byte) ([]byte, error) {
	if k.unsupported {
		return nil, errors.New("livetv: HLS encryption not supported (SAMPLE-AES or DRM)")
	}
	key, ok := st.keys[k.uri]
	if !ok {
		var err error
		if key, err = f.fetchOnce(ctx, k.uri, nil, 64); err != nil {
			return nil, err
		}
		if len(key) != 16 {
			return nil, errors.New("livetv: HLS key is not 16 bytes")
		}
		if len(st.keys) >= 16 {
			clear(st.keys) // keys rotate: the old ones are not needed again
		}
		st.keys[k.uri] = key
	}
	iv := k.iv
	if iv == nil {
		iv = make([]byte, aes.BlockSize)
		binary.BigEndian.PutUint64(iv[8:], seq)
	}
	if len(data) == 0 || len(data)%aes.BlockSize != 0 {
		return nil, errors.New("livetv: encrypted HLS segment of a wrong size")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	out := make([]byte, len(data))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(out, data)
	pad := int(out[len(out)-1])
	if pad == 0 || pad > aes.BlockSize || pad > len(out) {
		return nil, errors.New("livetv: HLS segment badly decrypted (wrong key?)")
	}
	for _, b := range out[len(out)-pad:] {
		if int(b) != pad {
			return nil, errors.New("livetv: HLS segment badly decrypted (wrong key?)")
		}
	}
	return out[:len(out)-pad], nil
}
