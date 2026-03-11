// Package crypto provides AES-256-GCM encryption for sensitive settings.
package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"os"
	"strings"
)

const encPrefix = "enc:"

// Encryptor encrypts and decrypts strings using AES-256-GCM.
type Encryptor struct {
	key []byte
}

// New creates an Encryptor from a 32-byte key.
func New(key []byte) (*Encryptor, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("encryption key must be 32 bytes, got %d", len(key))
	}
	return &Encryptor{key: key}, nil
}

// LoadOrCreate loads a key from the ENCRYPTION_KEY env var, or from keyFile,
// or generates a new random key and saves it to keyFile.
// The keyFile is created with mode 0600.
func LoadOrCreate(keyFile string) (*Encryptor, error) {
	// Prefer explicit env var (e.g. from Docker secret or k8s secret).
	if raw := os.Getenv("ENCRYPTION_KEY"); raw != "" {
		key, err := hex.DecodeString(raw)
		if err != nil {
			// Try base64 fallback.
			key, err = base64.StdEncoding.DecodeString(raw)
			if err != nil {
				return nil, fmt.Errorf("ENCRYPTION_KEY: must be 32-byte value encoded as hex or base64")
			}
		}
		return New(key)
	}

	// Try loading from key file.
	if data, err := os.ReadFile(keyFile); err == nil {
		key, err := hex.DecodeString(strings.TrimSpace(string(data)))
		if err != nil {
			return nil, fmt.Errorf("key file %s: invalid hex: %w", keyFile, err)
		}
		return New(key)
	}

	// Generate a new key and persist it.
	key := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, fmt.Errorf("generate key: %w", err)
	}
	encoded := hex.EncodeToString(key)
	if err := os.WriteFile(keyFile, []byte(encoded), 0600); err != nil {
		return nil, fmt.Errorf("write key file %s: %w", keyFile, err)
	}
	log.Printf("crypto: generated new encryption key → %s (back this file up)", keyFile)
	return New(key)
}

// Encrypt returns an authenticated AES-256-GCM ciphertext, base64-encoded and
// prefixed with "enc:" so it can be distinguished from plaintext values.
func (e *Encryptor) Encrypt(plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	block, err := aes.NewCipher(e.key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return encPrefix + base64.StdEncoding.EncodeToString(sealed), nil
}

// Decrypt decrypts a value produced by Encrypt.
// If the value does not have the "enc:" prefix it is returned as-is, allowing
// a graceful migration from previously stored plaintext values.
func (e *Encryptor) Decrypt(value string) (string, error) {
	if !strings.HasPrefix(value, encPrefix) {
		return value, nil // legacy plaintext — return unchanged
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(value, encPrefix))
	if err != nil {
		return "", fmt.Errorf("decrypt: base64: %w", err)
	}
	block, err := aes.NewCipher(e.key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(data) < gcm.NonceSize() {
		return "", fmt.Errorf("decrypt: ciphertext too short")
	}
	nonce, ciphertext := data[:gcm.NonceSize()], data[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", fmt.Errorf("decrypt: authentication failed (wrong key?)")
	}
	return string(plain), nil
}
