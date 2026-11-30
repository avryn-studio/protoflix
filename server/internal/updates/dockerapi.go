package updates

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DockerSocket is where the updater container finds Docker, when it is given
// the socket (compose.yaml): it then replaces the image itself (image.go).
const DockerSocket = "/var/run/docker.sock"

// dockerAPI is the few calls of the Docker Engine API the updater makes, over
// its socket, with the standard library. Podman's compatible API answers them too.
type dockerAPI struct {
	hc   *http.Client
	root string // "http://docker"

	mu  sync.Mutex
	ver string // the API version chosen with the daemon
}

// apiVersion is the version of the API this code was written and tried
// against. Docker 29 on Linux takes 1.44 and later only (Docker Desktop still
// 1.40, measured 2026-11-28): the client then speaks the oldest version the
// daemon takes, the nearest to this one.
const apiVersion = "1.41"

// newDockerAPI talks to the socket at path.
func newDockerAPI(path string) *dockerAPI {
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", path)
		},
		MaxIdleConns: 2,
	}
	return &dockerAPI{hc: &http.Client{Transport: tr}, root: "http://docker"}
}

// dockerError is an answer of the API that is not a success.
type dockerError struct {
	Status  int
	Message string
}

func (e *dockerError) Error() string { return fmt.Sprintf("docker: HTTP %d: %s", e.Status, e.Message) }

func isDockerStatus(err error, status int) bool {
	var de *dockerError
	return errors.As(err, &de) && de.Status == status
}

// version chooses, once, the API version to speak with the daemon. A daemon
// that does not say (an older one, or a compatible API) gets apiVersion.
func (d *dockerAPI) version(ctx context.Context) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.ver != "" {
		return d.ver, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, d.root+"/version", nil)
	if err != nil {
		return "", err
	}
	resp, err := d.hc.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var v struct {
		APIVersion    string `json:"ApiVersion"`
		MinAPIVersion string `json:"MinAPIVersion"`
	}
	d.ver = apiVersion
	if resp.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&v) == nil {
		d.ver = chooseVersion(v.MinAPIVersion, v.APIVersion)
	}
	return d.ver, nil
}

// chooseVersion is apiVersion if the daemon takes it, else the oldest it takes.
func chooseVersion(min, max string) string {
	if apiVersionLess(apiVersion, min) && (max == "" || !apiVersionLess(max, min)) {
		return min
	}
	return apiVersion
}

// apiVersionLess compares two "major.minor" versions; one it cannot read is
// less than nothing.
func apiVersionLess(a, b string) bool {
	pa, oka := parseAPIVersion(a)
	pb, okb := parseAPIVersion(b)
	if !oka || !okb {
		return false
	}
	return pa[0] < pb[0] || pa[0] == pb[0] && pa[1] < pb[1]
}

func parseAPIVersion(s string) ([2]int, bool) {
	maj, min, ok := strings.Cut(s, ".")
	if !ok {
		return [2]int{}, false
	}
	a, err1 := strconv.Atoi(maj)
	b, err2 := strconv.Atoi(min)
	return [2]int{a, b}, err1 == nil && err2 == nil
}

func (d *dockerAPI) do(ctx context.Context, method, path string, q url.Values, body any, out any) error {
	ver, err := d.version(ctx)
	if err != nil {
		return err
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	u := d.root + "/v" + ver + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := d.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode != http.StatusNotModified {
		var m struct {
			Message string `json:"message"`
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
		if json.Unmarshal(b, &m) != nil || m.Message == "" {
			m.Message = strings.TrimSpace(string(b))
		}
		return &dockerError{resp.StatusCode, m.Message}
	}
	if out == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out)
}

// ping says whether the daemon answers.
func (d *dockerAPI) ping(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return d.do(ctx, http.MethodGet, "/_ping", nil, nil, nil)
}

// container is what an inspection gives that the updater uses. Config and
// HostConfig stay raw, so that a container is made again with everything it
// had, including what this code does not know of.
type container struct {
	ID              string          `json:"Id"`
	Name            string          `json:"Name"`
	Image           string          `json:"Image"` // the image's id
	Config          json.RawMessage `json:"Config"`
	HostConfig      json.RawMessage `json:"HostConfig"`
	NetworkSettings struct {
		Networks map[string]json.RawMessage `json:"Networks"`
	} `json:"NetworkSettings"`
	State struct {
		Running    bool `json:"Running"`
		Restarting bool `json:"Restarting"`
	} `json:"State"`
	RestartCount int `json:"RestartCount"`
}

func (c container) labels() map[string]string {
	var cfg struct {
		Labels map[string]string `json:"Labels"`
	}
	_ = json.Unmarshal(c.Config, &cfg)
	return cfg.Labels
}

func (d *dockerAPI) inspect(ctx context.Context, id string) (container, error) {
	var c container
	err := d.do(ctx, http.MethodGet, "/containers/"+url.PathEscape(id)+"/json", nil, nil, &c)
	return c, err
}

// project lists the containers of a compose project and service.
func (d *dockerAPI) find(ctx context.Context, project, service string) ([]string, error) {
	f, _ := json.Marshal(map[string][]string{"label": {
		"com.docker.compose.project=" + project, "com.docker.compose.service=" + service}})
	var list []struct {
		ID string `json:"Id"`
	}
	if err := d.do(ctx, http.MethodGet, "/containers/json", url.Values{"all": {"1"}, "filters": {string(f)}}, nil, &list); err != nil {
		return nil, err
	}
	ids := make([]string, len(list))
	for i, c := range list {
		ids[i] = c.ID
	}
	return ids, nil
}

// pull fetches ref@digest. The answer is a stream of progress lines; an
// error comes as one of them.
func (d *dockerAPI) pull(ctx context.Context, ref, digest string) error {
	ver, err := d.version(ctx)
	if err != nil {
		return err
	}
	q := url.Values{"fromImage": {ref}, "tag": {digest}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.root+"/v"+ver+"/images/create?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	resp, err := d.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
		return &dockerError{resp.StatusCode, strings.TrimSpace(string(b))}
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		var line struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(sc.Bytes(), &line) == nil && line.Error != "" {
			return fmt.Errorf("docker: pull: %s", line.Error)
		}
	}
	return sc.Err()
}

// image is what an image's inspection gives that the updater uses.
type image struct {
	ID          string          `json:"Id"`
	RepoDigests []string        `json:"RepoDigests"`
	Config      json.RawMessage `json:"Config"`
}

func (d *dockerAPI) image(ctx context.Context, name string) (image, error) {
	var im image
	err := d.do(ctx, http.MethodGet, "/images/"+name+"/json", nil, nil, &im)
	return im, err
}

func (d *dockerAPI) tag(ctx context.Context, id, repo, tag string) error {
	return d.do(ctx, http.MethodPost, "/images/"+url.PathEscape(id)+"/tag", url.Values{"repo": {repo}, "tag": {tag}}, nil, nil)
}

func (d *dockerAPI) create(ctx context.Context, name string, body map[string]any) (string, error) {
	var out struct {
		ID string `json:"Id"`
	}
	err := d.do(ctx, http.MethodPost, "/containers/create", url.Values{"name": {name}}, body, &out)
	return out.ID, err
}

func (d *dockerAPI) connect(ctx context.Context, network, id string, endpoint map[string]any) error {
	return d.do(ctx, http.MethodPost, "/networks/"+url.PathEscape(network)+"/connect", nil,
		map[string]any{"Container": id, "EndpointConfig": endpoint}, nil)
}

func (d *dockerAPI) start(ctx context.Context, id string) error {
	return d.do(ctx, http.MethodPost, "/containers/"+url.PathEscape(id)+"/start", nil, nil, nil)
}

func (d *dockerAPI) stop(ctx context.Context, id string, wait time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, wait+30*time.Second)
	defer cancel()
	return d.do(ctx, http.MethodPost, "/containers/"+url.PathEscape(id)+"/stop",
		url.Values{"t": {fmt.Sprint(int(wait.Seconds()))}}, nil, nil)
}

func (d *dockerAPI) rename(ctx context.Context, id, name string) error {
	return d.do(ctx, http.MethodPost, "/containers/"+url.PathEscape(id)+"/rename", url.Values{"name": {name}}, nil, nil)
}

func (d *dockerAPI) remove(ctx context.Context, id string) error {
	err := d.do(ctx, http.MethodDelete, "/containers/"+url.PathEscape(id), url.Values{"force": {"1"}}, nil, nil)
	if isDockerStatus(err, http.StatusNotFound) {
		return nil
	}
	return err
}
