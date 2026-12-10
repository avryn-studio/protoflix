package federation

import (
	"crypto/ed25519"
	"encoding/base64"
	"net/http"
	"strconv"
)

// The answers in a stream (files, HLS, copies, images, subtitles) are not
// read whole before use, so their body is not in a signature. What is
// signed is the request it answers, its status and its Content-Range: an
// address that changed hands cannot answer for the linked server (audit V1,
// 6.1). Not Content-Length nor Content-Type, which a proxy on the way may
// change (compression, charset). The bytes themselves come over the way the address gave: the own
// HTTPS, pinned, or a punched or reverse connection, both made with the key.

const streamContext = "protoflix-peer-stream-v1"

func streamMessage(request string, status int, h http.Header) []byte {
	return []byte(streamContext + "\n" + request + "\n" + strconv.Itoa(status) + "\n" + h.Get("Content-Range"))
}

// VerifyStream checks the signature of an answer whose body is read as it comes.
func VerifyStream(resp *http.Response, key ed25519.PublicKey, request string) error {
	h := resp.Header
	sig, err := base64.RawURLEncoding.DecodeString(h.Get(HeaderSignature))
	if err != nil || len(sig) != ed25519.SignatureSize || !ed25519.Verify(key, streamMessage(request, resp.StatusCode, h), sig) {
		return ErrBadSignature
	}
	return nil
}

// signingWriter signs, as its status goes out, an answer not signed yet.
type signingWriter struct {
	http.ResponseWriter
	key     ed25519.PrivateKey
	request string
	wrote   bool
}

func (w *signingWriter) WriteHeader(code int) {
	if !w.wrote {
		w.wrote = true
		h := w.Header()
		if h.Get(HeaderSignature) == "" {
			h.Set(HeaderSignature, base64.RawURLEncoding.EncodeToString(ed25519.Sign(w.key, streamMessage(w.request, code, h))))
		}
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *signingWriter) Write(b []byte) (int, error) {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(b)
}

func (w *signingWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
