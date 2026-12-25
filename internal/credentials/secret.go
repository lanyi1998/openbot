package credentials

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
)

func aead(master, scope string) (cipher.AEAD, error) {
	digest := sha256.Sum256([]byte(scope + ":" + master))
	block, err := aes.NewCipher(digest[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func Encrypt(master, scope, secret string) (string, error) {
	box, err := aead(master, scope)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, box.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(box.Seal(nonce, nonce, []byte(secret), nil)), nil
}

func Decrypt(master, scope, value string) (string, error) {
	if value == "" {
		return "", nil
	}
	box, err := aead(master, scope)
	if err != nil {
		return "", err
	}
	data, err := base64.StdEncoding.DecodeString(value)
	if err != nil || len(data) < box.NonceSize() {
		return "", errors.New("invalid encrypted credential")
	}
	plain, err := box.Open(nil, data[:box.NonceSize()], data[box.NonceSize():], nil)
	if err != nil {
		return "", errors.New("unable to decrypt credential")
	}
	return string(plain), nil
}
