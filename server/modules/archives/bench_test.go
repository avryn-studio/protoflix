package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"testing"

	"protoflix/server/internal/downloads/archivewire"
	"protoflix/server/internal/modules/protocol"
)

// BenchmarkChannel measures one stored file going through the real protocol:
// the module reading the archive from the server, and handing the file back.
func BenchmarkChannel(b *testing.B) {
	data := bytes.Repeat([]byte("0123456789abcdef"), 4<<20) // 64 MiB
	body := makeRar(rarOpts{}, rfile{name: "a.flac", data: data})
	for _, raw := range []bool{false, true} {
		chunk := archivewire.MaxChunk
		name := "json"
		if raw {
			name = "binary"
		}
		b.Run(name, func(b *testing.B) {
			srv, mod := net.Pipe()
			defer srv.Close()
			defer mod.Close()
			ctx := context.Background()
			server := protocol.NewServerPeer(srv, func(_ context.Context, _ string, params json.RawMessage) (any, error) {
				var in archivewire.SourceRequest
				_ = json.Unmarshal(params, &in)
				end := min(in.Offset+int64(in.Length), int64(len(body)))
				if in.Offset >= end {
					return archivewire.SourceResult{}, nil
				}
				return archivewire.SourceResult{Data: body[in.Offset:end]}, nil
			})
			m := &module{}
			m.a = newArchives(m.fetch)
			p := protocol.NewPeer(mod, func(ctx context.Context, method string, params json.RawMessage) (any, error) {
				return m.HandleCall(ctx, method, params)
			})
			m.peer.Store(p)
			if raw {
				server.AllowBinary()
				p.AllowBinary()
			}
			go server.Run(ctx)
			go p.Run(ctx)
			b.SetBytes(int64(len(data)))
			b.ResetTimer()
			for range b.N {
				ar := archivewire.Archive{Ref: "r", Size: int64(len(body))}
				var off int64
				for {
					var res archivewire.ReadResult
					if err := server.Call(ctx, archivewire.MethodRead, archivewire.ReadRequest{Archive: ar, Index: 0, Offset: off, Max: chunk}, &res); err != nil {
						b.Fatal(err)
					}
					off += int64(len(res.Data))
					if res.EOF {
						break
					}
				}
				if off != int64(len(data)) {
					b.Fatalf("%d bytes", off)
				}
				m.a.close("r")
			}
		})
	}
}
