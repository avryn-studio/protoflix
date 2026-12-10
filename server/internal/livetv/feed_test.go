package livetv

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

var testFeedLimits = feedLimits{
	Stall:      300 * time.Millisecond,
	Segment:    2 * time.Second,
	NoProgress: time.Second,
	Retry:      []time.Duration{10 * time.Millisecond, 10 * time.Millisecond, 10 * time.Millisecond},
}

func testFeeder() *feeder {
	return &feeder{client: PublicHTTPClient(0, true), limits: testFeedLimits}
}

func feedAll(t *testing.T, f *feeder, src string) ([]byte, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var out bytes.Buffer
	err := f.run(ctx, src, &out)
	return out.Bytes(), err
}

func seg(name string) []byte { return []byte("<" + name + ">") }

// A progressive stream (MPEG-TS over HTTP) is copied as it comes, to its end.
func TestFeedProgressive(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ua := r.Header.Get("User-Agent"); !strings.HasPrefix(ua, "Lavf/") {
			t.Errorf("user agent %q", ua)
		}
		w.Header().Set("Content-Type", "video/mp2t")
		for i := range 5 {
			fmt.Fprintf(w, "<ts%d>", i)
			w.(http.Flusher).Flush()
		}
	}))
	defer srv.Close()
	got, err := feedAll(t, testFeeder(), srv.URL+"/live.ts")
	if err != nil || string(got) != "<ts0><ts1><ts2><ts3><ts4>" {
		t.Fatalf("got %q, %v", got, err)
	}
}

// A connection lost in the middle is opened again, as FFmpeg's -reconnect did.
func TestFeedProgressiveReconnects(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		n := calls
		mu.Unlock()
		if n == 1 {
			w.Header().Set("Content-Length", "100") // promises more than it sends
			_, _ = w.Write([]byte("<a>"))
			w.(http.Flusher).Flush()
			conn, _, _ := w.(http.Hijacker).Hijack()
			conn.Close()
			return
		}
		_, _ = w.Write([]byte("<b>"))
	}))
	defer srv.Close()
	got, err := feedAll(t, testFeeder(), srv.URL+"/live.ts")
	if err != nil || string(got) != "<a><b>" {
		t.Fatalf("got %q, %v", got, err)
	}
}

// A server that stops sending is dropped, then given up after the retries.
func TestFeedProgressiveStalls(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<x>"))
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	start := time.Now()
	got, err := feedAll(t, testFeeder(), srv.URL+"/live.ts")
	if !errors.Is(err, errSourceStalled) || !strings.HasPrefix(string(got), "<x>") {
		t.Fatalf("got %q, %v", got, err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("took %v", d)
	}
}

// A slow server that keeps sending is not a stalled one.
func TestFeedSlowButAlive(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for range 8 {
			_, _ = w.Write([]byte("."))
			w.(http.Flusher).Flush()
			time.Sleep(100 * time.Millisecond) // under Stall, 800 ms in all: more than Stall
		}
	}))
	defer srv.Close()
	got, err := feedAll(t, testFeeder(), srv.URL+"/live.ts")
	if err != nil || string(got) != "........" {
		t.Fatalf("got %q, %v", got, err)
	}
}

// liveHLS is a live playlist whose window moves by one segment at each
// reload, until it ends.
type liveHLS struct {
	mu      sync.Mutex
	reloads int
	last    int // last segment number; the stream ends there
	window  int
	missing map[int]bool // segments answered 404
	slow    map[int]bool // segments that never come
	got     map[string]int
}

func (l *liveHLS) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.got == nil {
		l.got = map[string]int{}
	}
	l.got[r.URL.Path]++
	if r.URL.Path == "/live.m3u8" {
		newest := min(l.window-1+l.reloads, l.last)
		l.reloads++
		first := max(0, newest-l.window+1)
		var b strings.Builder
		fmt.Fprintf(&b, "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:0.05\n#EXT-X-MEDIA-SEQUENCE:%d\n", first)
		for i := first; i <= newest; i++ {
			fmt.Fprintf(&b, "#EXTINF:0.05,\ns%d.ts\n", i)
		}
		if newest == l.last {
			b.WriteString("#EXT-X-ENDLIST\n")
		}
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		_, _ = w.Write([]byte(b.String()))
		return
	}
	var n int
	if _, err := fmt.Sscanf(r.URL.Path, "/s%d.ts", &n); err != nil || l.missing[n] {
		http.NotFound(w, r)
		return
	}
	if l.slow[n] {
		l.mu.Unlock()
		<-r.Context().Done()
		l.mu.Lock()
		return
	}
	_, _ = w.Write(seg(fmt.Sprint(n)))
}

func want(from, to int, skip ...int) string {
	var b strings.Builder
	for i := from; i <= to; i++ {
		skipped := false
		for _, s := range skip {
			skipped = skipped || s == i
		}
		if !skipped {
			b.Write(seg(fmt.Sprint(i)))
		}
	}
	return b.String()
}

// A live playlist: start three segments from its end, then each new segment
// once, in order, until the stream ends.
func TestFeedHLSLiveWindow(t *testing.T) {
	l := &liveHLS{window: 6, last: 12}
	srv := httptest.NewServer(l)
	defer srv.Close()
	got, err := feedAll(t, testFeeder(), srv.URL+"/live.m3u8")
	if err != nil || string(got) != want(3, 12) {
		t.Fatalf("got %q, %v", got, err)
	}
	for p, n := range l.got {
		if p != "/live.m3u8" && n != 1 {
			t.Errorf("%s fetched %d times", p, n)
		}
	}
}

// A segment lost (404) is skipped, the stream goes on; one that never comes
// is dropped after the stall delay.
func TestFeedHLSLostSegments(t *testing.T) {
	l := &liveHLS{window: 4, last: 9, missing: map[int]bool{5: true}, slow: map[int]bool{7: true}}
	srv := httptest.NewServer(l)
	defer srv.Close()
	got, err := feedAll(t, testFeeder(), srv.URL+"/live.m3u8")
	if err != nil || string(got) != want(1, 9, 5, 7) {
		t.Fatalf("got %q, %v", got, err)
	}
	if l.got["/s5.ts"] != 1 {
		t.Errorf("a 404 was asked %d times", l.got["/s5.ts"])
	}
}

// A playlist that stops moving ends the stream.
func TestFeedHLSStuck(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".m3u8") {
			_, _ = w.Write([]byte("#EXTM3U\n#EXT-X-TARGETDURATION:0.05\n#EXTINF:0.05,\na.ts\n"))
			return
		}
		_, _ = w.Write([]byte("<a>"))
	}))
	defer srv.Close()
	got, err := feedAll(t, testFeeder(), srv.URL+"/x.m3u8")
	if !errors.Is(err, errSourceStalled) || string(got) != "<a>" {
		t.Fatalf("got %q, %v", got, err)
	}
}

// A master playlist: its first variant with video, relative addresses
// resolved where the playlist came from (after a redirect).
func TestFeedHLSMasterPlaylist(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/channel":
			http.Redirect(w, r, "/cdn/master.m3u8", http.StatusFound)
		case "/cdn/master.m3u8":
			_, _ = w.Write([]byte("#EXTM3U\n" +
				"#EXT-X-STREAM-INF:BANDWIDTH=64000,CODECS=\"mp4a.40.2\"\naudio/index.m3u8\n" +
				"#EXT-X-I-FRAME-STREAM-INF:BANDWIDTH=10000,URI=\"iframes.m3u8\"\n" +
				"#EXT-X-STREAM-INF:BANDWIDTH=800000,CODECS=\"avc1.4d401f,mp4a.40.2\",RESOLUTION=640x360\nlow/index.m3u8\n" +
				"#EXT-X-STREAM-INF:BANDWIDTH=5000000,CODECS=\"avc1.640028,mp4a.40.2\"\nhigh/index.m3u8\n"))
		case "/cdn/low/index.m3u8":
			_, _ = w.Write([]byte("#EXTM3U\n#EXT-X-TARGETDURATION:2\n#EXTINF:2,\na.ts\n#EXTINF:2,\nb.ts\n#EXT-X-ENDLIST\n"))
		case "/cdn/low/a.ts", "/cdn/low/b.ts":
			_, _ = w.Write([]byte("<" + r.URL.Path + ">"))
		default:
			t.Errorf("asked %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	got, err := feedAll(t, testFeeder(), srv.URL+"/channel")
	if err != nil || string(got) != "</cdn/low/a.ts></cdn/low/b.ts>" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func encrypt(t *testing.T, key, iv, plain []byte) []byte {
	t.Helper()
	pad := aes.BlockSize - len(plain)%aes.BlockSize
	plain = append(append([]byte{}, plain...), bytes.Repeat([]byte{byte(pad)}, pad)...)
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]byte, len(plain))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(out, plain)
	return out
}

// AES-128: the key fetched by the server once, the IV given or the media
// sequence number; then a key rotation and plain segments again.
func TestFeedHLSAES128(t *testing.T) {
	key1 := []byte("0123456789abcdef")
	key2 := []byte("fedcba9876543210")
	iv := bytes.Repeat([]byte{0x42}, 16)
	seqIV := func(n uint64) []byte {
		b := make([]byte, 16)
		binary.BigEndian.PutUint64(b[8:], n)
		return b
	}
	plain := map[string][]byte{"s7": bytes.Repeat([]byte("seven"), 40), "s8": []byte("eight"), "s9": []byte("nine-sixteen-byt"), "s10": []byte("ten")}
	body := map[string][]byte{
		"/s7.ts":  encrypt(t, key1, iv, plain["s7"]),
		"/s8.ts":  encrypt(t, key1, seqIV(8), plain["s8"]),
		"/s9.ts":  encrypt(t, key2, seqIV(9), plain["s9"]),
		"/s10.ts": plain["s10"],
	}
	var mu sync.Mutex
	keys := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/enc.m3u8":
			_, _ = w.Write([]byte("#EXTM3U\n#EXT-X-TARGETDURATION:4\n#EXT-X-MEDIA-SEQUENCE:7\n" +
				"#EXT-X-KEY:METHOD=AES-128,URI=\"/keys/1\",IV=0x42424242424242424242424242424242\n#EXTINF:4,\ns7.ts\n" +
				"#EXT-X-KEY:METHOD=AES-128,URI=\"/keys/1\"\n#EXTINF:4,\ns8.ts\n" +
				"#EXT-X-KEY:METHOD=AES-128,URI=\"../keys/2\",KEYFORMAT=\"identity\"\n#EXTINF:4,\ns9.ts\n" +
				"#EXT-X-KEY:METHOD=NONE\n#EXTINF:4,\ns10.ts\n#EXT-X-ENDLIST\n"))
		case "/keys/1", "/keys/2":
			mu.Lock()
			keys[r.URL.Path]++
			mu.Unlock()
			if r.URL.Path == "/keys/1" {
				_, _ = w.Write(key1)
			} else {
				_, _ = w.Write(key2)
			}
		default:
			if b, ok := body[r.URL.Path]; ok {
				_, _ = w.Write(b)
				return
			}
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	got, err := feedAll(t, testFeeder(), srv.URL+"/enc.m3u8")
	wantOut := string(plain["s7"]) + string(plain["s8"]) + string(plain["s9"]) + string(plain["s10"])
	if err != nil || string(got) != wantOut {
		t.Fatalf("got %q, %v", got, err)
	}
	if keys["/keys/1"] != 1 || keys["/keys/2"] != 1 {
		t.Errorf("keys fetched %v", keys)
	}
}

// A wrong key does not pass garbage on: the segment is dropped.
func TestFeedHLSWrongKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/e.m3u8":
			_, _ = w.Write([]byte("#EXTM3U\n#EXT-X-KEY:METHOD=AES-128,URI=\"k\"\n#EXTINF:1,\na.ts\n#EXT-X-KEY:METHOD=SAMPLE-AES,URI=\"k\"\n#EXTINF:1,\nb.ts\n#EXT-X-ENDLIST\n"))
		case "/k":
			_, _ = w.Write([]byte("0123456789abcdef"))
		default:
			_, _ = w.Write(encrypt(t, []byte("not the right key"[:16]), make([]byte, 16), []byte("secret")))
		}
	}))
	defer srv.Close()
	got, err := feedAll(t, testFeeder(), srv.URL+"/e.m3u8")
	if err != nil || len(got) != 0 {
		t.Fatalf("got %q, %v", got, err)
	}
}

// fMP4: the init section (EXT-X-MAP) first, once, again when it changes; byte
// ranges asked as such.
func TestFeedHLSFragmentedMP4(t *testing.T) {
	whole := []byte("0123456789ABCDEFGHIJ")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v.m3u8":
			_, _ = w.Write([]byte("#EXTM3U\n#EXT-X-VERSION:7\n#EXT-X-TARGETDURATION:2\n#EXT-X-PLAYLIST-TYPE:VOD\n" +
				"#EXT-X-MAP:URI=\"init.mp4\"\n#EXTINF:2,\nf1.m4s\n#EXTINF:2,\nf2.m4s\n" +
				"#EXT-X-DISCONTINUITY\n#EXT-X-MAP:URI=\"all.mp4\",BYTERANGE=\"4@0\"\n" +
				"#EXT-X-BYTERANGE:6@4\n#EXTINF:2,\nall.mp4\n#EXT-X-BYTERANGE:5\n#EXTINF:2,\nall.mp4\n#EXT-X-ENDLIST\n"))
		case "/init.mp4":
			_, _ = w.Write([]byte("[init]"))
		case "/f1.m4s", "/f2.m4s":
			_, _ = w.Write([]byte("[" + r.URL.Path[1:3] + "]"))
		case "/all.mp4":
			http.ServeContent(w, r, "all.mp4", time.Time{}, bytes.NewReader(whole))
		}
	}))
	defer srv.Close()
	got, err := feedAll(t, testFeeder(), srv.URL+"/v.m3u8")
	if err != nil || string(got) != "[init][f1][f2]"+"0123"+"456789"+"ABCDE" {
		t.Fatalf("got %q, %v", got, err)
	}
}

// Every request of the fetch follows the address policy: without the local
// network, a stream on it is refused, as are the segments a public playlist
// would point there.
func TestFeedRefusesTheLocalNetwork(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("secret"))
	}))
	defer srv.Close()
	f := newFeeder(false)
	f.limits = testFeedLimits
	got, err := feedAll(t, f, srv.URL+"/live.ts")
	if err == nil || len(got) != 0 {
		t.Fatalf("got %q, %v", got, err)
	}
	pl, err := parseHLS([]byte("#EXTM3U\n#EXTINF:1,\nhttp://127.0.0.1:1/a.ts\n"), mustURL("http://example.org/x.m3u8"))
	if err != nil || len(pl.segments) != 1 {
		t.Fatal(err)
	}
	if _, err := f.fetch(context.Background(), pl.segments[0].uri, nil, 10, time.Second); err == nil {
		t.Fatal("segment on the loopback fetched")
	}
}

func mustURL(s string) *url.URL {
	u, err := url.Parse(s)
	if err != nil {
		panic(err)
	}
	return u
}

func TestParseHLS(t *testing.T) {
	base := mustURL("https://cdn.example.org/live/ch1/index.m3u8?token=abc")
	pl, err := parseHLS([]byte("\ufeff#EXTM3U\r\n#EXT-X-TARGETDURATION:4\r\n#EXT-X-MEDIA-SEQUENCE:100\r\n"+
		"#EXT-X-KEY:METHOD=AES-128,URI=\"key?id=1,2\",IV=0X000102030405060708090a0b0c0d0e0f\r\n"+
		"#EXTINF:4.0,title, with comma\r\nseg100.ts?token=abc\r\n#EXTINF:4,\n/abs/seg101.ts\n"), base)
	if err != nil {
		t.Fatal(err)
	}
	if pl.target != 4*time.Second || len(pl.segments) != 2 || pl.end {
		t.Fatalf("%+v", pl)
	}
	s := pl.segments[0]
	if s.seq != 100 || s.uri != "https://cdn.example.org/live/ch1/seg100.ts?token=abc" || s.key == nil ||
		s.key.uri != "https://cdn.example.org/live/ch1/key?id=1,2" || s.key.iv[15] != 0x0f {
		t.Fatalf("%+v %+v", s, s.key)
	}
	if pl.segments[1].seq != 101 || pl.segments[1].uri != "https://cdn.example.org/abs/seg101.ts" {
		t.Fatalf("%+v", pl.segments[1])
	}
	for _, bad := range []string{
		"not a playlist",
		"#EXTM3U\n#EXTINF:1,\nfile:///etc/passwd\n",
		"#EXTM3U\n#EXT-X-KEY:METHOD=AES-128,URI=\"file:///k\"\n",
		"#EXTM3U\n#EXT-X-MAP:URI=\"data:,x\"\n",
		"#EXTM3U\n#EXT-X-BYTERANGE:-5@0\n",
	} {
		if _, err := parseHLS([]byte(bad), base); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

// A master playlist whose first variants take their sound from a separate
// rendition (EXT-X-MEDIA with a URI): the pipe carries one stream, so the
// variant with its sound in its own segments is taken. Without one, the first
// with a picture, mute rather than nothing.
func TestParseHLSPrefersSoundInTheSegments(t *testing.T) {
	base := mustURL("https://cdn.example.org/live/master.m3u8")
	pl, err := parseHLS([]byte("#EXTM3U\n"+
		"#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID=\"aac\",NAME=\"Français\",DEFAULT=YES,URI=\"audio.m3u8\"\n"+
		"#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID=\"in\",NAME=\"Main\",DEFAULT=YES\n"+
		"#EXT-X-STREAM-INF:BANDWIDTH=128000,CODECS=\"mp4a.40.2\"\naudio-only.m3u8\n"+
		"#EXT-X-STREAM-INF:BANDWIDTH=6000000,CODECS=\"avc1.640028\",AUDIO=\"aac\"\nvideo-apart.m3u8\n"+
		"#EXT-X-STREAM-INF:BANDWIDTH=6000000,CODECS=\"avc1.640028,mp4a.40.2\",AUDIO=\"in\"\nmuxed.m3u8\n"), base)
	if err != nil || len(pl.variants) != 3 || pl.variants[0] != "https://cdn.example.org/live/muxed.m3u8" {
		t.Fatalf("%v %v", pl.variants, err)
	}
	pl, err = parseHLS([]byte("#EXTM3U\n"+
		"#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID=\"aac\",NAME=\"Français\",URI=\"audio.m3u8\"\n"+
		"#EXT-X-STREAM-INF:BANDWIDTH=128000,CODECS=\"mp4a.40.2\"\naudio-only.m3u8\n"+
		"#EXT-X-STREAM-INF:BANDWIDTH=6000000,AUDIO=\"aac\"\nvideo-apart.m3u8\n"), base)
	if err != nil || pl.variants[0] != "https://cdn.example.org/live/video-apart.m3u8" {
		t.Fatalf("%v %v", pl.variants, err)
	}
}

// A low-latency playlist (EXT-X-PART, preload hints) is read by its whole
// segments: the parts of the segment still being made are not taken.
func TestParseHLSLowLatencyByWholeSegments(t *testing.T) {
	base := mustURL("https://cdn.example.org/live/ll.m3u8")
	pl, err := parseHLS([]byte("#EXTM3U\n#EXT-X-VERSION:9\n#EXT-X-TARGETDURATION:4\n"+
		"#EXT-X-SERVER-CONTROL:CAN-BLOCK-RELOAD=YES,PART-HOLD-BACK=1.0\n#EXT-X-PART-INF:PART-TARGET=0.33334\n#EXT-X-MEDIA-SEQUENCE:266\n"+
		"#EXT-X-PART:DURATION=0.33334,URI=\"seg266.0.ts\",INDEPENDENT=YES\n#EXT-X-PART:DURATION=0.33334,URI=\"seg266.1.ts\"\n"+
		"#EXTINF:4.0,\nseg266.ts\n#EXTINF:4.0,\nseg267.ts\n"+
		"#EXT-X-PART:DURATION=0.33334,URI=\"seg268.0.ts\",INDEPENDENT=YES\n"+
		"#EXT-X-PRELOAD-HINT:TYPE=PART,URI=\"seg268.1.ts\"\n"+
		"#EXT-X-RENDITION-REPORT:URI=\"../alt/ll.m3u8\",LAST-MSN=267,LAST-PART=0\n"), base)
	if err != nil || len(pl.segments) != 2 || pl.segments[0].uri != "https://cdn.example.org/live/seg266.ts" ||
		pl.segments[0].seq != 266 || pl.segments[1].seq != 267 || pl.target != 4*time.Second {
		t.Fatalf("%+v %v", pl, err)
	}
}

// slowWriter is an FFmpeg that takes its time.
type slowWriter struct {
	bytes.Buffer
	pause time.Duration
}

func (w *slowWriter) Write(p []byte) (int, error) {
	time.Sleep(w.pause)
	return w.Buffer.Write(p)
}

// Time spent writing into a slow FFmpeg is not the source stalling.
func TestFeedSlowConsumerIsNoStall(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for range 3 {
			_, _ = w.Write([]byte("<chunk>"))
			w.(http.Flusher).Flush()
		}
	}))
	defer srv.Close()
	out := &slowWriter{pause: 2 * testFeedLimits.Stall}
	if err := testFeeder().run(context.Background(), srv.URL+"/live.ts", out); err != nil || out.String() != "<chunk><chunk><chunk>" {
		t.Fatalf("got %q, %v", out.String(), err)
	}
}

// A file of known size cut in the middle resumes where it stopped.
func TestFeedProgressiveResumesByRange(t *testing.T) {
	whole := []byte("0123456789abcdefghij")
	var mu sync.Mutex
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		n := calls
		mu.Unlock()
		if n == 1 {
			w.Header().Set("Accept-Ranges", "bytes")
			w.Header().Set("Content-Length", fmt.Sprint(len(whole)))
			_, _ = w.Write(whole[:7])
			w.(http.Flusher).Flush()
			conn, _, _ := w.(http.Hijacker).Hijack()
			conn.Close()
			return
		}
		if got := r.Header.Get("Range"); got != "bytes=7-19" {
			t.Errorf("range %q", got)
		}
		http.ServeContent(w, r, "f.ts", time.Time{}, bytes.NewReader(whole))
	}))
	defer srv.Close()
	got, err := feedAll(t, testFeeder(), srv.URL+"/f.ts")
	if err != nil || string(got) != string(whole) {
		t.Fatalf("got %q, %v", got, err)
	}
}
