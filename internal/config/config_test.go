package config

import (
	"os"
	"path/filepath"
	"testing"
)

func writeYAML(t *testing.T, content string) string {
	t.Helper()
	f := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(f, []byte(content), 0600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return f
}

func TestLoadMinimal(t *testing.T) {
	path := writeYAML(t, "kindle_email: test@kindle.com\n")
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.KindleEmail != "test@kindle.com" {
		t.Errorf("KindleEmail: got %q", cfg.KindleEmail)
	}
}

func TestLoadDefaults(t *testing.T) {
	path := writeYAML(t, "{}\n")
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Server.Port != 8080 {
		t.Errorf("default port: got %d", cfg.Server.Port)
	}
	if cfg.DownloadDir != "/tmp/universe-to-kindle" {
		t.Errorf("default download dir: got %q", cfg.DownloadDir)
	}
	if cfg.GoogleOAuth.TokenFile != "token.json" {
		t.Errorf("default token file: got %q", cfg.GoogleOAuth.TokenFile)
	}
	if cfg.Scrapers.ZLibrary.BaseURL != "https://z-library.sk" {
		t.Errorf("default zlibrary url: got %q", cfg.Scrapers.ZLibrary.BaseURL)
	}
}

func TestLoadRedirectURIDefaultsToPort(t *testing.T) {
	path := writeYAML(t, "server:\n  port: 9090\n")
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.GoogleOAuth.RedirectURI != "http://localhost:9090/oauth/callback" {
		t.Errorf("redirect URI: got %q", cfg.GoogleOAuth.RedirectURI)
	}
}

func TestLoadMissingFile(t *testing.T) {
	_, err := Load("/nonexistent/config.yaml")
	if err == nil {
		t.Error("expected error for missing file")
	}
}

func TestLoadInvalidYAML(t *testing.T) {
	path := writeYAML(t, ":\tinvalid: yaml:\n")
	_, err := Load(path)
	if err == nil {
		t.Error("expected error for invalid YAML")
	}
}

func TestToSeedMap(t *testing.T) {
	cfg := &Config{
		KindleEmail: "kindle@test.com",
		FromEmail:   "from@test.com",
		GoogleOAuth: OAuthConfig{
			ClientID:     "client-id",
			ClientSecret: "client-secret",
			TokenFile:    "/data/token.json",
			RedirectURI:  "http://localhost:8080/oauth/callback",
		},
		GoogleBooksAPIKey: "gb-key",
		HardcoverAPIKey:   "hc-key",
		DownloadDir:       "/data/downloads",
		Scrapers: ScraperConfig{
			ZLibrary: ScraperCreds{BaseURL: "https://z-library.sk", Email: "z@test.com", Password: "zpass"},
			Mobilism: ScraperCreds{Username: "mobuser", Password: "mobpass"},
		},
	}

	m := cfg.ToSeedMap()

	checks := map[string]string{
		"kindle_email":               "kindle@test.com",
		"from_email":                 "from@test.com",
		"google_oauth_client_id":     "client-id",
		"google_oauth_client_secret": "client-secret",
		"google_books_api_key":       "gb-key",
		"hardcover_api_key":          "hc-key",
		"download_dir":               "/data/downloads",
		"zlibrary_base_url":          "https://z-library.sk",
		"mobilism_username":          "mobuser",
	}
	for key, want := range checks {
		if got := m[key]; got != want {
			t.Errorf("ToSeedMap[%q]: got %q, want %q", key, got, want)
		}
	}
}
