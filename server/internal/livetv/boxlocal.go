package livetv

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"protoflix/server/internal/livetv/freebox"
)

/*
 * The box's name resolves to an IPv6 address first, then to a public IPv4 one.
 * Reached by either, the box sends the picture from that public address, which
 * a firewall trusting only the local network refuses (measured on a Freebox v8:
 * nothing arrives, tv_stream_no_data). Reached by its address on the local
 * network, it sends from that address, and the picture arrives with no rule to
 * add. So the stream is asked of the box at its local address when the machine's
 * gateway proves to be the box; otherwise the URL stays as it was.
 */

// localBoxInput returns input with the box's name replaced by its local address, when find knows it.
func localBoxInput(ctx context.Context, input string, find func(context.Context) (netip.Addr, bool)) string {
	u, err := url.Parse(input)
	if err != nil || u.Scheme != "rtsp" || u.Port() != "" || !strings.EqualFold(u.Hostname(), freebox.DefaultHost) {
		return input
	}
	addr, ok := find(ctx)
	if !ok {
		return input
	}
	u.Host = addr.String()
	return u.String()
}

// findLocalBox looks at this machine's default gateway and asks it whether it is the box.
func findLocalBox(ctx context.Context) (netip.Addr, bool) {
	table, err := os.Open("/proc/net/route")
	if err != nil {
		return netip.Addr{}, false // not Linux: the URL stays as it was
	}
	defer table.Close()
	gateway, ok := gatewayIn(bufio.NewScanner(table))
	if !ok || !gateway.IsPrivate() {
		return netip.Addr{}, false
	}
	if !answersAsBox(ctx, gateway) {
		return netip.Addr{}, false
	}
	return gateway, true
}

// gatewayIn reads the IPv4 default route of the lowest metric from the format of /proc/net/route.
func gatewayIn(scan *bufio.Scanner) (netip.Addr, bool) {
	const rtfGateway = 0x2
	var best netip.Addr
	bestMetric := -1
	for scan.Scan() {
		f := strings.Fields(scan.Text())
		if len(f) < 7 || f[1] != "00000000" {
			continue
		}
		flags, err := strconv.ParseUint(f[3], 16, 32)
		if err != nil || flags&rtfGateway == 0 {
			continue
		}
		metric, err := strconv.Atoi(f[6])
		if err != nil {
			continue
		}
		raw, err := hex.DecodeString(f[2])
		if err != nil || len(raw) != 4 {
			continue
		}
		var ip [4]byte
		binary.BigEndian.PutUint32(ip[:], binary.LittleEndian.Uint32(raw))
		if bestMetric < 0 || metric < bestMetric {
			best, bestMetric = netip.AddrFrom4(ip), metric
		}
	}
	return best, bestMetric >= 0
}

// answersAsBox reads the unauthenticated /api_version of a Freebox.
func answersAsBox(ctx context.Context, addr netip.Addr) bool {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr.String()+"/api_version", nil)
	if err != nil {
		return false
	}
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	var info struct {
		BoxModel string `json:"box_model"`
	}
	if json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 64<<10)).Decode(&info) != nil {
		return false
	}
	return strings.HasPrefix(info.BoxModel, "fbx")
}
