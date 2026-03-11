package scraper

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

// mockScraper is a test double for the Scraper interface.
type mockScraper struct {
	name     string
	results  []Result
	searchErr error
	downloadErr error
	downloaded  string // content to return on Download
}

func (m *mockScraper) Name() string { return m.name }

func (m *mockScraper) Search(_ context.Context, _, _ string) ([]Result, error) {
	return m.results, m.searchErr
}

func (m *mockScraper) Download(_ context.Context, _ Result) (io.ReadCloser, error) {
	if m.downloadErr != nil {
		return nil, m.downloadErr
	}
	return io.NopCloser(strings.NewReader(m.downloaded)), nil
}

func TestPickBestPrefersEpub(t *testing.T) {
	results := []Result{
		{Format: "pdf"},
		{Format: "mobi"},
		{Format: "epub"},
	}
	best := pickBest(results)
	if best.Format != "epub" {
		t.Errorf("pickBest: got %q, want epub", best.Format)
	}
}

func TestPickBestMobiOverPDF(t *testing.T) {
	results := []Result{
		{Format: "pdf", Title: "PDF"},
		{Format: "mobi", Title: "Mobi"},
	}
	best := pickBest(results)
	if best.Format != "mobi" {
		t.Errorf("pickBest: got %q, want mobi", best.Format)
	}
}

func TestPickBestSingleResult(t *testing.T) {
	results := []Result{{Format: "pdf", Title: "Only"}}
	best := pickBest(results)
	if best.Title != "Only" {
		t.Errorf("pickBest single: got %q", best.Title)
	}
}

func TestPipelineSuccess(t *testing.T) {
	s := &mockScraper{
		name:       "test",
		results:    []Result{{Title: "Dune", Format: "epub"}},
		downloaded: "epub-content",
	}
	rc, format, err := Pipeline(context.Background(), []Scraper{s}, "Dune", "Frank Herbert")
	if err != nil {
		t.Fatalf("Pipeline: %v", err)
	}
	defer rc.Close()
	if format != "epub" {
		t.Errorf("format: got %q, want epub", format)
	}
	body, _ := io.ReadAll(rc)
	if string(body) != "epub-content" {
		t.Errorf("body: got %q", body)
	}
}

func TestPipelineSkipsSearchError(t *testing.T) {
	failing := &mockScraper{name: "failing", searchErr: errors.New("network error")}
	succeeding := &mockScraper{
		name:       "succeeding",
		results:    []Result{{Format: "mobi"}},
		downloaded: "mobi-content",
	}
	_, format, err := Pipeline(context.Background(), []Scraper{failing, succeeding}, "Book", "Author")
	if err != nil {
		t.Fatalf("Pipeline: %v", err)
	}
	if format != "mobi" {
		t.Errorf("format: got %q, want mobi", format)
	}
}

func TestPipelineSkipsEmptyResults(t *testing.T) {
	empty := &mockScraper{name: "empty", results: nil}
	found := &mockScraper{
		name:       "found",
		results:    []Result{{Format: "epub"}},
		downloaded: "data",
	}
	_, _, err := Pipeline(context.Background(), []Scraper{empty, found}, "Book", "Author")
	if err != nil {
		t.Fatalf("Pipeline: %v", err)
	}
}

func TestPipelineSkipsDownloadError(t *testing.T) {
	badDownload := &mockScraper{
		name:        "baddownload",
		results:     []Result{{Format: "epub"}},
		downloadErr: errors.New("download failed"),
	}
	good := &mockScraper{
		name:       "good",
		results:    []Result{{Format: "mobi"}},
		downloaded: "data",
	}
	_, format, err := Pipeline(context.Background(), []Scraper{badDownload, good}, "Book", "Author")
	if err != nil {
		t.Fatalf("Pipeline: %v", err)
	}
	if format != "mobi" {
		t.Errorf("format: got %q, want mobi", format)
	}
}

func TestPipelineAllFail(t *testing.T) {
	s1 := &mockScraper{name: "s1", searchErr: errors.New("err1")}
	s2 := &mockScraper{name: "s2", results: nil}
	_, _, err := Pipeline(context.Background(), []Scraper{s1, s2}, "Book", "Author")
	if err == nil {
		t.Error("expected error when all scrapers fail")
	}
}

func TestPipelineEmpty(t *testing.T) {
	_, _, err := Pipeline(context.Background(), nil, "Book", "Author")
	if err == nil {
		t.Error("expected error with no scrapers")
	}
}
