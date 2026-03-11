package scraper

import (
	"context"
	"fmt"
	"io"
)

// Result is a downloadable book found by a scraper.
type Result struct {
	Title  string
	Author string
	URL    string
	Format string // "epub", "mobi", "pdf"
	Source string
}

// Scraper can search for and download books.
type Scraper interface {
	Name() string
	Search(ctx context.Context, title, author string) ([]Result, error)
	Download(ctx context.Context, result Result) (io.ReadCloser, error)
}

// Pipeline tries each scraper in order, returning the first successful download.
// It returns the data stream, the file format, and any error.
func Pipeline(ctx context.Context, scrapers []Scraper, title, author string) (io.ReadCloser, string, error) {
	var lastErr error
	for _, s := range scrapers {
		results, err := s.Search(ctx, title, author)
		if err != nil {
			lastErr = fmt.Errorf("%s search: %w", s.Name(), err)
			continue
		}
		if len(results) == 0 {
			lastErr = fmt.Errorf("%s: no results", s.Name())
			continue
		}

		// Prefer epub > mobi > pdf
		best := pickBest(results)
		rc, err := s.Download(ctx, best)
		if err != nil {
			lastErr = fmt.Errorf("%s download: %w", s.Name(), err)
			continue
		}
		return rc, best.Format, nil
	}
	return nil, "", fmt.Errorf("all scrapers failed: %w", lastErr)
}

func pickBest(results []Result) Result {
	order := map[string]int{"epub": 0, "mobi": 1, "pdf": 2}
	best := results[0]
	for _, r := range results[1:] {
		if order[r.Format] < order[best.Format] {
			best = r
		}
	}
	return best
}
