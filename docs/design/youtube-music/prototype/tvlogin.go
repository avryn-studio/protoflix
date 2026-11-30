package main

// Signing in as a TV does: a code shown here, typed on google.com/device.
// The tokens are written to a file and never printed.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

const (
	tvClientID     = "861556708454-d6dlm3lh05idd8npek18k6be8ba3oc68.apps.googleusercontent.com"
	tvClientSecret = "SboVhoG9s0rNafixCSGGKXAT"
	tvScope        = "http://gdata.youtube.com https://www.googleapis.com/auth/youtube-paid-content"
)

func postJSON(u string, body map[string]string) (int, map[string]any, error) {
	b, _ := json.Marshal(body)
	res, err := http.Post(u, "application/json", bytes.NewReader(b))
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var v map[string]any
	json.Unmarshal(raw, &v)
	return res.StatusCode, v, nil
}

// TVLogin runs the device flow and saves the tokens under dir.
func TVLogin(dir string) error {
	st, v, err := postJSON("https://oauth2.googleapis.com/device/code", map[string]string{"client_id": tvClientID, "scope": tvScope})
	if err != nil {
		return err
	}
	if st != 200 {
		return fmt.Errorf("device/code: %d %v", st, v)
	}
	code, _ := v["user_code"].(string)
	device, _ := v["device_code"].(string)
	url, _ := v["verification_url"].(string)
	interval, _ := v["interval"].(float64)
	expires, _ := v["expires_in"].(float64)
	fmt.Printf("CODE %s sur %s (valable %v s)\n", code, url, expires)
	deadline := time.Now().Add(time.Duration(expires) * time.Second)
	wait := time.Duration(max(interval, 5)) * time.Second
	for time.Now().Before(deadline) {
		time.Sleep(wait)
		st, v, err := postJSON("https://oauth2.googleapis.com/token", map[string]string{
			"client_id": tvClientID, "client_secret": tvClientSecret, "device_code": device,
			"grant_type": "urn:ietf:params:oauth:grant-type:device_code"})
		if err != nil {
			continue
		}
		if st == 200 {
			b, _ := json.Marshal(v)
			if err := os.WriteFile(filepath.Join(dir, "oauth.json"), b, 0o600); err != nil {
				return err
			}
			scope, _ := v["scope"].(string)
			_, refresh := v["refresh_token"]
			fmt.Printf("CONNECTÉ : jeton enregistré (portée %q, renouvelable %v)\n", scope, refresh)
			return nil
		}
		switch e, _ := v["error"].(string); e {
		case "authorization_pending":
		case "slow_down":
			wait += 5 * time.Second
		default:
			return fmt.Errorf("token: %d %v", st, v)
		}
	}
	return errors.New("code expiré sans connexion")
}

// LoadOAuth reads the saved access token, if any.
func (c *Client) LoadOAuth(dir string) bool {
	b, err := os.ReadFile(filepath.Join(dir, "oauth.json"))
	if err != nil {
		return false
	}
	var v struct {
		AccessToken string `json:"access_token"`
		TokenType   string `json:"token_type"`
	}
	if json.Unmarshal(b, &v) != nil || v.AccessToken == "" {
		return false
	}
	c.bearer = v.TokenType + " " + v.AccessToken
	return true
}

// TVRefresh trades the saved refresh token for a new access token: the
// access token lasts an hour, the refresh token until it is revoked.
func TVRefresh(dir string) error {
	path := filepath.Join(dir, "oauth.json")
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var saved map[string]any
	if err := json.Unmarshal(b, &saved); err != nil {
		return err
	}
	refresh, _ := saved["refresh_token"].(string)
	if refresh == "" {
		return errors.New("no refresh token saved")
	}
	old, _ := saved["access_token"].(string)
	st, v, err := postJSON("https://oauth2.googleapis.com/token", map[string]string{
		"client_id": tvClientID, "client_secret": tvClientSecret, "refresh_token": refresh, "grant_type": "refresh_token"})
	if err != nil {
		return err
	}
	if st != 200 {
		return fmt.Errorf("refresh: %d %v", st, v["error"])
	}
	for k, x := range v {
		saved[k] = x // Google keeps the refresh token unless it sends a new one
	}
	out, _ := json.Marshal(saved)
	if err := os.WriteFile(path, out, 0o600); err != nil {
		return err
	}
	fresh, _ := v["access_token"].(string)
	fmt.Printf("RENOUVELÉ : nouveau jeton %v, valable %v s\n", fresh != "" && fresh != old, v["expires_in"])
	return nil
}
