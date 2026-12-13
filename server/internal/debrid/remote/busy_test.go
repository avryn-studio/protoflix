package remote

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"protoflix/server/internal/debrid"
	"protoflix/server/internal/modules/protocol"
)

type quotaBusy struct{ debrid.Provider }

func (quotaBusy) Hosters(context.Context) ([]debrid.Hoster, error) {
	return []debrid.Hoster{{Name: "a", Domains: []string{"a.example"}, Quota: &debrid.Quota{BytesPerDay: 80e9}},
		{Name: "b", Domains: []string{"b.example"}, Quota: &debrid.Quota{Unlimited: true}}, {Name: "c", Domains: []string{"c.example"}}}, nil
}

func (quotaBusy) Unlock(context.Context, string, string) (string, error) {
	return "", &debrid.Error{Code: debrid.CodeUnavailable, Reason: debrid.ReasonHostBusy, Msg: "no room"}
}

func TestQuotaAndReasonOverTheWire(t *testing.T) {
	p := Provider{Call: func(ctx context.Context, method string, params, result any) error {
		raw, _ := json.Marshal(params)
		out, err := Handle(ctx, quotaBusy{}, method, raw)
		if err != nil {
			var e *protocol.Error
			if !errors.As(err, &e) {
				t.Fatal(err)
			}
			b, _ := json.Marshal(e)
			back := &protocol.Error{}
			_ = json.Unmarshal(b, back)
			return back
		}
		b, _ := json.Marshal(out)
		return json.Unmarshal(b, result)
	}}
	hs, err := p.Hosters(context.Background())
	if err != nil || len(hs) != 3 || hs[0].Quota.BytesPerDay != 80e9 || !hs[1].Quota.Unlimited || hs[2].Quota != nil {
		t.Fatalf("%+v %v", hs, err)
	}
	_, err = p.Unlock(context.Background(), "t", "l")
	if !debrid.HostBusy(err) || debrid.CodeOf(err) != debrid.CodeUnavailable {
		t.Fatalf("%v", err)
	}
	if (&quota{BytesPerDay: -1}).port() != nil || (&quota{}).port() != nil {
		t.Error("a quota that says nothing is kept")
	}
}
