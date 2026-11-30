package id

import (
	"errors"
	"regexp"
	"testing"
	"time"
)

var publicForm = regexp.MustCompile(`^[a-z]{3}_[0-9A-HJKMNP-TV-Z]{26}$`) // same as api/openapi.yaml

func TestVersionVariantAndTime(t *testing.T) {
	at := time.Date(2026, 11, 5, 14, 58, 0, 123_000_000, time.UTC)
	u := NewAt(at)
	if u[6]>>4 != 7 {
		t.Errorf("version nibble = %x", u[6]>>4)
	}
	if u[8]>>6 != 0b10 {
		t.Errorf("variant bits = %b", u[8]>>6)
	}
	if !u.Time().Equal(at) {
		t.Errorf("Time() = %v, want %v", u.Time(), at)
	}
}

func TestEncodeDecodeRoundTrip(t *testing.T) {
	for range 1000 {
		u := New()
		s := Encode(Item, u)
		if !publicForm.MatchString(s) {
			t.Fatalf("%q does not match the public pattern", s)
		}
		got, err := Decode(Item, s)
		if err != nil || got != u {
			t.Fatalf("Decode(%q) = %v, %v; want %v", s, got, err, u)
		}
	}
}

func TestEncodingSortsLikeTime(t *testing.T) {
	a := Encode(Job, NewAt(time.UnixMilli(1_000)))
	b := Encode(Job, NewAt(time.UnixMilli(2_000)))
	if !(a < b) {
		t.Errorf("%s should sort before %s", a, b)
	}
}

func TestKnownVector(t *testing.T) {
	u := ID{0x01, 0x93, 0x00, 0x00, 0x00, 0x00, 0x70, 0x00, 0x80, 0, 0, 0, 0, 0, 0, 0x01}
	s := Encode(Item, u)
	got, err := Decode(Item, s)
	if err != nil || got != u {
		t.Fatalf("round trip of fixed vector failed: %s → %v, %v", s, got, err)
	}
	if u.String() != "01930000-0000-7000-8000-000000000001" {
		t.Errorf("String() = %s", u.String())
	}
}

func TestDecodeRejects(t *testing.T) {
	good := Encode(Item, New())
	cases := map[string]string{
		"wrong prefix":   "job" + good[3:],
		"no separator":   "itm" + good[4:],
		"too short":      good[:len(good)-1],
		"bad letter U":   good[:5] + "U" + good[6:],
		"overflow first": "itm_8" + good[5:],
		"empty":          "",
	}
	for name, s := range cases {
		if _, err := Decode(Item, s); !errors.Is(err, ErrMalformed) {
			t.Errorf("%s: Decode(%q) err = %v", name, s, err)
		}
	}
}

func TestFromBytes(t *testing.T) {
	u := New()
	got, err := FromBytes(u.Bytes())
	if err != nil || got != u {
		t.Fatal("FromBytes(Bytes()) mismatch")
	}
	if _, err := FromBytes([]byte{1, 2}); err == nil {
		t.Error("short slice accepted")
	}
}
