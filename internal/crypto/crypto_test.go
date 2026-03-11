package crypto

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newTestEncryptor(t *testing.T) *Encryptor {
	t.Helper()
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	enc, err := New(key)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return enc
}

func TestEncryptDecryptRoundtrip(t *testing.T) {
	enc := newTestEncryptor(t)
	cases := []string{"hello", "supersecret123!", "unicode: 日本語", strings.Repeat("x", 1000)}
	for _, tc := range cases {
		ct, err := enc.Encrypt(tc)
		if err != nil {
			t.Fatalf("Encrypt(%q): %v", tc, err)
		}
		if !strings.HasPrefix(ct, encPrefix) {
			t.Fatalf("ciphertext missing enc: prefix for %q", tc)
		}
		if strings.Contains(ct, tc) {
			t.Fatalf("plaintext visible in ciphertext for %q", tc)
		}
		pt, err := enc.Decrypt(ct)
		if err != nil {
			t.Fatalf("Decrypt: %v", err)
		}
		if pt != tc {
			t.Fatalf("roundtrip mismatch: got %q want %q", pt, tc)
		}
	}
}

func TestEncryptEmpty(t *testing.T) {
	enc := newTestEncryptor(t)
	ct, err := enc.Encrypt("")
	if err != nil {
		t.Fatal(err)
	}
	if ct != "" {
		t.Fatalf("empty plaintext should produce empty ciphertext, got %q", ct)
	}
}

func TestDecryptLegacyPlaintext(t *testing.T) {
	// Values stored before encryption was added should pass through unchanged.
	enc := newTestEncryptor(t)
	plain := "old-plaintext-value"
	got, err := enc.Decrypt(plain)
	if err != nil {
		t.Fatal(err)
	}
	if got != plain {
		t.Fatalf("got %q, want %q", got, plain)
	}
}

func TestDecryptWrongKey(t *testing.T) {
	enc := newTestEncryptor(t)
	ct, _ := enc.Encrypt("secret")

	// Different key
	key2 := make([]byte, 32)
	enc2, _ := New(key2)
	_, err := enc2.Decrypt(ct)
	if err == nil {
		t.Fatal("expected error decrypting with wrong key")
	}
}

func TestDecryptTampered(t *testing.T) {
	enc := newTestEncryptor(t)
	ct, _ := enc.Encrypt("secret")
	// Flip a byte near the end of the base64.
	b := []byte(ct)
	b[len(b)-3] ^= 0xFF
	_, err := enc.Decrypt(string(b))
	if err == nil {
		t.Fatal("expected error on tampered ciphertext (GCM authentication should fail)")
	}
}

func TestNonceIsRandom(t *testing.T) {
	// Two encryptions of the same value must produce different ciphertexts.
	enc := newTestEncryptor(t)
	ct1, _ := enc.Encrypt("same-value")
	ct2, _ := enc.Encrypt("same-value")
	if ct1 == ct2 {
		t.Fatal("two encryptions of same value produced identical ciphertext (nonce not random)")
	}
}

func TestLoadOrCreateFromEnv(t *testing.T) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 7)
	}
	hexKey := ""
	for _, b := range key {
		hexKey += string([]byte{
			"0123456789abcdef"[b>>4],
			"0123456789abcdef"[b&0xf],
		})
	}
	t.Setenv("ENCRYPTION_KEY", hexKey)

	enc, err := LoadOrCreate(filepath.Join(t.TempDir(), ".key"))
	if err != nil {
		t.Fatal(err)
	}
	ct, _ := enc.Encrypt("test")
	pt, err := enc.Decrypt(ct)
	if err != nil || pt != "test" {
		t.Fatalf("roundtrip after LoadOrCreate failed: pt=%q err=%v", pt, err)
	}
}

func TestLoadOrCreateGeneratesKeyFile(t *testing.T) {
	dir := t.TempDir()
	keyFile := filepath.Join(dir, ".key")

	enc, err := LoadOrCreate(keyFile)
	if err != nil {
		t.Fatal(err)
	}

	// Key file must exist and be readable only by owner.
	info, err := os.Stat(keyFile)
	if err != nil {
		t.Fatalf("key file not created: %v", err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("key file permissions: got %o, want 0600", info.Mode().Perm())
	}

	// A second call must load the same key (deterministic).
	enc2, err := LoadOrCreate(keyFile)
	if err != nil {
		t.Fatal(err)
	}
	ct, _ := enc.Encrypt("hello")
	pt, err := enc2.Decrypt(ct)
	if err != nil || pt != "hello" {
		t.Fatalf("second LoadOrCreate loaded different key")
	}
}

func TestNewRejectsWrongKeySize(t *testing.T) {
	for _, size := range []int{0, 16, 31, 33, 64} {
		_, err := New(make([]byte, size))
		if err == nil {
			t.Errorf("New should reject %d-byte key", size)
		}
	}
}
