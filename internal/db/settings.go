package db

import (
	"database/sql"
	"log"

	"universe-to-kindle/internal/crypto"
)

// Known setting keys.
const (
	SettingKindleEmail       = "kindle_email"
	SettingFromEmail         = "from_email"
	SettingOAuthClientID     = "google_oauth_client_id"
	SettingOAuthClientSecret = "google_oauth_client_secret"
	SettingOAuthRedirectURI  = "google_oauth_redirect_uri"
	SettingOAuthTokenFile    = "google_oauth_token_file"
	SettingGoogleBooksAPIKey = "google_books_api_key"
	SettingHardcoverAPIKey   = "hardcover_api_key"
	SettingZLibraryBaseURL   = "zlibrary_base_url"
	SettingZLibraryEmail     = "zlibrary_email"
	SettingZLibraryPassword  = "zlibrary_password"
	SettingMobilismUsername  = "mobilism_username"
	SettingMobilismPassword  = "mobilism_password"
	SettingDownloadDir       = "download_dir"
)

// secretKeys are encrypted before writing to the DB.
var secretKeys = map[string]bool{
	SettingOAuthClientSecret: true,
	SettingHardcoverAPIKey:   true,
	SettingZLibraryPassword:  true,
	SettingMobilismPassword:  true,
}

var settingDefaults = map[string]string{
	SettingZLibraryBaseURL:  "https://z-library.sk",
	SettingOAuthTokenFile:   "/data/token.json",
	SettingDownloadDir:      "/data/downloads",
	SettingOAuthRedirectURI: "http://localhost:8080/oauth/callback",
}

// SettingsStore reads and writes settings with transparent encryption of secrets.
type SettingsStore struct {
	db  *sql.DB
	enc *crypto.Encryptor
}

// NewSettingsStore creates a SettingsStore backed by db and enc.
func NewSettingsStore(db *sql.DB, enc *crypto.Encryptor) *SettingsStore {
	return &SettingsStore{db: db, enc: enc}
}

// Get returns the decrypted value for key, falling back to its default or "".
func (s *SettingsStore) Get(key string) string {
	var raw string
	if err := s.db.QueryRow("SELECT value FROM settings WHERE key = ?", key).Scan(&raw); err != nil {
		return settingDefaults[key]
	}
	return s.decrypt(key, raw)
}

// All returns every setting, decrypted, merged with defaults.
func (s *SettingsStore) All() map[string]string {
	out := make(map[string]string, len(settingDefaults))
	for k, v := range settingDefaults {
		out[k] = v
	}
	rows, err := s.db.Query("SELECT key, value FROM settings")
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if rows.Scan(&k, &v) == nil {
			out[k] = s.decrypt(k, v)
		}
	}
	return out
}

// Set upserts multiple settings atomically, encrypting secrets before storage.
func (s *SettingsStore) Set(settings map[string]string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	stmt, err := tx.Prepare(
		`INSERT INTO settings (key, value) VALUES (?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
	)
	if err != nil {
		tx.Rollback()
		return err
	}
	defer stmt.Close()

	for k, v := range settings {
		stored, err := s.encrypt(k, v)
		if err != nil {
			tx.Rollback()
			return err
		}
		if _, err := stmt.Exec(k, stored); err != nil {
			tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// Seed writes initial values only when the key is not already present.
// Used to migrate values from config.yaml on first run.
func (s *SettingsStore) Seed(initial map[string]string) error {
	for k, v := range initial {
		if v == "" {
			continue
		}
		var existing string
		if err := s.db.QueryRow("SELECT value FROM settings WHERE key = ?", k).Scan(&existing); err == nil {
			continue // already set — never overwrite
		}
		stored, err := s.encrypt(k, v)
		if err != nil {
			return err
		}
		if _, err := s.db.Exec(
			`INSERT INTO settings (key, value) VALUES (?, ?)
			 ON CONFLICT(key) DO NOTHING`, k, stored,
		); err != nil {
			return err
		}
	}
	return nil
}

func (s *SettingsStore) encrypt(key, value string) (string, error) {
	if !secretKeys[key] || value == "" {
		return value, nil
	}
	return s.enc.Encrypt(value)
}

func (s *SettingsStore) decrypt(key, value string) string {
	if !secretKeys[key] || value == "" {
		return value
	}
	plain, err := s.enc.Decrypt(value)
	if err != nil {
		log.Printf("settings: failed to decrypt %q: %v", key, err)
		return "" // return empty rather than leaking ciphertext
	}
	return plain
}

// HasValue returns true if the setting is non-empty (without decrypting, for UI hints).
func (s *SettingsStore) HasValue(key string) bool {
	var raw string
	return s.db.QueryRow("SELECT value FROM settings WHERE key = ?", key).Scan(&raw) == nil && raw != ""
}
