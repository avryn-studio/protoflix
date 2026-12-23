// Package id generates UUIDv7 identifiers and their opaque, type-prefixed
// public form (ADR 0008).
//
// In the database an ID is a 16-byte BLOB. In the API it is
// "<prefix>_<26 Crockford base32 chars>", e.g. "itm_01JD8XQ3R5V7W9Y1Z3A5C7E9G1".
// Decoding checks the prefix, so an ID of one type can never be accepted
// where another type is expected.
package id

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ID is a UUIDv7 (RFC 9562): 48-bit Unix milliseconds, version, variant and
// 74 random bits. IDs created later sort after earlier ones (to the
// millisecond); order inside one millisecond is random.
type ID [16]byte

// Nil is the zero ID. It is never produced by New.
var Nil ID

// New returns a fresh UUIDv7 for the current time.
func New() ID { return NewAt(time.Now()) }

// NewAt returns a UUIDv7 for t. Exposed for tests and backfills.
func NewAt(t time.Time) ID {
	var u ID
	if _, err := rand.Read(u[6:]); err != nil {
		// crypto/rand never fails on supported platforms (Go 1.24+ panics
		// internally instead of returning); keep the check for clarity.
		panic(fmt.Sprintf("id: crypto/rand: %v", err))
	}
	ms := uint64(t.UnixMilli())
	var ts [8]byte
	binary.BigEndian.PutUint64(ts[:], ms)
	copy(u[0:6], ts[2:8])
	u[6] = (u[6] & 0x0f) | 0x70 // version 7
	u[8] = (u[8] & 0x3f) | 0x80 // RFC 9562 variant
	return u
}

// FromBytes converts a database BLOB into an ID.
func FromBytes(b []byte) (ID, error) {
	var u ID
	if len(b) != len(u) {
		return Nil, fmt.Errorf("id: expected 16 bytes, got %d", len(b))
	}
	copy(u[:], b)
	return u, nil
}

// Bytes returns the 16-byte form stored in the database.
func (u ID) Bytes() []byte { return u[:] }

// Time returns the millisecond timestamp embedded in the ID.
func (u ID) Time() time.Time {
	var ts [8]byte
	copy(ts[2:8], u[0:6])
	return time.UnixMilli(int64(binary.BigEndian.Uint64(ts[:]))).UTC()
}

// String returns the canonical UUID text form, for logs only. APIs use Encode.
func (u ID) String() string {
	const hex = "0123456789abcdef"
	var b [36]byte
	j := 0
	for i, c := range u {
		if i == 4 || i == 6 || i == 8 || i == 10 {
			b[j] = '-'
			j++
		}
		b[j], b[j+1] = hex[c>>4], hex[c&0x0f]
		j += 2
	}
	return string(b[:])
}

// Prefix is the type tag of a public ID: three lowercase letters.
type Prefix string

// Known prefixes (ADR 0008).
const (
	Account    Prefix = "acc"
	Invitation Prefix = "inv"
	Device     Prefix = "dev"
	Library    Prefix = "lib"
	Source     Prefix = "src"
	Item       Prefix = "itm"
	Edition    Prefix = "edn"
	Version    Prefix = "ver"
	File       Prefix = "fil"
	Track      Prefix = "trk"
	Session    Prefix = "ses"
	Job        Prefix = "job"
	Artwork    Prefix = "art"
	Artist     Prefix = "ars"
	Collection Prefix = "col"
	Person     Prefix = "per"
	Instance   Prefix = "srv"
	Worker     Prefix = "wrk"
	Download   Prefix = "dwn"
	Upload     Prefix = "upl"
	Trailer    Prefix = "trl"
	Photo      Prefix = "pho"
	Playlist   Prefix = "pll"
	// PlaylistEntry is a place in a playlist.
	PlaylistEntry Prefix = "ple"
	TVSource      Prefix = "tvs"
	Channel       Prefix = "chn"
	Programme     Prefix = "prg"
	Recording     Prefix = "rec"
	// Disk and GuardianEvent belong to the library guardian (ADR 0032).
	Disk          Prefix = "dsk"
	GuardianEvent Prefix = "gev"
	// Notification is something an account hears of without looking (ADR 0034).
	Notification Prefix = "ntf"
	// NotifyDestination is where the administrator also wants them.
	NotifyDestination Prefix = "ntd"
	// OfflineCopy is a title kept on a device (mobile plan, step 7).
	OfflineCopy Prefix = "off"
	// SignInLink is a QR code that signs a phone in (mobile plan).
	SignInLink Prefix = "sil"
	// Link, LinkInvite and Copy: links between servers (ADR 0050).
	Link       Prefix = "lnk"
	LinkInvite Prefix = "lin"
	Copy       Prefix = "cpy"
	// HistoryEntry is one viewing in an account's history.
	HistoryEntry Prefix = "hst"
	// Advice is a title one account advises to another.
	Advice Prefix = "adv"
	// Request is a title asked to the administrators, Ask one account's part in it (ADR 0071).
	Request Prefix = "req"
	Ask     Prefix = "ask"
	// Book and Bookmark belong to the books (ADR 0073).
	Book     Prefix = "bok"
	Bookmark Prefix = "bmk"
	BookNote Prefix = "bnt"
	// BackupDestination is where encrypted backups go (ADR 0070).
	BackupDestination Prefix = "bkd"
	// QualityFinding is something wrong with a file (ADR 0072).
	QualityFinding Prefix = "qcf"
)

// encodedSize is the length of the base32 part of a public ID.
const encodedSize = 26

// crockford is the Crockford base32 alphabet (no I, L, O, U).
const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// ErrMalformed is returned for any public ID that cannot be decoded,
// including a prefix mismatch. Callers map it to a 404.
var ErrMalformed = errors.New("id: malformed identifier")

// Encode returns the public form of u for type p.
func Encode(p Prefix, u ID) string {
	// 128 bits → 26 characters; the first character carries the top 3 bits
	// (same layout as ULID), so it is always in 0..7.
	var out [encodedSize]byte
	hi := binary.BigEndian.Uint64(u[0:8])
	lo := binary.BigEndian.Uint64(u[8:16])
	for i := encodedSize - 1; i >= 0; i-- {
		out[i] = crockford[lo&0x1f]
		lo = lo>>5 | hi<<59
		hi >>= 5
	}
	return string(p) + "_" + string(out[:])
}

// Decode parses a public ID and checks it has prefix p.
// Lowercase input is accepted; I/L and O are not normalised (strict form).
func Decode(p Prefix, s string) (ID, error) {
	head, body, ok := strings.Cut(s, "_")
	if !ok || head != string(p) || len(body) != encodedSize {
		return Nil, ErrMalformed
	}
	var hi, lo uint64
	for i := 0; i < encodedSize; i++ {
		c := body[i]
		if c >= 'a' && c <= 'z' {
			c -= 'a' - 'A'
		}
		v := strings.IndexByte(crockford, c)
		if v < 0 || (i == 0 && v > 7) {
			return Nil, ErrMalformed
		}
		hi = hi<<5 | lo>>59
		lo = lo<<5 | uint64(v)
	}
	var u ID
	binary.BigEndian.PutUint64(u[0:8], hi)
	binary.BigEndian.PutUint64(u[8:16], lo)
	return u, nil
}
