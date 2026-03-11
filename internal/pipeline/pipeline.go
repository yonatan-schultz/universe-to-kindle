package pipeline

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"

	"universe-to-kindle/internal/converter"
	"universe-to-kindle/internal/db"
	"universe-to-kindle/internal/mailer"
	"universe-to-kindle/internal/scraper"
)

type bookConverter interface {
	Convert(inputPath, outputFormat string) (string, error)
}

type bookMailer interface {
	Send(ctx context.Context, to, subject, body, attachmentPath string) error
}

// Processor runs the full fetch → convert → deliver pipeline for a single book.
type Processor struct {
	scrapers    []scraper.Scraper
	converter   bookConverter
	mailer      bookMailer
	kindleEmail string
	downloadDir string
}

func New(
	scrapers []scraper.Scraper,
	conv *converter.Converter,
	mail *mailer.Mailer,
	kindleEmail string,
	downloadDir string,
) *Processor {
	return &Processor{
		scrapers:    scrapers,
		converter:   conv,
		mailer:      mail,
		kindleEmail: kindleEmail,
		downloadDir: downloadDir,
	}
}

// Run executes the full pipeline for the given book.
func (p *Processor) Run(ctx context.Context, book db.WatchedBook, database *sql.DB) error {
	log.Printf("pipeline: starting for %q by %s", book.Title, book.Author)

	if err := os.MkdirAll(p.downloadDir, 0755); err != nil {
		return fmt.Errorf("create download dir: %w", err)
	}

	// Stage 1: Fetch
	_ = db.UpdateStatus(database, book.ID, db.StatusFetching)
	rc, format, err := scraper.Pipeline(ctx, p.scrapers, book.Title, book.Author)
	if err != nil {
		return fmt.Errorf("scrape: %w", err)
	}
	defer rc.Close()

	rawPath := filepath.Join(p.downloadDir, sanitize(book.Title)+"."+format)
	if err := saveFile(rc, rawPath); err != nil {
		return fmt.Errorf("save download: %w", err)
	}
	defer os.Remove(rawPath)

	// Stage 2: Convert
	_ = db.UpdateStatus(database, book.ID, db.StatusConverting)
	convertedPath, err := p.converter.Convert(rawPath, "mobi")
	if err != nil {
		return fmt.Errorf("convert: %w", err)
	}
	if convertedPath != rawPath {
		defer os.Remove(convertedPath)
	}

	// Stage 3: Deliver
	_ = db.UpdateStatus(database, book.ID, db.StatusDelivering)
	subject := fmt.Sprintf("New book: %s", book.Title)
	body := fmt.Sprintf("Your book %q by %s has arrived.", book.Title, book.Author)
	if err := p.mailer.Send(ctx, p.kindleEmail, subject, body, convertedPath); err != nil {
		return fmt.Errorf("send: %w", err)
	}

	_ = db.UpdateStatus(database, book.ID, db.StatusDelivered)
	log.Printf("pipeline: delivered %q to %s", book.Title, p.kindleEmail)
	return nil
}

func saveFile(rc io.ReadCloser, path string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(f, rc)
	return err
}

func sanitize(s string) string {
	out := make([]byte, 0, len(s))
	for _, c := range s {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == ' ' || c == '-' {
			out = append(out, byte(c))
		}
	}
	if len(out) == 0 {
		return "book"
	}
	return string(out)
}
