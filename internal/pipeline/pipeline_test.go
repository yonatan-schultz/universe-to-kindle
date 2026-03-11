package pipeline

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"universe-to-kindle/internal/db"
	"universe-to-kindle/internal/scraper"
)

// ---- mock implementations ----

type mockScraper struct {
	name    string
	results []scraper.Result
	content string
	err     error
}

func (m *mockScraper) Name() string { return m.name }
func (m *mockScraper) Search(_ context.Context, _, _ string) ([]scraper.Result, error) {
	return m.results, m.err
}
func (m *mockScraper) Download(_ context.Context, _ scraper.Result) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader(m.content)), nil
}

type mockConverter struct {
	outputPath string
	err        error
}

func (m *mockConverter) Convert(input, _ string) (string, error) {
	if m.err != nil {
		return "", m.err
	}
	if m.outputPath != "" {
		return m.outputPath, nil
	}
	return input, nil // same-format pass-through
}

type mockMailer struct {
	err error
}

func (m *mockMailer) Send(_ context.Context, _, _, _, _ string) error {
	return m.err
}

// ---- sanitize tests ----

func TestSanitize(t *testing.T) {
	cases := [][2]string{
		{"Foundation", "Foundation"},
		{"Hello World!", "Hello World"},
		{"Book: A Story", "Book A Story"},
		{"Dune (1965)", "Dune 1965"},
		{"Ender's Game", "Enders Game"},
	}
	for _, tc := range cases {
		got := sanitize(tc[0])
		if got != tc[1] {
			t.Errorf("sanitize(%q) = %q, want %q", tc[0], got, tc[1])
		}
	}
}

// ---- Run tests ----

func TestRunSuccess(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()

	book := db.WatchedBook{ID: "ol_1", Title: "Foundation", Author: "Isaac Asimov"}
	if err := db.AddBook(database, book); err != nil {
		t.Fatalf("AddBook: %v", err)
	}

	s := &mockScraper{
		name:    "test",
		results: []scraper.Result{{Format: "epub", Title: "Foundation"}},
		content: "epub content",
	}
	p := &Processor{
		scrapers:    []scraper.Scraper{s},
		converter:   &mockConverter{},
		mailer:      &mockMailer{},
		kindleEmail: "test@kindle.com",
		downloadDir: t.TempDir(),
	}

	if err := p.Run(context.Background(), book, database); err != nil {
		t.Fatalf("Run: %v", err)
	}

	got, _ := db.GetBook(database, "ol_1")
	if got.Status != db.StatusDelivered {
		t.Errorf("final status: got %q, want delivered", got.Status)
	}
}

func TestRunScrapeFails(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()

	book := db.WatchedBook{ID: "ol_1", Title: "Foundation", Author: "Isaac Asimov"}
	db.AddBook(database, book)

	s := &mockScraper{name: "fail", err: errors.New("no results")}
	p := &Processor{
		scrapers:    []scraper.Scraper{s},
		converter:   &mockConverter{},
		mailer:      &mockMailer{},
		kindleEmail: "test@kindle.com",
		downloadDir: t.TempDir(),
	}

	if err := p.Run(context.Background(), book, database); err == nil {
		t.Error("expected error when scraping fails")
	}
}

func TestRunConverterFails(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()

	book := db.WatchedBook{ID: "ol_1", Title: "Foundation", Author: "Isaac Asimov"}
	db.AddBook(database, book)

	s := &mockScraper{
		name:    "ok",
		results: []scraper.Result{{Format: "epub"}},
		content: "epub content",
	}
	p := &Processor{
		scrapers:    []scraper.Scraper{s},
		converter:   &mockConverter{err: errors.New("calibre unavailable")},
		mailer:      &mockMailer{},
		kindleEmail: "test@kindle.com",
		downloadDir: t.TempDir(),
	}

	if err := p.Run(context.Background(), book, database); err == nil {
		t.Error("expected error when converter fails")
	}
}

func TestRunMailerFails(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()

	book := db.WatchedBook{ID: "ol_1", Title: "Foundation", Author: "Isaac Asimov"}
	db.AddBook(database, book)

	s := &mockScraper{
		name:    "ok",
		results: []scraper.Result{{Format: "epub"}},
		content: "epub content",
	}
	p := &Processor{
		scrapers:    []scraper.Scraper{s},
		converter:   &mockConverter{},
		mailer:      &mockMailer{err: errors.New("gmail error")},
		kindleEmail: "test@kindle.com",
		downloadDir: t.TempDir(),
	}

	if err := p.Run(context.Background(), book, database); err == nil {
		t.Error("expected error when mailer fails")
	}
}
