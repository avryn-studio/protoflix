package updates

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"slices"
)

// The signature of an Android package (ADR 0063), schemes v2 and v3, read and checked with the
// standard library. A server hands its APK to devices that install it for the first time, where
// Android has no earlier signer to compare with: the certificate is checked here, against the one
// built into this binary, so that a stolen release key is not enough to put another app there.

// ErrAPKSignature is an APK whose signature is missing, broken, or not the expected one.
var ErrAPKSignature = errors.New("updates: the app's signature is not valid")

const (
	apkSigMagic   = "APK Sig Block 42"
	apkSchemeV2   = 0x7109871a
	apkSchemeV3   = 0xf05368c0
	apkChunk      = 1 << 20
	apkMaxCDBytes = 64 << 20
)

// APKSigners verifies every v2 and v3 signature of the APK at path, over its whole content, and
// returns the SHA-256 of each verified signer's certificate, in lowercase hex. An APK that has
// neither scheme, or one whose signature does not hold, is an error.
func APKSigners(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	return signersOf(f, st.Size())
}

// signersOf is APKSigners over any reader: the fuzz target feeds it bytes.
func signersOf(f io.ReaderAt, size int64) ([]string, error) {
	a, err := readAPK(f, size)
	if err != nil {
		return nil, err
	}
	var out []string
	found := false
	for _, id := range []uint32{apkSchemeV2, apkSchemeV3} {
		block, ok := a.blocks[id]
		if !ok {
			continue
		}
		found = true
		certs, err := a.verifyScheme(f, block, id == apkSchemeV3)
		if err != nil {
			return nil, err
		}
		for _, c := range certs {
			if !slices.Contains(out, c) {
				out = append(out, c)
			}
		}
	}
	if !found {
		return nil, fmt.Errorf("%w: no v2 or v3 signature", ErrAPKSignature)
	}
	return out, nil
}

type apkLayout struct {
	size       int64
	sigStart   int64 // where the signing block begins: the end of the entries
	cdOffset   int64
	cdSize     int64
	eocdOffset int64
	eocd       []byte
	blocks     map[uint32][]byte
}

func readAPK(f io.ReaderAt, size int64) (*apkLayout, error) {
	bad := func(why string) error { return fmt.Errorf("%w: %s", ErrAPKSignature, why) }
	// The end of central directory record: 22 bytes, then a comment of up to 64 KiB.
	tail := min(size, 22+0xffff)
	buf := make([]byte, tail)
	if _, err := f.ReadAt(buf, size-tail); err != nil {
		return nil, err
	}
	at := -1
	for i := len(buf) - 22; i >= 0; i-- {
		if binary.LittleEndian.Uint32(buf[i:]) == 0x06054b50 && int(binary.LittleEndian.Uint16(buf[i+20:])) == len(buf)-i-22 {
			at = i
			break
		}
	}
	if at < 0 {
		return nil, bad("not a zip file")
	}
	a := &apkLayout{size: size, eocdOffset: size - tail + int64(at), eocd: slices.Clone(buf[at:])}
	a.cdSize = int64(binary.LittleEndian.Uint32(a.eocd[12:]))
	a.cdOffset = int64(binary.LittleEndian.Uint32(a.eocd[16:]))
	if a.cdOffset+a.cdSize != a.eocdOffset || a.cdSize > apkMaxCDBytes {
		return nil, bad("zip file with data between its directory and its end")
	}
	// The signing block sits right before the central directory, its size and magic at its end.
	if a.cdOffset < 32 {
		return nil, bad("no signing block")
	}
	foot := make([]byte, 24)
	if _, err := f.ReadAt(foot, a.cdOffset-24); err != nil {
		return nil, err
	}
	if string(foot[8:]) != apkSigMagic {
		return nil, bad("no signing block")
	}
	blockSize := binary.LittleEndian.Uint64(foot)
	if blockSize < 24 || blockSize > uint64(a.cdOffset-8) || blockSize > 16<<20 {
		return nil, bad("signing block of a wrong size")
	}
	a.sigStart = a.cdOffset - int64(blockSize) - 8
	block := make([]byte, blockSize+8)
	if _, err := f.ReadAt(block, a.sigStart); err != nil {
		return nil, err
	}
	if binary.LittleEndian.Uint64(block) != blockSize {
		return nil, bad("signing block sizes differ")
	}
	pairs := block[8 : len(block)-24]
	a.blocks = map[uint32][]byte{}
	for len(pairs) > 0 {
		if len(pairs) < 12 {
			return nil, bad("signing block cut short")
		}
		n := binary.LittleEndian.Uint64(pairs)
		if n < 4 || n > uint64(len(pairs)-8) {
			return nil, bad("signing block entry of a wrong size")
		}
		id := binary.LittleEndian.Uint32(pairs[8:])
		a.blocks[id] = pairs[12 : 8+n]
		pairs = pairs[8+n:]
	}
	return a, nil
}

// lp reads one length-prefixed (uint32) field.
func lp(b []byte) (field, rest []byte, err error) {
	if len(b) < 4 {
		return nil, nil, fmt.Errorf("%w: field cut short", ErrAPKSignature)
	}
	n := binary.LittleEndian.Uint32(b)
	if uint64(n) > uint64(len(b)-4) {
		return nil, nil, fmt.Errorf("%w: field of a wrong size", ErrAPKSignature)
	}
	return b[4 : 4+n], b[4+n:], nil
}

// lpSeq reads a length-prefixed sequence of length-prefixed items.
func lpSeq(b []byte) ([][]byte, []byte, error) {
	seq, rest, err := lp(b)
	if err != nil {
		return nil, nil, err
	}
	var out [][]byte
	for len(seq) > 0 {
		var item []byte
		if item, seq, err = lp(seq); err != nil {
			return nil, nil, err
		}
		out = append(out, item)
	}
	return out, rest, nil
}

// The signature algorithms of the schemes that use chunked digests; the verity ones (0x042x) and
// DSA are left out: every APK that carries them carries one of these too.
type apkAlgo struct {
	hash crypto.Hash
	kind byte // 'p' RSA-PSS, 'r' RSA PKCS#1 v1.5, 'e' ECDSA
	rank int
}

var apkAlgos = map[uint32]apkAlgo{
	0x0101: {crypto.SHA256, 'p', 2}, 0x0102: {crypto.SHA512, 'p', 4},
	0x0103: {crypto.SHA256, 'r', 1}, 0x0104: {crypto.SHA512, 'r', 3},
	0x0201: {crypto.SHA256, 'e', 2}, 0x0202: {crypto.SHA512, 'e', 4},
}

func (a *apkLayout) verifyScheme(f io.ReaderAt, block []byte, v3 bool) ([]string, error) {
	bad := func(why string) error { return fmt.Errorf("%w: %s", ErrAPKSignature, why) }
	signers, _, err := lpSeq(block)
	if err != nil {
		return nil, err
	}
	if len(signers) == 0 {
		return nil, bad("no signer")
	}
	var certs []string
	digests := map[crypto.Hash][]byte{}
	for _, s := range signers {
		signed, rest, err := lp(s)
		if err != nil {
			return nil, err
		}
		if v3 {
			if len(rest) < 8 {
				return nil, bad("v3 signer cut short")
			}
			rest = rest[8:] // minimum and maximum SDK
		}
		sigs, rest, err := lpSeq(rest)
		if err != nil {
			return nil, err
		}
		pubDER, _, err := lp(rest)
		if err != nil {
			return nil, err
		}
		pub, err := x509.ParsePKIXPublicKey(pubDER)
		if err != nil {
			return nil, bad("unreadable public key")
		}
		// The strongest signature this verifier knows.
		var best uint32
		var bestSig []byte
		var sigIDs []uint32
		for _, sg := range sigs {
			if len(sg) < 4 {
				return nil, bad("signature cut short")
			}
			id := binary.LittleEndian.Uint32(sg)
			sigIDs = append(sigIDs, id)
			al, ok := apkAlgos[id]
			if !ok || (best != 0 && al.rank <= apkAlgos[best].rank) {
				continue
			}
			sig, _, err := lp(sg[4:])
			if err != nil {
				return nil, err
			}
			best, bestSig = id, sig
		}
		if best == 0 {
			return nil, bad("no signature algorithm this server knows")
		}
		al := apkAlgos[best]
		if err := verifySig(pub, al, signed, bestSig); err != nil {
			return nil, err
		}
		// Only now is the signed data read.
		dgs, rest, err := lpSeq(signed)
		if err != nil {
			return nil, err
		}
		var want []byte
		var dgIDs []uint32
		for _, d := range dgs {
			if len(d) < 4 {
				return nil, bad("digest cut short")
			}
			id := binary.LittleEndian.Uint32(d)
			dgIDs = append(dgIDs, id)
			if id == best {
				if want, _, err = lp(d[4:]); err != nil {
					return nil, err
				}
			}
		}
		if !slices.Equal(sigIDs, dgIDs) || want == nil {
			return nil, bad("signatures and digests do not name the same algorithms")
		}
		certList, _, err := lpSeq(rest)
		if err != nil {
			return nil, err
		}
		if len(certList) == 0 {
			return nil, bad("no certificate")
		}
		cert, err := x509.ParseCertificate(certList[0])
		if err != nil {
			return nil, bad("unreadable certificate")
		}
		if certDER, err := x509.MarshalPKIXPublicKey(cert.PublicKey); err != nil || !bytes.Equal(certDER, pubDER) {
			return nil, bad("the certificate is not the signer's key")
		}
		got, ok := digests[al.hash]
		if !ok {
			if got, err = a.contentDigest(f, al.hash); err != nil {
				return nil, err
			}
			digests[al.hash] = got
		}
		if !bytes.Equal(got, want) {
			return nil, bad("the content does not match its signature")
		}
		sum := sha256.Sum256(certList[0])
		certs = append(certs, hex.EncodeToString(sum[:]))
	}
	return certs, nil
}

func verifySig(pub any, al apkAlgo, msg, sig []byte) error {
	h := al.hash.New()
	h.Write(msg)
	d := h.Sum(nil)
	var ok bool
	switch k := pub.(type) {
	case *rsa.PublicKey:
		switch al.kind {
		case 'r':
			ok = rsa.VerifyPKCS1v15(k, al.hash, d, sig) == nil
		case 'p':
			ok = rsa.VerifyPSS(k, al.hash, d, sig, &rsa.PSSOptions{SaltLength: al.hash.Size(), Hash: al.hash}) == nil
		}
	case *ecdsa.PublicKey:
		ok = al.kind == 'e' && ecdsa.VerifyASN1(k, d, sig)
	}
	if !ok {
		return fmt.Errorf("%w: the signature does not match", ErrAPKSignature)
	}
	return nil
}

// contentDigest is the chunked digest of the APK's three signed parts: the entries, the central
// directory, and its end with the directory's offset taken as the signing block's.
func (a *apkLayout) contentDigest(f io.ReaderAt, hc crypto.Hash) ([]byte, error) {
	eocd := slices.Clone(a.eocd)
	binary.LittleEndian.PutUint32(eocd[16:], uint32(a.sigStart))
	parts := []io.Reader{
		io.NewSectionReader(f, 0, a.sigStart),
		io.NewSectionReader(f, a.cdOffset, a.cdSize),
		bytes.NewReader(eocd),
	}
	newHash := func() hash.Hash {
		if hc == crypto.SHA512 {
			return sha512.New()
		}
		return sha256.New()
	}
	var chunks []byte
	count := 0
	buf := make([]byte, apkChunk)
	head := make([]byte, 5)
	for _, p := range parts {
		for {
			n, err := io.ReadFull(p, buf)
			if n > 0 {
				h := newHash()
				head[0] = 0xa5
				binary.LittleEndian.PutUint32(head[1:], uint32(n))
				h.Write(head)
				h.Write(buf[:n])
				chunks = h.Sum(chunks)
				count++
			}
			if err == io.EOF || err == io.ErrUnexpectedEOF {
				break
			}
			if err != nil {
				return nil, err
			}
		}
	}
	h := newHash()
	head[0] = 0x5a
	binary.LittleEndian.PutUint32(head[1:], uint32(count))
	h.Write(head)
	h.Write(chunks)
	return h.Sum(nil), nil
}
