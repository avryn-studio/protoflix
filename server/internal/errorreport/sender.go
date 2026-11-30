package errorreport

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"protoflix/server/internal/platform/outbound"
)

// HTTPSender posts reports to the project's reception (ADR 0053 § 4): one
// JSON report per request, to one declared host, no cookie, no account. The
// address is set by PROTOFLIX_ERROR_REPORTS_URL; without it nothing is sent.
type HTTPSender struct {
	client *outbound.Client
	url    string
}

// NewHTTPSender checks the address: https and a host name, or http to this
// machine only (a pfclub run for development). test lets an httptest server
// (http, loopback by its address) through.
func NewHTTPSender(rawURL, version string, test bool) (*HTTPSender, error) {
	u, err := url.Parse(rawURL)
	if err == nil && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1") && u.Scheme == "http" {
		test = true
	}
	if err != nil || u.Host == "" || (u.Scheme != "https" && !(test && u.Scheme == "http")) || u.User != nil || u.RawQuery != "" {
		return nil, fmt.Errorf("errorreport: the reception address must be https://host/path, got %q", rawURL)
	}
	c := outbound.New(outbound.Options{
		Hosts: []string{u.Hostname()}, Timeout: 15 * time.Second, MaxBody: 4 << 10,
		UserAgent: "ProtoFlix/" + version, NoRedirects: true,
		AllowHTTP: test, AllowPrivate: test,
	})
	return &HTTPSender{client: c, url: u.String()}, nil
}

// Send posts one report. Only 202 counts as received.
func (s *HTTPSender) Send(ctx context.Context, r Report) error {
	if err := Validate(r); err != nil {
		return err // never send what the reception would refuse
	}
	body, err := json.Marshal(r)
	if err != nil {
		return err
	}
	res, err := s.client.Post(ctx, s.url, http.Header{"Content-Type": {"application/json"}}, body)
	if err != nil {
		return err
	}
	if res.Status != http.StatusAccepted {
		return fmt.Errorf("errorreport: the reception answered %d", res.Status)
	}
	return nil
}
