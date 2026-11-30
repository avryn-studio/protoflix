package remote

import (
	"context"
	"encoding/json"
	"testing"

	"protoflix/server/internal/debrid"
)

type lister struct{ debrid.Provider }

func (lister) Hosters(context.Context) ([]debrid.Hoster, error) {
	return []debrid.Hoster{{Name: "turbobit", Domains: []string{"Turbobit.NET", "www.trbt.cc.", "cc", "a b.net", "évil.fr"}}}, nil
}

type noList struct{ debrid.Provider }

// The server's side through the module's, as on the wire: names come back
// cleaned, and a module without the list says so.
func TestHostersOverTheWire(t *testing.T) {
	over := func(d debrid.Provider) Provider {
		return Provider{Call: func(ctx context.Context, method string, params, result any) error {
			raw, _ := json.Marshal(params)
			out, err := Handle(ctx, d, method, raw)
			if err != nil {
				return err
			}
			b, _ := json.Marshal(out)
			return json.Unmarshal(b, result)
		}}
	}
	hs, err := over(lister{}).Hosters(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(hs) != 1 || len(hs[0].Domains) != 2 || hs[0].Domains[0] != "turbobit.net" || hs[0].Domains[1] != "trbt.cc" {
		t.Fatalf("%+v", hs)
	}
	if _, err := over(noList{}).Hosters(context.Background()); err == nil {
		t.Fatal("a module without the list answered")
	}
}
