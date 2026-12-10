package updates

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"strconv"
	"strings"
)

// The server's account in the image moves off UID 1000, the first user of most
// hosts, to a system one (audit V1, 10.2). Files the server wrote keep their old
// owner, so the updater, root in its own container, gives the server's folders
// to the account the server runs as: at its start (an image pulled by hand), and
// before it makes the server's container again on an image whose account differs.
// The image's account is numeric ("uid:gid"), so that the updater of the release
// before the change already reads it.

// imageAccount reads the numeric account an image's configuration runs as.
func imageAccount(config json.RawMessage) (uid, gid int, ok bool) {
	var c struct{ User string }
	if json.Unmarshal(config, &c) != nil {
		return 0, 0, false
	}
	return parseAccount(c.User)
}

func parseAccount(s string) (uid, gid int, ok bool) {
	u, g, found := strings.Cut(strings.TrimSpace(s), ":")
	uid, err := strconv.Atoi(u)
	if err != nil || uid <= 0 {
		return 0, 0, false
	}
	gid = uid
	if found {
		if gid, err = strconv.Atoi(g); err != nil || gid < 0 {
			return 0, 0, false
		}
	}
	return uid, gid, true
}

// ownerOf is the owner of a folder.
func ownerOf(dir string) (uid, gid int, err error) {
	st, err := os.Lstat(dir)
	if err != nil {
		return 0, 0, err
	}
	uid, gid, ok := statOwner(st)
	if !ok {
		return 0, 0, errors.New("updates: no owner on this system")
	}
	return uid, gid, nil
}

// giveTree gives to uid:gid everything under dir that its top folder's owner
// holds, the top folder included. Root does this in folders the server's account
// can write to: it goes through an os.Root and changes links themselves, so
// nothing planted there leads out. Files of other owners stay theirs. It says
// how many entries changed.
func giveTree(dir string, uid, gid int) (int, error) {
	fromUID, fromGID, err := ownerOf(dir)
	if err != nil {
		return 0, err
	}
	if fromUID == uid && fromGID == gid {
		return 0, nil
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return 0, err
	}
	defer root.Close()
	n := 0
	err = fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		st, err := root.Lstat(name)
		if err != nil {
			return err
		}
		u, sg, ok := statOwner(st)
		if !ok || u != fromUID {
			return nil
		}
		g := gid
		if sg != fromGID {
			g = sg // a group given on purpose (render, video) stays
		}
		if err := root.Lchown(name, uid, g); err != nil {
			return err
		}
		n++
		return nil
	})
	return n, err
}

// serverAccountNow is the account the server's container runs as: the one it
// was given, or its image's. Without the socket, the image this updater runs.
func (a *Applier) serverAccountNow(ctx context.Context) (uid, gid int) {
	uid, gid = ContainerUID, ContainerUID
	if u, g, ok := parseAccount(os.Getenv("PROTOFLIX_SERVER_USER")); ok {
		return u, g
	}
	if a.docker == nil {
		return uid, gid
	}
	self, err := a.docker.inspect(ctx, a.self)
	if err != nil {
		return uid, gid
	}
	ids, err := a.docker.find(ctx, self.labels()[labelProject], "server")
	if err != nil || len(ids) != 1 {
		return uid, gid
	}
	c, err := a.docker.inspect(ctx, ids[0])
	if err != nil {
		return uid, gid
	}
	if u, g, ok := imageAccount(c.Config); ok {
		return u, g
	}
	if im, err := a.docker.image(ctx, c.Image); err == nil {
		if u, g, ok := imageAccount(im.Config); ok {
			return u, g
		}
	}
	return uid, gid
}

// giveFolders gives the data folder to the server's account and records it as
// the owner of what the updater writes next.
func (a *Applier) giveFolders(uid, gid int) (int, error) {
	a.Owner = func() (int, int, error) { return uid, gid, nil }
	return giveTree(a.DataDir, uid, gid)
}
