// Command awayprobe measures the apps' way home (ADR 0067) from a phone, with the client the apps use: the time
// the way takes to open, a film's first 2 MB, the throughput, a track's start. A bench tool, not shipped; run it
// with adb on the phone, the device's secret, token and the server's key in -dir (engine/ffmpeg/README.md).
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"time"

	"protoflix/server/internal/federation/away"
)

func main() {
	meet := flag.String("meet", "", "meeting point addresses, comma separated")
	dir := flag.String("dir", ".", "folder holding secret, token, key")
	film := flag.String("film", "", "film item id")
	track := flag.String("track", "", "track item id")
	mb := flag.Int("mb", 20, "megabytes for the throughput")
	raw := flag.String("raw", "", "METHOD PATH [BODY]: one request, its timing and error, then stop")
	flag.Parse()
	read := func(n string) string {
		b, err := os.ReadFile(*dir + "/" + n)
		if err != nil {
			fail(err)
		}
		return strings.TrimSpace(string(b))
	}
	secret, token := read("secret"), read("token")
	key, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(read("key"), "ed25519:"))
	if err != nil {
		fail(err)
	}
	var meets []netip.AddrPort
	for _, m := range strings.Split(*meet, ",") {
		meets = append(meets, netip.MustParseAddrPort(m))
	}
	hash := sha256.Sum256([]byte(secret))
	out := map[string]any{"at": time.Now().Format(time.RFC3339)}
	defer func() { b, _ := json.Marshal(out); fmt.Println(string(b)) }()

	began := time.Now()
	c, err := away.Start(away.Config{Meet: meets, SecretHash: hash[:], ServerKey: key})
	if err != nil {
		fail(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, err = c.Connect(ctx)
	out["connect_ms"] = time.Since(began).Milliseconds()
	out["state"] = c.State()
	if err != nil {
		out["error"] = err.Error()
		return
	}
	hc := &http.Client{Timeout: 120 * time.Second, Transport: &http.Transport{DisableCompression: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", fmt.Sprintf("127.0.0.1:%d", c.Port()))
			if err != nil {
				return nil, err
			}
			_, err = conn.Write(c.Preface())
			return conn, err
		}}}
	do := func(method, path, body string, hdr ...string) (ttfb, total time.Duration, n int64, data []byte, err error) {
		t := time.Now()
		req, _ := http.NewRequest(method, "http://protoflix"+path, bytes.NewBufferString(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Origin", "http://protoflix")
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		for i := 0; i+1 < len(hdr); i += 2 {
			req.Header.Set(hdr[i], hdr[i+1])
		}
		res, err := hc.Do(req)
		if err != nil {
			return
		}
		defer res.Body.Close()
		ttfb = time.Since(t)
		if res.StatusCode >= 300 {
			err = fmt.Errorf("%s %s: %d", method, path, res.StatusCode)
			return
		}
		if strings.HasPrefix(res.Header.Get("Content-Type"), "application/json") {
			data, err = io.ReadAll(res.Body)
			n = int64(len(data))
			if err != nil {
				err = fmt.Errorf("%w (status %d, length %d, read %d, te %v, %q)", err, res.StatusCode, res.ContentLength, n, res.TransferEncoding, data)
			}
		} else {
			n, err = io.Copy(io.Discard, res.Body)
		}
		total = time.Since(t)
		return
	}
	ms := func(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

	ttfb, _, _, _, err := do("GET", "/api/v1/server/info", "")
	if err != nil {
		out["error"] = err.Error()
		return
	}
	out["first_request_ms"] = ms(ttfb)
	ttfb, _, _, _, _ = do("GET", "/api/v1/server/info", "")
	out["rtt_ms"] = ms(ttfb)

	if *raw != "" {
		f := strings.SplitN(*raw, " ", 3)
		for len(f) < 3 {
			f = append(f, "")
		}
		ttfb, total, n, data, err := do(f[0], f[1], f[2])
		out["raw"] = map[string]any{"ttfb_ms": ms(ttfb), "ms": ms(total), "bytes": n, "body": string(data), "err": fmt.Sprint(err)}
		return
	}
	caps := `"capabilities":{"profile":"android-mobile","containers":["mp4","fmp4","ts","flac","mkv"],"video":[{"codec":"h264","max_width":3840,"max_height":2160,"bit_depths":[8]}],"audio":[{"codec":"aac","max_channels":6},{"codec":"flac","max_channels":2}]}`
	session := func(item string) (string, string, time.Duration, error) {
		t := time.Now()
		_, _, _, data, err := do("POST", "/api/v1/playback/sessions", `{"item_id":"`+item+`",`+caps+`}`)
		if err != nil {
			return "", "", 0, err
		}
		var s struct {
			ID       string `json:"id"`
			Delivery struct {
				URL string `json:"url"`
			} `json:"delivery"`
		}
		err = json.Unmarshal(data, &s)
		return s.ID, s.Delivery.URL, time.Since(t), err
	}

	if *film != "" {
		t := time.Now()
		id, url, st, err := session(*film)
		if err != nil {
			out["error"] = "film: " + err.Error()
			return
		}
		ttfb, total, n, _, err := do("GET", url, "", "Range", "bytes=0-2097151")
		if err != nil {
			out["error"] = "film: " + err.Error()
			return
		}
		out["film"] = map[string]any{"session_ms": ms(st), "first_byte_ms": ms(ttfb), "first_2mb_ms": ms(total),
			"click_to_2mb_ms": ms(time.Since(t)), "bytes": n}
		want := int64(*mb) << 20
		_, total, n, _, err = do("GET", url, "", "Range", fmt.Sprintf("bytes=2097152-%d", 2097152+want-1))
		if err == nil {
			out["throughput"] = map[string]any{"bytes": n, "ms": ms(total), "mbit_s": float64(n*8) / total.Seconds() / 1e6}
		} else {
			out["throughput_error"] = err.Error()
		}
		do("DELETE", "/api/v1/playback/sessions/"+id, "")
	}
	if *track != "" {
		t := time.Now()
		id, url, st, err := session(*track)
		if err != nil {
			out["error"] = "track: " + err.Error()
			return
		}
		ttfb, total, n, _, err := do("GET", url, "", "Range", "bytes=0-262143")
		if err != nil {
			out["error"] = "track: " + err.Error()
			return
		}
		out["track"] = map[string]any{"session_ms": ms(st), "first_byte_ms": ms(ttfb), "first_256k_ms": ms(total),
			"click_to_256k_ms": ms(time.Since(t)), "bytes": n}
		do("DELETE", "/api/v1/playback/sessions/"+id, "")
	}
}

func fail(err error) { fmt.Fprintln(os.Stderr, err); os.Exit(1) }
