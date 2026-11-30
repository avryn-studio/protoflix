package freebox

import (
	"encoding/json"
	"testing"
)

func TestLineupKeepsWatchableChannels(t *testing.T) {
	var bq []BouquetEntry
	err := json.Unmarshal([]byte(`[
	 {"number":1,"uuid":"uuid-webtv-612","pub_service":false,"available":true,"streams":[],"sub_number":0},
	 {"number":2,"uuid":"uuid-webtv-201","pub_service":true,"available":true,"sub_number":0,"streams":[
	   {"rtsp":"rtsp://mafreebox.freebox.fr/fbxtv_pub/stream?namespace=1&service=201","quality":"auto"},
	   {"rtsp":"rtsp://mafreebox.freebox.fr/fbxtv_pub/stream?namespace=1&service=201&flavour=hd","quality":"hd"}]},
	 {"number":3,"uuid":"uuid-webtv-1","pub_service":true,"available":true,"sub_number":2,"streams":[{"rtsp":"rtsp://mafreebox.freebox.fr/x?service=1","quality":"hd"}]},
	 {"number":3,"uuid":"uuid-webtv-2","pub_service":true,"available":true,"sub_number":0,"streams":[{"rtsp":"rtsp://mafreebox.freebox.fr/x?service=2","quality":"hd"}]},
	 {"number":40,"uuid":"uuid-webtv-40","pub_service":true,"available":false,"sub_number":0,"streams":[{"rtsp":"rtsp://mafreebox.freebox.fr/x?service=40","quality":"hd"}]},
	 {"number":50,"uuid":"uuid-webtv-50","pub_service":true,"available":true,"sub_number":0,"streams":[{"rtsp":"rtsp://evil.example/x?service=50","quality":"hd"}]}
	]`), &bq)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]TVChannel{
		"uuid-webtv-612": {Name: "TF1"}, "uuid-webtv-201": {Name: "France 2"},
		"uuid-webtv-1": {Name: "France 3 Alpes"}, "uuid-webtv-2": {Name: "France 3"},
		"uuid-webtv-40": {Name: "Payante"}, "uuid-webtv-50": {Name: "Ailleurs"},
	}
	chs, missing := Lineup(bq, names, "192.168.1.254")
	if len(chs) != 2 || chs[0].Name != "France 2" || chs[1].Name != "France 3" {
		t.Fatalf("lineup = %+v", chs)
	}
	if chs[0].Variants[0].Quality != "hd" || chs[0].Service != "201" {
		t.Fatalf("france 2 = %+v", chs[0])
	}
	if len(missing) != 1 || missing[0] != "TF1" {
		t.Fatalf("not multiposte = %v", missing)
	}
}

func TestLogoRejectsOddIDs(t *testing.T) {
	c, _ := New(Options{AppID: "x"})
	for _, bad := range []string{"../etc", "uuid-webtv-1/../x", "uuid-webtv-"} {
		if _, err := c.Logo(t.Context(), bad); err != ErrNoLogo {
			t.Errorf("%q: %v", bad, err)
		}
	}
}
