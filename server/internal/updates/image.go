package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// With the Docker socket (compose.yaml), the updater replaces the image
// itself, not only what the app volume holds: the system of the image, its VA
// drivers and the updater too. Nothing it is told is trusted: it reads a
// request, checks the manifest against its own keys, pulls the image by the
// digest the manifest signs, and makes the server's container again with
// everything it had, on the new image. If the server does not answer in the
// new version, the old container comes back, with the database as it was.
//
// The socket is root on the host, as the root service is on a machine with
// systemd: the updater has no network but the one that leads to the server,
// and no input but the request file.

// Image is the container image of a release for one architecture.
type Image struct {
	// Ref is the repository, "updates.protoflix.club/protoflix".
	Ref string `json:"ref"`
	// Digest is the one of this architecture's image, "sha256:…".
	Digest string `json:"digest"`
}

var (
	digestRe = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	refRe    = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?(:[0-9]+)?(/[a-z0-9]([a-z0-9._-]*[a-z0-9])?)+$`)
)

func (im Image) valid() bool { return refRe.MatchString(im.Ref) && digestRe.MatchString(im.Digest) }

func (im Image) pinned() string { return im.Ref + "@" + im.Digest }

// agentFile: the updater says there what it can do; the server reads it.
const agentFile = "agent.json"

type agentInfo struct {
	Images bool `json:"images"`
}

// ImagesByAgent reports whether the updater of this server replaces images.
func ImagesByAgent(dir string) bool {
	b, err := os.ReadFile(filepath.Join(dir, agentFile))
	if err != nil {
		return false
	}
	var i agentInfo
	return json.Unmarshal(b, &i) == nil && i.Images
}

// Names the updater looks for, set by compose.
const (
	labelProject = "com.docker.compose.project"
	labelService = "com.docker.compose.service"
	// replacesEnv tells a new updater which old one to take the place of.
	replacesEnv = "PROTOFLIX_AGENT_REPLACES"
	stopTimeout = time.Minute
)

// UseDocker gives the updater the Docker socket. self is this container's id
// or host name.
func (a *Applier) UseDocker(socket, self string) {
	a.docker, a.self = newDockerAPI(socket), self
}

// imagesReady checks that the socket answers and that this container is found
// in a compose project, and says so to the server. why says what is missing
// when the socket was given but cannot be used.
func (a *Applier) imagesReady(ctx context.Context) (ok bool, why error) {
	if a.docker != nil {
		if why = a.docker.ping(ctx); why == nil {
			c, err := a.docker.inspect(ctx, a.self)
			switch {
			case err != nil:
				why = fmt.Errorf("this container (%s): %w", a.self, err)
			case c.labels()[labelProject] == "":
				why = errors.New("this container is not in a compose project")
			default:
				ok = true
			}
		}
	}
	if ok {
		a.makeFolder()
	}
	data, root, err := a.openDir()
	if err != nil {
		return ok, why
	}
	defer data.Close()
	defer root.Close()
	if !ok {
		_ = root.Remove(agentFile)
		return false, why
	}
	b, _ := json.Marshal(agentInfo{Images: true})
	_ = root.Remove(agentFile + ".tmp")
	if f, err := root.OpenFile(agentFile+".tmp", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644); err == nil {
		_, err = f.Write(b)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err == nil {
			_ = root.Rename(agentFile+".tmp", agentFile)
		}
	}
	return true, nil
}

// installImage replaces the server's container with one on the release's image.
func (a *Applier) installImage(ctx context.Context, m Manifest, im Image, r *Result) error {
	d := a.docker
	self, err := d.inspect(ctx, a.self)
	if err != nil {
		return fmt.Errorf("updates: this container: %w", err)
	}
	project := self.labels()[labelProject]
	ids, err := d.find(ctx, project, "server")
	if err != nil {
		return err
	}
	// One left by an updater that died and was made again since: the server in
	// place runs, the old one only counts twice.
	if ids, err = a.dropLeftover(ctx, ids); err != nil {
		return err
	}
	if len(ids) != 1 {
		return fmt.Errorf("updates: %d server containers in project %s", len(ids), project)
	}
	old, err := d.inspect(ctx, ids[0])
	if err != nil {
		return err
	}
	if err := d.pull(ctx, im.Ref, im.Digest); err != nil {
		return err
	}
	next, err := d.image(ctx, im.pinned())
	if err != nil {
		return err
	}
	if !slices.Contains(next.RepoDigests, im.pinned()) {
		return errors.New("updates: the image pulled is not the signed one")
	}
	prev, err := d.image(ctx, old.Image)
	if err != nil {
		return err
	}
	a.installing = m.Version
	if err := os.RemoveAll(a.Work); err != nil {
		return err
	}
	if err := os.MkdirAll(a.saved("db"), 0o700); err != nil {
		return err
	}
	// Cut short from here, recoverImage finishes or undoes at the next start.
	name := strings.TrimPrefix(old.Name, "/")
	j := imageJournal{From: a.Version, To: m.Version, Old: old.ID, Name: name, UID: -1, GID: -1}
	if err := a.writeImageJournal(j); err != nil {
		return fmt.Errorf("updates: nothing changed, the journal could not be written: %w", err)
	}
	stuck := false
	defer func() {
		if !stuck {
			a.clearImageJournal()
		}
	}()
	// From here the server is stopped: any failure goes back to what was.
	if err := d.stop(ctx, old.ID, stopTimeout); err != nil {
		_ = d.start(ctx, old.ID)
		return err
	}
	if err := a.saveDB(); err != nil {
		_ = d.start(ctx, old.ID)
		return fmt.Errorf("updates: nothing changed, the copy of the database failed: %w", err)
	}
	// An image whose account changed (audit V1, 10.2): the server's folder is
	// given to it before it starts, and back if it does not answer.
	wasUID, wasGID, ownErr := ownerOf(a.DataDir)
	nextUID, nextGID, moved := imageAccount(next.Config)
	moved = moved && ownErr == nil && (nextUID != wasUID || nextGID != wasGID)
	giveBack := func() {
		if moved {
			_, _ = a.giveFolders(wasUID, wasGID)
		}
	}
	j.Saved = true
	if moved {
		j.UID, j.GID = wasUID, wasGID
	}
	if err := a.writeImageJournal(j); err != nil {
		_ = d.start(ctx, old.ID)
		return fmt.Errorf("updates: nothing changed, the journal could not be written: %w", err)
	}
	if moved {
		if _, err := a.giveFolders(nextUID, nextGID); err != nil {
			giveBack()
			_ = d.start(ctx, old.ID)
			return fmt.Errorf("updates: nothing changed, the server's folder could not be given to the image's account: %w", err)
		}
	}
	if err := d.rename(ctx, old.ID, name+previousSuffix); err != nil {
		giveBack()
		_ = d.start(ctx, old.ID)
		return err
	}
	id, err := a.remake(ctx, old, prev, next, im.pinned(), name, nil)
	if err == nil {
		err = d.start(ctx, id)
	}
	if err == nil {
		err = a.healthyWhileRunning(ctx, id, m.Version)
	}
	if err != nil {
		giveBack()
		rerr := a.backToContainer(ctx, old.ID, id, name)
		if rerr != nil {
			stuck = true // the copies and the journal stay, for the next start
			return fmt.Errorf("%w; going back also failed: %v", err, rerr)
		}
		r.RolledBack = true
		return err
	}
	_ = d.remove(ctx, old.ID)
	// The name compose knows now means the new image: "compose up" keeps it.
	if repo, tag, ok := tagOf(configImage(old.Config)); ok {
		_ = d.tag(ctx, next.ID, repo, tag)
	}
	// What the volume held is older than the image now.
	if v := ReadRelease(a.appDir()); v != "" && !Newer(v, m.Version) {
		_ = a.emptyApp()
	}
	a.replaceSelf(ctx, self, next, im.pinned())
	return nil
}

// previousSuffix names the old server's container until the new one answers.
const previousSuffix = "-previous"

// imageJournal says, in root's folder, which container an update was replacing.
type imageJournal struct {
	From string `json:"from"`
	To   string `json:"to"`
	Old  string `json:"old"`  // the old container
	Name string `json:"name"` // the name both bear in turn
	// Saved: the copy of the database is whole.
	Saved bool `json:"saved"`
	// UID and GID had the server's folder, when the new image has another account; else -1.
	UID int `json:"uid"`
	GID int `json:"gid"`
}

func (a *Applier) imageJournalPath() string { return filepath.Join(a.Work, "image.json") }

func (a *Applier) writeImageJournal(j imageJournal) error {
	b, err := json.Marshal(j)
	if err != nil {
		return err
	}
	return writeSynced(a.imageJournalPath(), b)
}

func (a *Applier) clearImageJournal() { _ = os.Remove(a.imageJournalPath()) }

func (a *Applier) imagePending() bool {
	_, err := os.Stat(a.imageJournalPath())
	return err == nil
}

// recoverImage finishes the replacement of an image cut short (power, Docker
// restarted): stopped by hand, the old server would not come back by itself,
// and two containers of one service refuse every later update. What answers
// stays, with the database in place; else the old server comes back.
func (a *Applier) recoverImage(ctx context.Context) error {
	if a.docker == nil {
		return nil
	}
	b, err := os.ReadFile(a.imageJournalPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	var j imageJournal
	if err == nil {
		err = json.Unmarshal(b, &j)
	}
	if err != nil || j.Old == "" || j.Name == "" {
		a.clearImageJournal()
		return fmt.Errorf("updates: the journal of an interrupted update is unreadable: %v", err)
	}
	d := a.docker
	if err := d.ping(ctx); err != nil {
		return err // tried again at the next request, or start
	}
	done := func(r Result) {
		r.From, r.To, r.FinishedAt = j.From, j.To, a.Now().UTC()
		_ = a.writeResult(r)
		a.clearImageJournal()
		_ = os.RemoveAll(a.Work)
	}
	old, err := d.inspect(ctx, j.Old)
	if isDockerStatus(err, 404) {
		done(Result{OK: true}) // the last step was done
		return nil
	}
	if err != nil {
		return err
	}
	a.Version, a.installing = j.From, j.To
	var newID string
	if cur, err := d.inspect(ctx, j.Name); err == nil && cur.ID != old.ID {
		newID = cur.ID
		_ = d.start(ctx, newID)
		for _, v := range []string{j.To, j.From} { // From: made again by hand since
			if a.healthyWhileRunning(ctx, newID, v) == nil {
				if strings.HasSuffix(old.Name, previousSuffix) {
					_ = d.remove(ctx, old.ID)
				}
				done(Result{OK: v == j.To})
				return nil
			}
		}
	} else if err != nil && !isDockerStatus(err, 404) {
		return err
	}
	if j.UID >= 0 && j.Saved {
		_, _ = a.giveFolders(j.UID, j.GID)
	}
	if newID == "" {
		// The new server never ran: the base is the old one's own.
		if strings.HasSuffix(old.Name, previousSuffix) {
			if err := d.rename(ctx, old.ID, j.Name); err != nil {
				return err
			}
		}
		if err := d.start(ctx, old.ID); err != nil {
			return err
		}
	} else {
		a.setAside = true
		err := a.backToContainer(ctx, old.ID, newID, j.Name)
		a.setAside = false
		if err != nil {
			return err
		}
	}
	done(Result{RolledBack: true, Error: fmt.Sprintf("updates: the update to %s was interrupted; %s is back", j.To, j.From)})
	return nil
}

// dropLeftover removes the old container an interrupted update left beside a
// server that runs, and returns the others.
func (a *Applier) dropLeftover(ctx context.Context, ids []string) ([]string, error) {
	if len(ids) != 2 {
		return ids, nil
	}
	var cs [2]container
	for i, id := range ids {
		c, err := a.docker.inspect(ctx, id)
		if err != nil {
			return nil, err
		}
		cs[i] = c
	}
	for i, c := range cs {
		if o := cs[1-i]; c.Name == o.Name+previousSuffix && o.State.Running && !c.State.Running {
			return []string{o.ID}, a.docker.remove(ctx, c.ID)
		}
	}
	return ids, nil
}

// backToContainer puts the old server back, with its database.
func (a *Applier) backToContainer(ctx context.Context, oldID, newID, name string) error {
	d := a.docker
	if newID != "" {
		_ = d.stop(ctx, newID, stopTimeout)
		if err := d.remove(ctx, newID); err != nil {
			return err
		}
	}
	if err := d.rename(ctx, oldID, name); err != nil {
		return err
	}
	if err := a.restoreDB(); err != nil {
		return err
	}
	if err := d.start(ctx, oldID); err != nil {
		return err
	}
	return a.Healthy(ctx, a.Version)
}

// replaceSelf starts an updater on the new image, which then removes this one
// (takeOver). If it does not start, this one stays.
func (a *Applier) replaceSelf(ctx context.Context, self container, next image, pinned string) {
	if self.Image == next.ID {
		return
	}
	prev, err := a.docker.image(ctx, self.Image)
	if err != nil {
		return
	}
	name := strings.TrimPrefix(self.Name, "/")
	id, err := a.remake(ctx, self, prev, next, pinned, name+"-next", []string{replacesEnv + "=" + self.ID})
	if err == nil {
		err = a.docker.start(ctx, id)
	}
	if err != nil && id != "" {
		_ = a.docker.remove(ctx, id)
	}
}

// takeOver is the start of an updater made by replaceSelf: the old one goes,
// and this one takes its name.
func (a *Applier) takeOver(ctx context.Context, logf func(string, ...any)) {
	old := os.Getenv(replacesEnv)
	if a.docker == nil || old == "" {
		return
	}
	self, err := a.docker.inspect(ctx, a.self)
	if err != nil || !strings.HasSuffix(self.Name, "-next") {
		return
	}
	if c, err := a.docker.inspect(ctx, old); err == nil && c.ID != self.ID {
		_ = a.docker.stop(ctx, c.ID, 10*time.Second)
		if err := a.docker.remove(ctx, c.ID); err != nil {
			logf("update-agent: the previous updater stays: %v", err)
			return
		}
	}
	if err := a.docker.rename(ctx, self.ID, strings.TrimSuffix(strings.TrimPrefix(self.Name, "/"), "-next")); err != nil {
		logf("update-agent: %v", err)
	}
}

// remake creates a container like c on another image. What c had from its
// old image (environment, command, labels…) is left to the new image's own.
func (a *Applier) remake(ctx context.Context, c container, prev, next image, pinned, name string, env []string) (string, error) {
	var cfg, was map[string]any
	if err := json.Unmarshal(c.Config, &cfg); err != nil {
		return "", err
	}
	if err := json.Unmarshal(prev.Config, &was); err != nil {
		was = map[string]any{}
	}
	keepOwn(cfg, was)
	delete(cfg, "Hostname")
	cfg["Image"] = pinned
	e, _ := cfg["Env"].([]any)
	e = slices.DeleteFunc(e, func(v any) bool { s, _ := v.(string); return strings.HasPrefix(s, replacesEnv+"=") })
	for _, s := range env {
		e = append(e, s)
	}
	cfg["Env"] = e
	var host map[string]any
	if err := json.Unmarshal(c.HostConfig, &host); err != nil {
		return "", err
	}
	cfg["HostConfig"] = host
	mode, _ := host["NetworkMode"].(string)
	var first string
	if _, ok := c.NetworkSettings.Networks[mode]; ok {
		first = mode
	}
	if first != "" {
		cfg["NetworkingConfig"] = map[string]any{"EndpointsConfig": map[string]any{first: endpoint(c.NetworkSettings.Networks[first], c.ID)}}
	}
	id, err := a.docker.create(ctx, name, cfg)
	if err != nil {
		return "", err
	}
	for n, ep := range c.NetworkSettings.Networks {
		if n == first {
			continue
		}
		if err := a.docker.connect(ctx, n, id, endpoint(ep, c.ID)); err != nil {
			_ = a.docker.remove(ctx, id)
			return "", err
		}
	}
	return id, nil
}

// keepOwn removes from a container's configuration what is the same as its
// image's: the new image then brings its own.
func keepOwn(cfg, image map[string]any) {
	for _, k := range []string{"Cmd", "Entrypoint", "WorkingDir", "User", "Healthcheck", "StopSignal", "Shell", "OnBuild"} {
		if v, ok := cfg[k]; ok && jsonEqual(v, image[k]) {
			delete(cfg, k)
		}
	}
	if env, ok := cfg["Env"].([]any); ok {
		base, _ := image["Env"].([]any)
		cfg["Env"] = slices.DeleteFunc(env, func(v any) bool { return slices.Contains(base, v) })
	}
	if labels, ok := cfg["Labels"].(map[string]any); ok {
		base, _ := image["Labels"].(map[string]any)
		for k, v := range labels {
			if bv, ok := base[k]; ok && bv == v {
				delete(labels, k)
			}
		}
	}
}

func jsonEqual(a, b any) bool {
	x, err1 := json.Marshal(a)
	y, err2 := json.Marshal(b)
	return err1 == nil && err2 == nil && string(x) == string(y)
}

// endpoint keeps what was chosen for a network, not what Docker assigned.
func endpoint(raw json.RawMessage, oldID string) map[string]any {
	var ep map[string]any
	if json.Unmarshal(raw, &ep) != nil {
		return map[string]any{}
	}
	out := map[string]any{}
	for _, k := range []string{"IPAMConfig", "Links", "DriverOpts"} {
		if v, ok := ep[k]; ok && v != nil {
			out[k] = v
		}
	}
	if al, ok := ep["Aliases"].([]any); ok {
		al = slices.DeleteFunc(al, func(v any) bool { s, _ := v.(string); return s != "" && strings.HasPrefix(oldID, s) })
		out["Aliases"] = al
	}
	return out
}

func configImage(raw json.RawMessage) string {
	var cfg struct {
		Image string `json:"Image"`
	}
	_ = json.Unmarshal(raw, &cfg)
	return cfg.Image
}

// tagOf splits "repo:tag", and refuses an image named by id or digest.
func tagOf(name string) (repo, tag string, ok bool) {
	if name == "" || strings.Contains(name, "@") || strings.HasPrefix(name, "sha256:") {
		return "", "", false
	}
	i := strings.LastIndexByte(name, ':')
	if i < 0 || strings.Contains(name[i:], "/") {
		return name, "latest", true
	}
	return name[:i], name[i+1:], true
}

// makeFolder creates the updates folder, the server's own, when the server
// has not yet: it does only once it installs something.
func (a *Applier) makeFolder() {
	data, err := os.OpenRoot(a.DataDir)
	if err != nil {
		return
	}
	defer data.Close()
	if _, err := data.Lstat(FolderName); err == nil {
		return
	}
	if data.Mkdir(FolderName, 0o750) != nil {
		return
	}
	_ = a.chown(data, FolderName)
}

// healthyWhileRunning waits for the server to answer in version, and gives up
// as soon as its container has stopped: no need to wait minutes for a server
// that ended at once.
func (a *Applier) healthyWhileRunning(ctx context.Context, id, version string) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	go func() {
		down := 0
		for ctx.Err() == nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}
			// Stopped, or brought back by the restart policy: either way it
			// ended, and a server that ends at its start will not answer.
			c, err := a.docker.inspect(ctx, id)
			if err == nil && (!c.State.Running || c.State.Restarting || c.RestartCount > 0) {
				down++
			} else {
				down = 0
			}
			if down >= 2 {
				cancel(errors.New("updates: the new server's container stopped"))
				return
			}
		}
	}()
	err := a.Healthy(ctx, version)
	if cause := context.Cause(ctx); err != nil && cause != nil && !errors.Is(cause, context.Canceled) {
		return cause
	}
	return err
}
