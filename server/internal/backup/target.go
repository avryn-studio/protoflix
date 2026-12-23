package backup

import (
	"context"
	"errors"
	"io"
	"os"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"
)

// Extension of a sealed backup.
const Extension = ".pfbackup"

const stampFormat = "20060102T150405Z"

// Reason is a stable code for a failure: the interface says it in its
// language, and what is written in the database never holds a secret.
type Reason string

// Reasons.
const (
	FolderMissing    Reason = "folder_missing"
	FolderInvalid    Reason = "folder_invalid"
	FolderNotMounted Reason = "folder_not_mounted"
	FolderDenied     Reason = "folder_denied"
	FolderReadOnly   Reason = "folder_read_only"
	DestinationFull  Reason = "destination_full"
	S3Invalid        Reason = "s3_invalid"
	S3Unreachable    Reason = "s3_unreachable"
	S3Denied         Reason = "s3_denied"
	S3NoBucket       Reason = "s3_no_bucket"
	S3Refused        Reason = "s3_refused"
	VerifyFailed     Reason = "verify_failed"
	ServerDiskFull   Reason = "server_disk_full"
	ArchiveFailed    Reason = "archive_failed"
	SecretUnreadable Reason = "secret_unreadable"
	WriteFailed      Reason = "write_failed"
)

// Fault is a failure with its reason. Err is for the log only.
type Fault struct {
	Reason Reason
	Err    error
}

func (f *Fault) Error() string {
	if f.Err == nil {
		return string(f.Reason)
	}
	return string(f.Reason) + ": " + f.Err.Error()
}

func (f *Fault) Unwrap() error { return f.Err }

func fault(r Reason, err error) error { return &Fault{r, err} }

// ReasonOf returns the reason of an error, or other when it has none.
func ReasonOf(err error, other Reason) Reason {
	var f *Fault
	if errors.As(err, &f) {
		return f.Reason
	}
	return other
}

// Copy is a backup found at a destination.
type Copy struct {
	Name string
	Size int64
}

// Archive is a sealed backup ready to leave: a local file.
type Archive struct {
	Path   string
	Name   string
	Size   int64
	SHA256 [32]byte
}

// Target is where backups are kept.
type Target interface {
	// Prepare checks that backups can be written there, when the administrator
	// adds or changes the destination.
	Prepare(ctx context.Context) error
	// Put sends the archive. It returns nil only once the copy is whole at its
	// final name; otherwise nothing shows under that name.
	Put(ctx context.Context, a Archive) error
	// List returns the backups whose name starts with prefix, oldest first.
	List(ctx context.Context, prefix string) ([]Copy, error)
	Remove(ctx context.Context, name string) error
	// Get reads a copy.
	Get(ctx context.Context, name string) (io.ReadCloser, error)
}

var nameRe = regexp.MustCompile(`^protoflix-[0-9a-z]{8}-\d{8}T\d{6}Z\.pfbackup$`)

// ServerPrefix is the start of the names of one server's backups: several can
// share a destination without erasing each other's.
func ServerPrefix(server string) string { return "protoflix-" + server + "-" }

func backupName(server string, at time.Time) string {
	return ServerPrefix(server) + at.UTC().Format(stampFormat) + Extension
}

// ours keeps the names that are backups starting with prefix, oldest first
// (the UTC time in the name sorts, whatever the server).
func ours(all []Copy, prefix string) []Copy {
	var out []Copy
	for _, c := range all {
		if strings.HasPrefix(c.Name, prefix) && nameRe.MatchString(c.Name) {
			out = append(out, c)
		}
	}
	stamp := func(c Copy) string { return c.Name[strings.LastIndexByte(c.Name, '-'):] }
	sort.Slice(out, func(i, j int) bool { return stamp(out[i]) < stamp(out[j]) })
	return out
}

// diskFault gives a reason to a failure of the file system.
func diskFault(err error, other Reason) error {
	var f *Fault
	switch {
	case err == nil || errors.As(err, &f) || errors.Is(err, context.Canceled):
		return err
	case errors.Is(err, syscall.EROFS):
		return fault(FolderReadOnly, err)
	case errors.Is(err, os.ErrPermission):
		return fault(FolderDenied, err)
	case diskFull(err):
		return fault(DestinationFull, err)
	}
	return fault(other, err)
}
