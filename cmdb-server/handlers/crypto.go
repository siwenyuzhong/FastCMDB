package handlers

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"strings"
)

const encryptPrefix = "aes256gcm:"

var EncryptionKey string

func encryptPrivateKey(plaintext string) (string, error) {
	if EncryptionKey == "" || plaintext == "" {
		return plaintext, nil
	}
	key, err := base64.StdEncoding.DecodeString(EncryptionKey)
	if err != nil || len(key) != 32 {
		return plaintext, errors.New("invalid encryption key")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return plaintext, err
	}
	aesGCM, err := cipher.NewGCM(block)
	if err != nil {
		return plaintext, err
	}
	nonce := make([]byte, aesGCM.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return plaintext, err
	}
	ciphertext := aesGCM.Seal(nonce, nonce, []byte(plaintext), nil)
	return encryptPrefix + base64.StdEncoding.EncodeToString(ciphertext), nil
}

func decryptPrivateKey(cipherB64 string) (string, error) {
	if EncryptionKey == "" || cipherB64 == "" {
		return cipherB64, nil
	}
	if !strings.HasPrefix(cipherB64, encryptPrefix) {
		return cipherB64, nil
	}
	key, err := base64.StdEncoding.DecodeString(EncryptionKey)
	if err != nil || len(key) != 32 {
		return cipherB64, errors.New("invalid encryption key")
	}
	raw := strings.TrimPrefix(cipherB64, encryptPrefix)
	data, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return cipherB64, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return cipherB64, err
	}
	aesGCM, err := cipher.NewGCM(block)
	if err != nil {
		return cipherB64, err
	}
	nonceSize := aesGCM.NonceSize()
	if len(data) < nonceSize {
		return cipherB64, errors.New("ciphertext too short")
	}
	nonce, ciphertext := data[:nonceSize], data[nonceSize:]
	plaintext, err := aesGCM.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return cipherB64, err
	}
	return string(plaintext), nil
}
