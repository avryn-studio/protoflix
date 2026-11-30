package engine

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
)

// LocalSealer seals with a key of its own, drawn at random and lost with it:
// for the places that try a graph (the editor's trial, the review), where
// nothing kept must outlive the server.
type LocalSealer struct{ aead cipher.AEAD }

// NewLocalSealer draws a key.
func NewLocalSealer() *LocalSealer {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		panic(err)
	}
	block, _ := aes.NewCipher(key)
	aead, _ := cipher.NewGCM(block)
	return &LocalSealer{aead}
}

// Seal implements Sealer.
func (l *LocalSealer) Seal(_ context.Context, plaintext []byte) ([]byte, error) {
	nonce := make([]byte, l.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return l.aead.Seal(nonce, nonce, plaintext, nil), nil
}

// Open implements Sealer.
func (l *LocalSealer) Open(_ context.Context, sealed []byte) ([]byte, error) {
	n := l.aead.NonceSize()
	if len(sealed) < n {
		return nil, errors.New("not sealed here")
	}
	return l.aead.Open(nil, sealed[:n], sealed[n:], nil)
}
