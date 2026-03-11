// Package search provides a multi-source book search client.
// Sources are queried in parallel; results are merged and deduplicated by ISBN,
// falling back to a normalised title+author key.
package search

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Book is a normalised book record from any search source.
type Book struct {
	// ID is prefixed with the source: "gb_", "ol_", "hc_"
	ID          string
	Title       string
	Author      string
	Series      string
	SeriesPos   float64
	ReleaseDate *time.Time
	CoverURL    string
	Description string
	ISBN        string
}

// source is implemented by each backend.
type source interface {
	search(ctx context.Context, query, filter string) ([]Book, error)
	getBook(ctx context.Context, id string) (*Book, error)
	// prefix returns the ID prefix this source owns ("gb_", "ol_", "hc_")
	prefix() string
}

// Client queries multiple sources and merges results.
type Client struct {
	http    *http.Client
	sources []source
}

// Config holds optional API credentials for search sources.
type Config struct {
	GoogleBooksAPIKey string
	HardcoverAPIKey   string
}

// NewClient builds a Client from the given config.
// Open Library is always active. Other sources require credentials.
func NewClient(cfg Config) *Client {
	hc := &http.Client{Timeout: 10 * time.Second}
	c := &Client{http: hc}

	c.sources = append(c.sources, &openLibrary{http: hc})
	c.sources = append(c.sources, &googleBooks{http: hc, apiKey: cfg.GoogleBooksAPIKey})

	if cfg.HardcoverAPIKey != "" {
		c.sources = append(c.sources, &hardcover{http: hc, apiKey: cfg.HardcoverAPIKey})
	}

	return c
}

// Search queries all sources in parallel and returns merged, deduplicated results.
func (c *Client) Search(query string) ([]Book, error) {
	return c.search(context.Background(), query, "")
}

func (c *Client) SearchWithContext(ctx context.Context, query string) ([]Book, error) {
	return c.search(ctx, query, "")
}

func (c *Client) SearchByAuthor(author string) ([]Book, error) {
	return c.search(context.Background(), author, "author")
}

func (c *Client) SearchByTitle(title string) ([]Book, error) {
	return c.search(context.Background(), title, "title")
}

func (c *Client) SearchBySeries(series string) ([]Book, error) {
	return c.search(context.Background(), series, "series")
}

// GetVolume fetches a single book by its prefixed ID (e.g. "hc_12345").
func (c *Client) GetVolume(id string) (*Book, error) {
	for _, s := range c.sources {
		if strings.HasPrefix(id, s.prefix()) {
			return s.getBook(context.Background(), id)
		}
	}
	// Unknown prefix — try all sources.
	for _, s := range c.sources {
		b, err := s.getBook(context.Background(), id)
		if err == nil && b != nil {
			return b, nil
		}
	}
	return nil, nil
}

func (c *Client) search(ctx context.Context, query, filter string) ([]Book, error) {
	type result struct {
		books []Book
		err   error
	}

	ch := make(chan result, len(c.sources))
	var wg sync.WaitGroup
	for _, s := range c.sources {
		s := s
		wg.Add(1)
		go func() {
			defer wg.Done()
			books, err := s.search(ctx, query, filter)
			ch <- result{books, err}
		}()
	}
	wg.Wait()
	close(ch)

	var all []Book
	for r := range ch {
		if r.err == nil {
			all = append(all, r.books...)
		}
	}
	return deduplicate(all), nil
}

// deduplicate removes duplicate books, preferring entries with more metadata.
// Primary key: ISBN-13. Fallback: normalised title + first author surname.
func deduplicate(books []Book) []Book {
	isbnSeen := map[string]int{}  // isbn → index in out
	keySeen := map[string]int{}   // normalised key → index in out
	out := make([]Book, 0, len(books))

	for _, b := range books {
		if b.ISBN != "" {
			if idx, ok := isbnSeen[b.ISBN]; ok {
				out[idx] = merge(out[idx], b)
				continue
			}
		}

		key := normalKey(b.Title, b.Author)
		if idx, ok := keySeen[key]; ok {
			out[idx] = merge(out[idx], b)
			continue
		}

		idx := len(out)
		out = append(out, b)
		if b.ISBN != "" {
			isbnSeen[b.ISBN] = idx
		}
		keySeen[key] = idx
	}
	return out
}

// merge combines two records for the same book, keeping the best fields.
// Priority order for each field: hc_ > gb_ > ol_ (Hardcover has richest data).
func merge(a, b Book) Book {
	if rank(b.ID) > rank(a.ID) {
		a, b = b, a // a is now the higher-priority record
	}
	if a.Series == "" {
		a.Series = b.Series
	}
	if a.SeriesPos == 0 {
		a.SeriesPos = b.SeriesPos
	}
	if a.ReleaseDate == nil {
		a.ReleaseDate = b.ReleaseDate
	}
	if a.CoverURL == "" {
		a.CoverURL = b.CoverURL
	}
	if a.Description == "" {
		a.Description = b.Description
	}
	if a.ISBN == "" {
		a.ISBN = b.ISBN
	}
	return a
}

func rank(id string) int {
	switch {
	case strings.HasPrefix(id, "hc_"):
		return 3
	case strings.HasPrefix(id, "gb_"):
		return 2
	default: // ol_
		return 1
	}
}

func normalKey(title, author string) string {
	return normalize(title) + "|" + normalizeAuthor(author)
}

func normalize(s string) string {
	s = strings.ToLower(s)
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func normalizeAuthor(s string) string {
	// Handle "Lastname, Firstname" format — surname is before the comma.
	if idx := strings.Index(s, ","); idx != -1 {
		return normalize(s[:idx])
	}
	// Otherwise use the last word as a surname approximation.
	parts := strings.Fields(s)
	if len(parts) == 0 {
		return ""
	}
	return normalize(parts[len(parts)-1])
}

func parseDate(s string) *time.Time {
	formats := []string{"2006-01-02", "2006-01", "2006"}
	for _, f := range formats {
		t, err := time.Parse(f, s)
		if err == nil {
			return &t
		}
	}
	return nil
}
