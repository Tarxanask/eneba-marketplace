// Package keyvault encrypts game keys at rest. A key is money: a database dump should not be a stack of cash.
package keyvault

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"errors"
)

type Vault struct{ gcm cipher.AEAD }

func New(secret string) (*Vault, error) {
	if len(secret) < 16 {
		return nil, errors.New("KEY_SECRET must be at least 16 characters")
	}
	k := sha256.Sum256([]byte(secret))
	block, err := aes.NewCipher(k[:])
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	return &Vault{gcm}, err
}

func (v *Vault) Seal(code string) []byte {
	nonce := make([]byte, v.gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		panic(err)
	}
	return v.gcm.Seal(nonce, nonce, []byte(code), nil)
}

func (v *Vault) Open(b []byte) (string, error) {
	n := v.gcm.NonceSize()
	if len(b) < n {
		return "", errors.New("ciphertext too short")
	}
	out, err := v.gcm.Open(nil, b[:n], b[n:], nil)
	return string(out), err
}
