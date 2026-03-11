package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"universe-to-kindle/internal/config"
	"universe-to-kindle/internal/converter"
	"universe-to-kindle/internal/crypto"
	"universe-to-kindle/internal/db"
	"universe-to-kindle/internal/mailer"
	"universe-to-kindle/internal/pipeline"
	"universe-to-kindle/internal/scraper"
	"universe-to-kindle/internal/watcher"
	"universe-to-kindle/internal/web/handlers"
)

func main() {
	cfgPath := "config.yaml"
	if len(os.Args) > 1 {
		cfgPath = os.Args[1]
	}

	cfg, err := config.Load(cfgPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	database, err := db.Open(cfg.DBPath)
	if err != nil {
		log.Fatalf("open db: %v", err)
	}
	defer database.Close()

	// Load or generate the encryption key for sensitive settings.
	// Set ENCRYPTION_KEY env var (32-byte hex) to supply an explicit key,
	// otherwise a key is auto-generated and stored alongside the database.
	keyPath := filepath.Join(filepath.Dir(cfg.DBPath), ".key")
	enc, err := crypto.LoadOrCreate(keyPath)
	if err != nil {
		log.Fatalf("encryption key: %v", err)
	}

	store := db.NewSettingsStore(database, enc)

	// Seed DB from config.yaml on first run (idempotent).
	if err := store.Seed(cfg.ToSeedMap()); err != nil {
		log.Printf("seed settings: %v", err)
	}

	conv, convErr := converter.New()
	if convErr != nil {
		log.Printf("WARNING: %v — books cannot be converted until Calibre is installed", convErr)
	}

	buildPipeline := func() (*pipeline.Processor, error) {
		if conv == nil {
			return nil, fmt.Errorf("calibre not available")
		}
		s := store.All()
		mail := mailer.New(
			s[db.SettingOAuthClientID],
			s[db.SettingOAuthClientSecret],
			s[db.SettingOAuthRedirectURI],
			s[db.SettingOAuthTokenFile],
			s[db.SettingFromEmail],
		)
		scrapers := []scraper.Scraper{
			scraper.NewArchiveOrg(),
			scraper.NewZLibrary(
				s[db.SettingZLibraryBaseURL],
				s[db.SettingZLibraryEmail],
				s[db.SettingZLibraryPassword],
			),
			scraper.NewMobilism(
				s[db.SettingMobilismUsername],
				s[db.SettingMobilismPassword],
			),
		}
		return pipeline.New(scrapers, conv, mail, s[db.SettingKindleEmail], s[db.SettingDownloadDir]), nil
	}

	w := watcher.New(database, func(ctx context.Context, book db.WatchedBook) error {
		proc, err := buildPipeline()
		if err != nil {
			return err
		}
		return proc.Run(ctx, book, database)
	})
	w.Start()
	defer w.Stop()

	h, err := handlers.New(database, store)
	if err != nil {
		log.Fatalf("init handlers: %v", err)
	}

	r := chi.NewRouter()
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(securityHeaders)

	r.Get("/", h.Index)
	r.Get("/search", h.Search)
	r.Get("/watchlist", h.WatchList)
	r.Post("/watch", h.Watch)
	r.Post("/unwatch", h.Unwatch)
	r.Get("/settings", h.Settings)
	r.Post("/settings", h.SaveSettings)
	r.Get("/settings/test/gmail", h.TestGmail)
	r.Get("/settings/test/google-books", h.TestGoogleBooks)
	r.Get("/settings/test/hardcover", h.TestHardcover)
	r.Get("/oauth/start", h.OAuthStart)
	r.Get("/oauth/callback", h.OAuthCallback)

	addr := fmt.Sprintf(":%d", cfg.Server.Port)
	log.Printf("Listening on http://localhost%s", addr)
	if err := http.ListenAndServe(addr, r); err != nil {
		log.Fatalf("server: %v", err)
	}
}

// securityHeaders adds defensive HTTP headers to every response.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		// Prevent the page from being embedded in an iframe (clickjacking).
		h.Set("X-Frame-Options", "DENY")
		// Stop browsers from MIME-sniffing the content type.
		h.Set("X-Content-Type-Options", "nosniff")
		// Don't send Referer headers to external sites.
		h.Set("Referrer-Policy", "same-origin")
		// Only allow resources from self + the two CDNs we use.
		// unsafe-inline is required because templates use <style> blocks.
		h.Set("Content-Security-Policy",
			"default-src 'self'; "+
				"style-src 'self' 'unsafe-inline' cdn.jsdelivr.net; "+
				"script-src 'self' 'unsafe-inline' unpkg.com; "+
				"img-src 'self' data: https:; "+
				"connect-src 'self';",
		)
		// Tell browsers this should only be accessed over HTTPS (respected by proxies).
		h.Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains")
		next.ServeHTTP(w, r)
	})
}
