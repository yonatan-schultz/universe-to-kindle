package db

import (
	"path/filepath"
	"testing"

	"universe-to-kindle/internal/crypto"
)

func testStore(t *testing.T) *SettingsStore {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	key := make([]byte, 32)
	enc, _ := crypto.New(key)
	return NewSettingsStore(db, enc)
}

func TestSettingsRoundtrip(t *testing.T) {
	s := testStore(t)

	if err := s.Set(map[string]string{
		SettingKindleEmail: "test@kindle.com",
		SettingFromEmail:   "me@gmail.com",
	}); err != nil {
		t.Fatal(err)
	}

	if got := s.Get(SettingKindleEmail); got != "test@kindle.com" {
		t.Errorf("KindleEmail: got %q", got)
	}
	if got := s.Get(SettingFromEmail); got != "me@gmail.com" {
		t.Errorf("FromEmail: got %q", got)
	}
}

func TestSettingsDefaults(t *testing.T) {
	s := testStore(t)
	if got := s.Get(SettingZLibraryBaseURL); got != "https://z-library.sk" {
		t.Errorf("default ZLibraryBaseURL: got %q", got)
	}
	if got := s.Get(SettingOAuthTokenFile); got != "/data/token.json" {
		t.Errorf("default TokenFile: got %q", got)
	}
}

func TestSecretEncryptedAtRest(t *testing.T) {
	key := make([]byte, 32)
	enc, _ := crypto.New(key)
	dbConn, err := Open(filepath.Join(t.TempDir(), "enc.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer dbConn.Close()
	store := NewSettingsStore(dbConn, enc)

	secret := "my-super-secret"
	if err := store.Set(map[string]string{SettingOAuthClientSecret: secret}); err != nil {
		t.Fatal(err)
	}

	// Read raw DB value — must NOT be plaintext.
	var raw string
	dbConn.QueryRow("SELECT value FROM settings WHERE key = ?", SettingOAuthClientSecret).Scan(&raw)
	if raw == secret {
		t.Fatal("secret stored as plaintext in DB")
	}
	if raw[:4] != "enc:" {
		t.Fatalf("stored value missing enc: prefix, got: %q", raw)
	}

	// Reading through the store must decrypt correctly.
	if got := store.Get(SettingOAuthClientSecret); got != secret {
		t.Errorf("Get after Set: got %q, want %q", got, secret)
	}
}

func TestNonSecretNotEncrypted(t *testing.T) {
	dbConn, err := Open(filepath.Join(t.TempDir(), "plain.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer dbConn.Close()
	enc, _ := crypto.New(make([]byte, 32))
	store := NewSettingsStore(dbConn, enc)

	if err := store.Set(map[string]string{SettingKindleEmail: "test@kindle.com"}); err != nil {
		t.Fatal(err)
	}
	var raw string
	dbConn.QueryRow("SELECT value FROM settings WHERE key = ?", SettingKindleEmail).Scan(&raw)
	if raw != "test@kindle.com" {
		t.Fatalf("non-secret should be stored plaintext, got %q", raw)
	}
}

func TestSeedDoesNotOverwrite(t *testing.T) {
	s := testStore(t)

	if err := s.Set(map[string]string{SettingKindleEmail: "original@kindle.com"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Seed(map[string]string{SettingKindleEmail: "overwrite@kindle.com"}); err != nil {
		t.Fatal(err)
	}
	if got := s.Get(SettingKindleEmail); got != "original@kindle.com" {
		t.Errorf("Seed overwrote existing value: got %q", got)
	}
}

func TestSeedSetsUnsetValues(t *testing.T) {
	s := testStore(t)
	if err := s.Seed(map[string]string{SettingKindleEmail: "seeded@kindle.com"}); err != nil {
		t.Fatal(err)
	}
	if got := s.Get(SettingKindleEmail); got != "seeded@kindle.com" {
		t.Errorf("Seed did not set missing value: got %q", got)
	}
}

func TestHasValue(t *testing.T) {
	s := testStore(t)
	if s.HasValue(SettingKindleEmail) {
		t.Fatal("HasValue should be false before any value is set")
	}
	s.Set(map[string]string{SettingKindleEmail: "test@kindle.com"})
	if !s.HasValue(SettingKindleEmail) {
		t.Fatal("HasValue should be true after setting a value")
	}
}

func TestAllIncludesDefaults(t *testing.T) {
	s := testStore(t)
	all := s.All()
	if all[SettingZLibraryBaseURL] != "https://z-library.sk" {
		t.Errorf("All missing default for ZLibraryBaseURL")
	}
}

func TestAllSecretsDecrypted(t *testing.T) {
	s := testStore(t)
	s.Set(map[string]string{SettingOAuthClientSecret: "topsecret"})
	all := s.All()
	if all[SettingOAuthClientSecret] != "topsecret" {
		t.Errorf("All did not decrypt secret: got %q", all[SettingOAuthClientSecret])
	}
}

func TestSetOverwrites(t *testing.T) {
	s := testStore(t)
	s.Set(map[string]string{SettingKindleEmail: "first@kindle.com"})
	s.Set(map[string]string{SettingKindleEmail: "second@kindle.com"})
	if got := s.Get(SettingKindleEmail); got != "second@kindle.com" {
		t.Errorf("Set did not overwrite: got %q", got)
	}
}
