package main

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"time"

	"protoflix/server/internal/platform/config"
)

// health asks the running server whether it answers: the container's health check
// (audit V1, 10.2), which before only ran `protoflix version` and so never touched
// the server. It calls /livez on the configured address, or on the loopback when
// the server listens on every address.
func health(stderr io.Writer) int {
	cfg, err := config.Load(envWithFile(os.LookupEnv, packageEnvFile))
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitError
	}
	host, port, err := net.SplitHostPort(cfg.HTTPAddr)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitError
	}
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
	}
	c := http.Client{Timeout: 3 * time.Second}
	resp, err := c.Get("http://" + net.JoinHostPort(host, port) + "/livez")
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitError
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintln(stderr, "livez:", resp.Status)
		return exitError
	}
	return exitOK
}
