package identity

import (
	"context"
	"errors"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
)

// oneAccount is a store that knows the accounts, and nothing else.
type oneAccount struct{ Store }

func (oneAccount) GetAccount(_ context.Context, a id.ID) (Account, error) { return Account{ID: a}, nil }

func TestSignInLinksExpireAndStaySaid(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s, err := NewService(oneAccount{}, Options{Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	p := Principal{AccountID: id.New()}
	l, err := s.CreateSignInLink(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	if st, _ := s.SignInLinkState(ctx, p, l.ID); st.State != "pending" {
		t.Fatalf("state = %q", st.State)
	}
	if _, err := s.SignInLinkState(ctx, Principal{AccountID: id.New()}, l.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another account sees the link: %v", err)
	}

	now = now.Add(signInLinkTTL)
	dev := DeviceInfo{Name: "Pixel", Client: "protoflix-mobile"}
	if _, err := s.RedeemSignInLink(ctx, l.Token, dev, "", RequestMeta{}); !errors.Is(err, ErrSignInLinkExpired) {
		t.Fatalf("expired link: %v", err)
	}
	if st, _ := s.SignInLinkState(ctx, p, l.ID); st.State != "expired" {
		t.Fatalf("state = %q", st.State)
	}
	// Long after, the link is forgotten, and the phone still hears the same thing.
	now = now.Add(signInLinkMemory + time.Second)
	if _, err := s.RedeemSignInLink(ctx, l.Token, dev, "", RequestMeta{}); !errors.Is(err, ErrSignInLinkExpired) {
		t.Fatalf("forgotten link: %v", err)
	}
	if _, err := s.SignInLinkState(ctx, p, l.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("forgotten link state: %v", err)
	}
}

func TestAnAccountKeepsAFewSignInLinks(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s, _ := NewService(oneAccount{}, Options{Now: func() time.Time { return now }})
	p := Principal{AccountID: id.New()}
	var first SignInLink
	for i := 0; i < maxSignInLinksOwned+3; i++ {
		l, err := s.CreateSignInLink(ctx, p)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = l
		}
		now = now.Add(time.Millisecond)
	}
	if n := len(s.signInLinks.byHash); n != maxSignInLinksOwned {
		t.Fatalf("%d links kept", n)
	}
	if _, err := s.SignInLinkState(ctx, p, first.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("the oldest link should have been withdrawn")
	}
}
