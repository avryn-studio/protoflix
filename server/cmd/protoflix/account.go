package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/netip"
	"os"
	"strings"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/config"
)

// packageEnvFile holds the service's settings in the Debian package and install.sh: an administrator in
// a shell does not have them in their environment.
const packageEnvFile = "/etc/protoflix/protoflix.env"

// accountCmd: protoflix account reset-password <email>
//
// A way back in for an administrator who forgot their password (ADR 0056). Being able to write to the
// server's data folder proves access to the machine, as the setup code does. The server keeps running.
func accountCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) != 2 || args[0] != "reset-password" {
		fmt.Fprintln(stderr, "usage: protoflix account reset-password <email>")
		return exitUsage
	}
	lookup := envWithFile(os.LookupEnv, packageEnvFile)
	cfg, err := config.Load(lookup)
	if err != nil {
		fmt.Fprintf(stderr, "invalid configuration:\n%v\n", err)
		return exitUsage
	}
	if _, err := os.Stat(cfg.DatabasePath()); err != nil {
		// The service's settings are there but out of reach: their folder is the likely one.
		if _, set := os.LookupEnv("PROTOFLIX_DATA_DIR"); !set {
			if _, err := os.ReadFile(packageEnvFile); errors.Is(err, fs.ErrPermission) {
				fmt.Fprintf(stderr, "cannot read %s: run the command with sudo\n", packageEnvFile)
				return exitUsage
			}
		}
		fmt.Fprintf(stderr, "no ProtoFlix database in %s: set PROTOFLIX_DATA_DIR to the server's data folder\n", cfg.DataDir)
		return exitUsage
	}
	res, err := identity.WriteLocalReset(cfg.DataDir, args[1], time.Now())
	if err != nil {
		if errors.Is(err, fs.ErrPermission) {
			fmt.Fprintf(stderr, "cannot write to %s: run the command as root (sudo) or as the server's user\n", cfg.DataDir)
			return exitUsage
		}
		fmt.Fprintf(stderr, "reset-password: %v\n", err)
		return exitError
	}
	fmt.Fprintf(stdout, "Code pour un nouveau mot de passe de %s : %s\n", strings.TrimSpace(args[1]), res.Code)
	urls := resetURLs(cfg.HTTPAddr, lookup, inContainer())
	if len(urls) == 0 {
		// In a container, its own addresses are not the machine's: only the person knows those (V2).
		fmt.Fprintf(stdout, "Il sert une fois, jusqu'à %s. Sur la page de connexion du serveur (l'adresse de cette machine,\n", res.ExpiresAt.Local().Format("15:04"))
		fmt.Fprintln(stdout, "au port publié, 8097 par défaut) : « Mot de passe oublié ? », puis le code.")
	} else {
		fmt.Fprintf(stdout, "Il sert une fois, jusqu'à %s. Ouvrez l'une de ces adresses :\n", res.ExpiresAt.Local().Format("15:04"))
		for _, u := range urls {
			fmt.Fprintf(stdout, "  %s%s#%s\n", u, identity.ResetPagePath, res.Code)
		}
		fmt.Fprintln(stdout, "ou, sur la page de connexion : « Mot de passe oublié ? », puis le code.")
	}
	fmt.Fprintln(stdout, "Le serveur peut rester allumé. Une nouvelle commande remplace ce code.")
	return exitOK
}

// envWithFile reads the environment, then file (KEY=VALUE lines) for what it lacks. A file that cannot be
// read is ignored: the environment, or the defaults, decide.
func envWithFile(env config.Lookup, file string) config.Lookup {
	vals := map[string]string{}
	if f, err := os.Open(file); err == nil {
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			k, v, ok := strings.Cut(line, "=")
			if ok {
				vals[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
			}
		}
		f.Close()
	}
	return func(name string) (string, bool) {
		if v, ok := env(name); ok {
			return v, true
		}
		v, ok := vals[name]
		return v, ok
	}
}

// resetURLs gives where the web interface answers: the public address if set, the address listened on if
// it is one, else the machine's home-network addresses at that port. In a container, only the public
// address: the container's own addresses and port are not the machine's (Docker publishes another).
func resetURLs(httpAddr string, lookup config.Lookup, container bool) []string {
	var out []string
	if v, ok := lookup("PROTOFLIX_PUBLIC_URL"); ok && strings.TrimSpace(v) != "" {
		out = append(out, strings.TrimRight(strings.TrimSpace(v), "/"))
	}
	if container {
		return out
	}
	host, port, err := net.SplitHostPort(httpAddr)
	if err != nil {
		return out
	}
	if ip, err := netip.ParseAddr(host); err == nil && !ip.IsUnspecified() {
		return append(out, "http://"+net.JoinHostPort(host, port))
	}
	if host != "" && net.ParseIP(host) == nil {
		return append(out, "http://"+net.JoinHostPort(host, port))
	}
	if ifaces, err := net.Interfaces(); err == nil {
		for _, ifi := range ifaces {
			if ifi.Flags&net.FlagUp == 0 || ifi.Flags&net.FlagLoopback != 0 {
				continue
			}
			addrs, _ := ifi.Addrs()
			for _, ad := range addrs {
				n, ok := ad.(*net.IPNet)
				if !ok {
					continue
				}
				if ip, ok := netip.AddrFromSlice(n.IP); ok && ip.Unmap().Is4() && ip.Unmap().IsPrivate() {
					out = append(out, "http://"+net.JoinHostPort(ip.Unmap().String(), port))
				}
			}
		}
	}
	return append(out, "http://"+net.JoinHostPort("localhost", port))
}

// inContainer says whether the command runs in a container (Docker, Podman). A variable: a test of the
// machine's own case sets it, since the tests themselves often run in one (golang image).
var inContainer = func() bool {
	for _, f := range []string{"/.dockerenv", "/run/.containerenv"} {
		if _, err := os.Stat(f); err == nil {
			return true
		}
	}
	return false
}
