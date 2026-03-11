package config

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

type Config struct {
	KindleEmail       string        `yaml:"kindle_email"`
	FromEmail         string        `yaml:"from_email"`
	GoogleOAuth       OAuthConfig   `yaml:"google_oauth"`
	GoogleBooksAPIKey  string        `yaml:"google_books_api_key"`
	HardcoverAPIKey    string        `yaml:"hardcover_api_key"`
	DBPath            string        `yaml:"db_path"`
	DownloadDir       string        `yaml:"download_dir"`
	Scrapers          ScraperConfig `yaml:"scrapers"`
	Server            ServerConfig  `yaml:"server"`
}

type OAuthConfig struct {
	ClientID     string `yaml:"client_id"`
	ClientSecret string `yaml:"client_secret"`
	TokenFile    string `yaml:"token_file"`
	RedirectURI  string `yaml:"redirect_uri"`
}

type ScraperConfig struct {
	ZLibrary ScraperCreds `yaml:"zlibrary"`
	Mobilism ScraperCreds `yaml:"mobilism"`
}

type ScraperCreds struct {
	BaseURL  string `yaml:"base_url"`
	Email    string `yaml:"email"`
	Password string `yaml:"password"`
	Username string `yaml:"username"`
}

type ServerConfig struct {
	Port int `yaml:"port"`
}

// ToSeedMap converts config values into the DB settings key map for seeding.
func (c *Config) ToSeedMap() map[string]string {
	return map[string]string{
		"kindle_email":             c.KindleEmail,
		"from_email":               c.FromEmail,
		"google_oauth_client_id":   c.GoogleOAuth.ClientID,
		"google_oauth_client_secret": c.GoogleOAuth.ClientSecret,
		"google_oauth_redirect_uri": c.GoogleOAuth.RedirectURI,
		"google_oauth_token_file":  c.GoogleOAuth.TokenFile,
		"google_books_api_key":     c.GoogleBooksAPIKey,
		"hardcover_api_key":        c.HardcoverAPIKey,
		"zlibrary_base_url":        c.Scrapers.ZLibrary.BaseURL,
		"zlibrary_email":           c.Scrapers.ZLibrary.Email,
		"zlibrary_password":        c.Scrapers.ZLibrary.Password,
		"mobilism_username":        c.Scrapers.Mobilism.Username,
		"mobilism_password":        c.Scrapers.Mobilism.Password,
		"download_dir":             c.DownloadDir,
	}
}

func Load(path string) (*Config, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open config: %w", err)
	}
	defer f.Close()

	var cfg Config
	if err := yaml.NewDecoder(f).Decode(&cfg); err != nil {
		return nil, fmt.Errorf("decode config: %w", err)
	}
	if cfg.DBPath == "" {
		cfg.DBPath = "universe-to-kindle.db"
	}
	if cfg.DownloadDir == "" {
		cfg.DownloadDir = "/tmp/universe-to-kindle"
	}
	if cfg.Server.Port == 0 {
		cfg.Server.Port = 8080
	}
	if cfg.GoogleOAuth.TokenFile == "" {
		cfg.GoogleOAuth.TokenFile = "token.json"
	}
	if cfg.GoogleOAuth.RedirectURI == "" {
		cfg.GoogleOAuth.RedirectURI = fmt.Sprintf("http://localhost:%d/oauth/callback", cfg.Server.Port)
	}
	if cfg.Scrapers.ZLibrary.BaseURL == "" {
		cfg.Scrapers.ZLibrary.BaseURL = "https://z-library.sk"
	}
	return &cfg, nil
}
