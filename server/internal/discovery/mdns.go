// Package discovery tells clients on the local network where the server is, by multicast DNS,
// so a TV never has to be told an address. It says only that a ProtoFlix server listens at this
// address and port, and only on private networks.
package discovery

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"time"

	"golang.org/x/net/dns/dnsmessage"
	"golang.org/x/net/ipv4"
)

// ServiceType is what clients look for.
const ServiceType = "_protoflix._tcp.local."

const (
	ttl          = 120 // seconds, as RFC 6762 advises for records naming a host
	maxPacket    = 1500
	announceGap  = time.Second
	announceRuns = 2
)

var group = &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}

// Records is what the server says about itself.
type Records struct {
	Instance string // the human name, "ProtoFlix (salon)"
	Host     string // the host name to resolve, without ".local."
	Port     uint16
	// Fingerprint of the installation key (Fingerprint), announced as "fp=…": a client that
	// pinned this server knows at once that another one now holds the address (audit V1, 6.6).
	Fingerprint string
}

func (r Records) txt() []string {
	if r.Fingerprint == "" {
		return []string{"api=v1"}
	}
	return []string{"api=v1", "fp=" + r.Fingerprint}
}

func (r Records) instanceName() string {
	return strings.ReplaceAll(r.Instance, ".", "-") + "." + ServiceType
}
func (r Records) hostName() string { return r.Host + ".local." }

// asks tells whether a query wants this server's records.
func (r Records) asks(q dnsmessage.Question) bool {
	name := strings.ToLower(q.Name.String())
	switch q.Type {
	case dnsmessage.TypePTR, dnsmessage.TypeALL:
		if name == ServiceType || name == "_services._dns-sd._udp.local." {
			return true
		}
	}
	return name == strings.ToLower(r.instanceName()) || name == strings.ToLower(r.hostName())
}

// announcement writes all the records: answers to a query and unsolicited announcements alike.
func (r Records) announcement(ip net.IP) ([]byte, error) {
	ip4 := ip.To4()
	if ip4 == nil {
		return nil, fmt.Errorf("discovery: not an IPv4 address: %v", ip)
	}
	service, err := dnsmessage.NewName(ServiceType)
	if err != nil {
		return nil, err
	}
	instance, err := dnsmessage.NewName(r.instanceName())
	if err != nil {
		return nil, err
	}
	host, err := dnsmessage.NewName(r.hostName())
	if err != nil {
		return nil, err
	}
	head := func(name dnsmessage.Name, t dnsmessage.Type) dnsmessage.ResourceHeader {
		return dnsmessage.ResourceHeader{Name: name, Type: t, Class: dnsmessage.ClassINET, TTL: ttl}
	}
	msg := dnsmessage.Message{
		Header: dnsmessage.Header{Response: true, Authoritative: true},
		Answers: []dnsmessage.Resource{
			{Header: head(service, dnsmessage.TypePTR), Body: &dnsmessage.PTRResource{PTR: instance}},
			{Header: head(instance, dnsmessage.TypeSRV), Body: &dnsmessage.SRVResource{Port: r.Port, Target: host}},
			{Header: head(instance, dnsmessage.TypeTXT), Body: &dnsmessage.TXTResource{TXT: r.txt()}},
			{Header: head(host, dnsmessage.TypeA), Body: &dnsmessage.AResource{A: [4]byte{ip4[0], ip4[1], ip4[2], ip4[3]}}},
		},
	}
	return msg.Pack()
}

// answer returns the reply to a packet, nil when it is none of this server's business.
func (r Records) answer(packet []byte, ip net.IP) []byte {
	var p dnsmessage.Parser
	h, err := p.Start(packet)
	if err != nil || h.Response {
		return nil
	}
	questions, err := p.AllQuestions()
	if err != nil {
		return nil
	}
	for _, q := range questions {
		if r.asks(q) {
			out, err := r.announcement(ip)
			if err != nil {
				return nil
			}
			return out
		}
	}
	return nil
}

// privateIPv4 is the address to announce on an interface, a local one, and its network; or none.
func privateIPv4(ifi net.Interface) *net.IPNet {
	addrs, err := ifi.Addrs()
	if err != nil {
		return nil
	}
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok {
			if ip := n.IP.To4(); ip != nil && ip.IsPrivate() {
				return &net.IPNet{IP: ip, Mask: n.Mask}
			}
		}
	}
	return nil
}

// replyGap: at most one reply a second on a network (RFC 6762 §6), so that a flood of questions does
// not become a flood on the whole network (audit V1, 6.6).
const replyGap = time.Second

// answers says whether a question from from is answered: only from the interface's own network. The
// socket hears every address of the machine: a question from elsewhere (the Internet, on a server with
// a private bridge) would get the server's name and address back, from a spoofed source too.
func answers(local *net.IPNet, from *net.UDPAddr) bool {
	ip := from.IP.To4()
	return ip != nil && local.Contains(ip)
}

// Run answers on every local network until ctx ends. It never fails the server: without a
// usable interface or port, clients simply type the address.
func Run(ctx context.Context, r Records, log *slog.Logger) {
	ifaces, err := net.Interfaces()
	if err != nil {
		log.WarnContext(ctx, "discovery: no interfaces", slog.Any("error", err))
		return
	}
	started := 0
	for _, ifi := range ifaces {
		if ifi.Flags&net.FlagUp == 0 || ifi.Flags&net.FlagMulticast == 0 || ifi.Flags&net.FlagLoopback != 0 {
			continue
		}
		local := privateIPv4(ifi)
		if local == nil {
			continue
		}
		conn, err := net.ListenMulticastUDP("udp4", &ifi, group)
		if err != nil {
			log.WarnContext(ctx, "discovery: interface not used", slog.String("interface", ifi.Name), slog.Any("error", err))
			continue
		}
		started++
		go serve(ctx, conn, ifi, local, r, log)
	}
	if started > 0 {
		log.InfoContext(ctx, "discovery: announcing on the local network", slog.String("service", ServiceType), slog.Int("networks", started))
	}
}

func serve(ctx context.Context, conn *net.UDPConn, ifi net.Interface, local *net.IPNet, r Records, log *slog.Logger) {
	ip := local.IP
	defer conn.Close()
	context.AfterFunc(ctx, func() { conn.Close() })
	out := ipv4.NewPacketConn(conn)
	if err := out.SetMulticastInterface(&ifi); err != nil {
		log.WarnContext(ctx, "discovery: interface not used", slog.String("interface", ifi.Name), slog.Any("error", err))
		return
	}
	_ = out.SetMulticastTTL(255) // RFC 6762: other values are refused by receivers

	go func() {
		for range announceRuns {
			if packet, err := r.announcement(ip); err == nil {
				_, _ = conn.WriteToUDP(packet, group)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(announceGap):
			}
		}
	}()

	buf := make([]byte, maxPacket)
	var last time.Time
	for {
		n, from, err := conn.ReadFromUDP(buf)
		if err != nil {
			return
		}
		if !answers(local, from) {
			continue
		}
		reply := r.answer(buf[:n], ip)
		if reply == nil || time.Since(last) < replyGap {
			continue
		}
		last = time.Now()
		_, _ = conn.WriteToUDP(reply, group)
		if from.Port != group.Port { // a one-shot resolver listens on its own port
			_, _ = conn.WriteToUDP(reply, from)
		}
	}
}
