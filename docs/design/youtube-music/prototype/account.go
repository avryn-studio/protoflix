package main

// An account: the browser's cookies (Netscape cookies.txt), and the hash that
// signs each API call with them, as YouTube's own pages do.

import (
	"bufio"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// LoadCookies reads a cookies.txt; only YouTube's and Google's are kept.
func (c *Client) LoadCookies(path string) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	byHost := map[string][]*http.Cookie{}
	n := 0
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		line = strings.TrimPrefix(line, "#HttpOnly_")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		p := strings.Split(line, "\t")
		if len(p) < 7 {
			continue
		}
		domain := strings.TrimPrefix(p[0], ".")
		if domain != "youtube.com" && !strings.HasSuffix(domain, ".youtube.com") {
			continue
		}
		ck := &http.Cookie{Name: p[5], Value: p[6], Path: p[2], Secure: p[3] == "TRUE"}
		if exp, err := strconv.ParseInt(p[4], 10, 64); err == nil && exp > 0 {
			ck.Expires = time.Unix(exp, 0)
		}
		for _, h := range []string{"www.youtube.com", "music.youtube.com"} {
			byHost[h] = append(byHost[h], ck)
		}
		if ck.Name == "SAPISID" || (ck.Name == "__Secure-3PAPISID" && c.sapisid == "") {
			c.sapisid = ck.Value
		}
		switch ck.Name {
		case "__Secure-1PAPISID":
			c.sapisid1 = ck.Value
		case "__Secure-3PAPISID":
			c.sapisid3 = ck.Value
		}
		n++
	}
	if err := sc.Err(); err != nil {
		return 0, err
	}
	if c.sapisid == "" {
		return n, errors.New("no SAPISID cookie: the file is not from a signed-in YouTube session")
	}
	for h, cks := range byHost {
		u, _ := url.Parse("https://" + h + "/")
		c.http.Jar.SetCookies(u, cks)
	}
	return n, nil
}

// authorization is the value of the Authorization header for origin.
func (c *Client) authorization(origin string) string {
	if c.sapisid == "" {
		return ""
	}
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	var parts []string
	for _, s := range []struct{ scheme, sid string }{
		{"SAPISIDHASH", c.sapisid}, {"SAPISID1PHASH", c.sapisid1}, {"SAPISID3PHASH", c.sapisid3},
	} {
		if s.sid == "" {
			continue
		}
		h := sha1.Sum([]byte(ts + " " + s.sid + " " + origin))
		parts = append(parts, fmt.Sprintf("%s %s_%s", s.scheme, ts, hex.EncodeToString(h[:])))
	}
	return strings.Join(parts, " ")
}

// SignedIn asks YouTube Music whether the session is an account's.
func (c *Client) SignedIn() (bool, error) {
	v, err := c.music("account/account_menu", map[string]any{})
	if err != nil {
		return false, err
	}
	return len(all(v, "activeAccountHeaderRenderer")) > 0, nil
}
