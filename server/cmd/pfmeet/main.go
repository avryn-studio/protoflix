// Command pfmeet is the meeting point of linked ProtoFlix servers that
// neither can reach (ADR 0052): UDP, in memory, nothing written.
//
//	pfmeet -addr :7845
package main

import (
	"context"
	"flag"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"protoflix/server/internal/federation/meet"
)

func main() {
	addr := flag.String("addr", ":7845", "UDP address to listen on")
	flag.Parse()
	ua, err := net.ResolveUDPAddr("udp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	conn, err := net.ListenUDP("udp", ua)
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	s := meet.NewServer()
	// Counts only, once an hour: no token, no address.
	go func() {
		t := time.NewTicker(time.Hour)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				tokens, addrs := s.Size()
				log.Printf("pfmeet: %d tokens, %d addresses", tokens, addrs)
			}
		}
	}()
	log.Printf("pfmeet: listening on %s/udp", conn.LocalAddr())
	if err := s.Serve(ctx, conn); err != nil {
		log.Fatal(err)
	}
}
