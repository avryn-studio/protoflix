package backup

import (
	"bufio"
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/hpke"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
)

// The sealed file (ADR 0070 § 4):
//
//	magic (16) | version (1) | key id (8) | file key sealed by HPKE (32+32+16)
//	chunks: AES-256-GCM(up to 64 KiB) + tag, nonce = counter (11) | last (1)
const (
	magic       = "PROTOFLIX-BACKUP"
	formatV1    = 1
	prefixSize  = len(magic) + 1 + keyIDSize
	sealedKey   = 32 + 32 + 16
	headerSize  = prefixSize + sealedKey
	chunkSize   = 64 << 10
	payloadInfo = "protoflix-backup-payload-v1"
)

// Errors of opening a backup.
var (
	ErrNotBackup  = errors.New("this file is not an encrypted ProtoFlix backup")
	ErrNewFormat  = errors.New("this backup was made by a newer ProtoFlix: update this one first")
	ErrWrongKey   = errors.New("this recovery key does not open this backup")
	ErrDamaged    = errors.New("this backup is damaged or cut short")
	errSealClosed = errors.New("backup: writer closed")
)

// WrongKeyError says which key the backup needs, and which was given.
type WrongKeyError struct{ Need, Got string }

func (e *WrongKeyError) Error() string {
	return fmt.Sprintf("%v: it needs the key %s, the one given is %s", ErrWrongKey, e.Need, e.Got)
}

// Is makes a WrongKeyError an ErrWrongKey.
func (e *WrongKeyError) Is(target error) bool { return target == ErrWrongKey }

func payloadAEAD(fileKey, header []byte) (cipher.AEAD, error) {
	salt := sha256.Sum256(header)
	key, err := hkdf.Key(sha256.New, fileKey, salt[:], payloadInfo, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// chunkNonce numbers the chunks; the last one is marked, so that a file cut at
// a chunk's end does not pass for a whole one.
func chunkNonce(n uint64, last bool) []byte {
	var b [12]byte
	binary.BigEndian.PutUint64(b[3:11], n)
	if last {
		b[11] = 1
	}
	return b[:]
}

// sealWriter encrypts what is written to it, by chunks.
type sealWriter struct {
	w    io.Writer
	aead cipher.AEAD
	buf  []byte
	out  []byte
	n    uint64
	err  error
}

// Seal returns a writer that encrypts for pub into w. Close writes the last
// chunk: without it the file does not open.
func Seal(w io.Writer, pub *ecdh.PublicKey) (io.WriteCloser, error) {
	fileKey := make([]byte, 32)
	if _, err := rand.Read(fileKey); err != nil {
		return nil, err
	}
	header := make([]byte, 0, headerSize)
	header = append(header, magic...)
	header = append(header, formatV1)
	header = append(header, keyID(pub)...)
	pk, err := hpke.NewDHKEMPublicKey(pub)
	if err != nil {
		return nil, err
	}
	sealed, err := hpke.Seal(pk, hpke.HKDFSHA256(), hpke.AES256GCM(), header, fileKey)
	if err != nil {
		return nil, err
	}
	header = append(header, sealed...)
	if len(header) != headerSize {
		return nil, fmt.Errorf("backup: header of %d bytes, expected %d", len(header), headerSize)
	}
	aead, err := payloadAEAD(fileKey, header)
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(header); err != nil {
		return nil, err
	}
	return &sealWriter{w: w, aead: aead, buf: make([]byte, 0, chunkSize), out: make([]byte, 0, chunkSize+aead.Overhead())}, nil
}

func (s *sealWriter) Write(p []byte) (int, error) {
	if s.err != nil {
		return 0, s.err
	}
	done := 0
	for len(p) > 0 {
		// A full chunk leaves only once more follows: the last is marked as such.
		if len(s.buf) == chunkSize {
			if s.err = s.flush(false); s.err != nil {
				return done, s.err
			}
		}
		n := min(chunkSize-len(s.buf), len(p))
		s.buf = append(s.buf, p[:n]...)
		p, done = p[n:], done+n
	}
	return done, nil
}

func (s *sealWriter) flush(last bool) error {
	s.out = s.aead.Seal(s.out[:0], chunkNonce(s.n, last), s.buf, nil)
	s.n++
	s.buf = s.buf[:0]
	_, err := s.w.Write(s.out)
	return err
}

func (s *sealWriter) Close() error {
	if s.err != nil {
		return s.err
	}
	err := s.flush(true)
	s.err = errSealClosed
	return err
}

// Header is what a backup says without its key.
type Header struct {
	KeyID string
	raw   []byte
}

// ReadHeader reads the start of a backup.
func ReadHeader(r io.Reader) (Header, error) {
	raw := make([]byte, headerSize)
	if _, err := io.ReadFull(r, raw[:prefixSize]); err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return Header{}, ErrNotBackup
		}
		return Header{}, err
	}
	if !bytes.HasPrefix(raw, []byte(magic)) {
		return Header{}, ErrNotBackup
	}
	if raw[len(magic)] != formatV1 {
		return Header{}, ErrNewFormat
	}
	if _, err := io.ReadFull(r, raw[prefixSize:]); err != nil {
		return Header{}, damaged(err)
	}
	return Header{KeyID: hex.EncodeToString(raw[len(magic)+1 : prefixSize]), raw: raw}, nil
}

func damaged(err error) error {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return ErrDamaged
	}
	return err
}

// openReader decrypts chunk by chunk: a chunk is given only once authentic.
type openReader struct {
	r     *bufio.Reader
	aead  cipher.AEAD
	in    []byte
	plain []byte // of the current chunk, not read yet
	n     uint64
	last  bool
	err   error
}

// Open reads the header of r and returns the clear content. Its end (io.EOF)
// comes only after the last chunk: until then nothing says the file is whole.
func Open(r io.Reader, key *ecdh.PrivateKey) (io.Reader, error) {
	br := bufio.NewReaderSize(r, chunkSize+64)
	h, err := ReadHeader(br)
	if err != nil {
		return nil, err
	}
	if got := KeyID(key.PublicKey()); got != h.KeyID {
		return nil, &WrongKeyError{Need: h.KeyID, Got: got}
	}
	sk, err := hpke.NewDHKEMPrivateKey(key)
	if err != nil {
		return nil, err
	}
	fileKey, err := hpke.Open(sk, hpke.HKDFSHA256(), hpke.AES256GCM(), h.raw[:prefixSize], h.raw[prefixSize:])
	if err != nil {
		return nil, ErrDamaged // the right key: the header was altered
	}
	aead, err := payloadAEAD(fileKey, h.raw)
	if err != nil {
		return nil, err
	}
	return &openReader{r: br, aead: aead, in: make([]byte, chunkSize+aead.Overhead())}, nil
}

func (o *openReader) Read(p []byte) (int, error) {
	for len(o.plain) == 0 {
		if o.err != nil {
			return 0, o.err
		}
		if o.last {
			o.err = io.EOF
			return 0, o.err
		}
		if o.err = o.next(); o.err != nil {
			return 0, o.err
		}
	}
	n := copy(p, o.plain)
	o.plain = o.plain[n:]
	return n, nil
}

func (o *openReader) next() error {
	n, err := io.ReadFull(o.r, o.in)
	switch {
	case errors.Is(err, io.ErrUnexpectedEOF):
		o.last = true
	case err != nil:
		return damaged(err)
	default:
		if _, err := o.r.Peek(1); errors.Is(err, io.EOF) {
			o.last = true
		} else if err != nil {
			return err
		}
	}
	plain, err := o.aead.Open(o.in[:0], chunkNonce(o.n, o.last), o.in[:n], nil)
	if err != nil {
		return ErrDamaged
	}
	o.n++
	o.plain = plain
	return nil
}
