package outbound

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// Do sends req after the same checks as Get and returns the response with
// its body unread: the caller reads it (bounded as it sees fit) and closes
// it. Redirects are checked hop by hop.
func (c *Client) Do(ctx context.Context, req *http.Request) (*http.Response, error) {
	if err := c.checkURL(req.URL); err != nil {
		return nil, err
	}
	if err := c.wait(ctx); err != nil {
		return nil, err
	}
	req = req.WithContext(ctx)
	if !c.o.KeepUserAgent || req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", c.o.UserAgent)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("outbound: %s: %w", req.URL.Host, scrub(err, req.URL))
	}
	return resp, nil
}

// PostForm posts form fields to rawURL and reads the whole response.
func (c *Client) PostForm(ctx context.Context, rawURL string, form url.Values) (Response, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return Response{}, fmt.Errorf("outbound: %w", err)
	}
	req, err := http.NewRequest(http.MethodPost, u.String(), strings.NewReader(form.Encode()))
	if err != nil {
		return Response{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.Do(ctx, req)
	if err != nil {
		return Response{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, c.o.MaxBody+1))
	if err != nil {
		return Response{}, fmt.Errorf("outbound: %s: %w", u.Host, scrub(err, u))
	}
	if int64(len(body)) > c.o.MaxBody {
		return Response{}, ErrTooLarge
	}
	return Response{Status: resp.StatusCode, Header: resp.Header, Body: body}, nil
}
