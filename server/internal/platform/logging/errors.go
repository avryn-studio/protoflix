package logging

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"strings"
	"syscall"
)

// ErrorTypes names the Go types along the error chain, outermost first
// ("*ffmpeg.Failure > *exec.ExitError"), leaving out the plain wrappers, so
// the kind of a failure can be searched without its text. A joined error is
// followed on its first branch.
func ErrorTypes(err error) string {
	var names []string
	for e := err; e != nil && len(names) < 8; {
		switch t := fmt.Sprintf("%T", e); t {
		case "*fmt.wrapError", "*fmt.wrapErrors", "*errors.errorString", "*errors.joinError":
		default:
			names = append(names, t)
		}
		switch u := e.(type) {
		case interface{ Unwrap() error }:
			e = u.Unwrap()
		case interface{ Unwrap() []error }:
			if l := u.Unwrap(); len(l) > 0 {
				e = l[len(l)-1] // the cause: Failure lists its kind first
			} else {
				e = nil
			}
		default:
			e = nil
		}
	}
	return strings.Join(names, " > ")
}

// errnoClasses is the closed list of system errors named in a log line.
// Their names are those of POSIX; the value never holds a path.
var errnoClasses = []struct {
	errno syscall.Errno
	name  string
}{
	{syscall.ENOSPC, "ENOSPC"}, {syscall.EIO, "EIO"}, {syscall.EACCES, "EACCES"}, {syscall.EPERM, "EPERM"},
	{syscall.EROFS, "EROFS"}, {syscall.ENOMEM, "ENOMEM"}, {syscall.EMFILE, "EMFILE"}, {syscall.ENOENT, "ENOENT"},
	{syscall.ECONNREFUSED, "ECONNREFUSED"}, {syscall.ECONNRESET, "ECONNRESET"}, {syscall.ETIMEDOUT, "ETIMEDOUT"},
	{syscall.EPIPE, "EPIPE"}, {syscall.EEXIST, "EEXIST"}, {syscall.ENOTDIR, "ENOTDIR"}, {syscall.EISDIR, "EISDIR"},
}

// ErrorClass sorts err into a closed list ("ENOSPC", "deadline_exceeded",
// "not_exist"…), or "" when it is none of them. Being from a fixed list,
// the value is safe to send out of the server (ADR 0053).
func ErrorClass(err error) string {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		for _, c := range errnoClasses {
			if errno == c.errno {
				return c.name
			}
		}
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline_exceeded"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, fs.ErrNotExist):
		return "not_exist"
	case errors.Is(err, fs.ErrPermission):
		return "permission"
	case errors.Is(err, fs.ErrExist):
		return "exist"
	case errors.Is(err, io.ErrUnexpectedEOF):
		return "unexpected_eof"
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return "timeout"
	}
	return ""
}
