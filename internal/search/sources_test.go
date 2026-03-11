package search

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

// redirectTransport rewrites every outgoing request to point at target,
// preserving the path and query. This lets us intercept hardcoded API URLs.
type redirectTransport struct {
	target *url.URL
}

func (t *redirectTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.URL.Scheme = t.target.Scheme
	req.URL.Host = t.target.Host
	return http.DefaultTransport.RoundTrip(req)
}

func testClient(srv *httptest.Server) *http.Client {
	u, _ := url.Parse(srv.URL)
	return &http.Client{Transport: &redirectTransport{target: u}}
}

// ---- Google Books ----

func TestGoogleBooksSearch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"items": []any{
				map[string]any{
					"id": "vol1",
					"volumeInfo": map[string]any{
						"title":         "Foundation",
						"authors":       []string{"Isaac Asimov"},
						"publishedDate": "1951",
						"industryIdentifiers": []any{
							map[string]any{"type": "ISBN_13", "identifier": "9780553382579"},
						},
						"imageLinks": map[string]any{"thumbnail": "http://books.google.com/cover.jpg"},
					},
				},
			},
		})
	}))
	defer srv.Close()

	g := &googleBooks{http: testClient(srv), apiKey: "test"}
	books, err := g.search(context.Background(), "foundation", "")
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(books) != 1 {
		t.Fatalf("expected 1 book, got %d", len(books))
	}
	b := books[0]
	if b.ID != "gb_vol1" {
		t.Errorf("ID: got %q", b.ID)
	}
	if b.Title != "Foundation" {
		t.Errorf("Title: got %q", b.Title)
	}
	if b.Author != "Isaac Asimov" {
		t.Errorf("Author: got %q", b.Author)
	}
	if b.ISBN != "9780553382579" {
		t.Errorf("ISBN: got %q", b.ISBN)
	}
	// HTTP cover URL must be upgraded to HTTPS.
	if b.CoverURL != "https://books.google.com/cover.jpg" {
		t.Errorf("CoverURL not upgraded to HTTPS: %q", b.CoverURL)
	}
	if b.ReleaseDate == nil || b.ReleaseDate.Year() != 1951 {
		t.Errorf("ReleaseDate: got %v", b.ReleaseDate)
	}
}

func TestGoogleBooksGetBook(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"id": "vol42",
			"volumeInfo": map[string]any{
				"title":   "Dune",
				"authors": []string{"Frank Herbert"},
			},
		})
	}))
	defer srv.Close()

	g := &googleBooks{http: testClient(srv)}
	b, err := g.getBook(context.Background(), "gb_vol42")
	if err != nil {
		t.Fatalf("getBook: %v", err)
	}
	if b.Title != "Dune" {
		t.Errorf("Title: got %q", b.Title)
	}
}

func TestGoogleBooksSearchEmpty(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{})
	}))
	defer srv.Close()

	g := &googleBooks{http: testClient(srv)}
	books, err := g.search(context.Background(), "nothing", "")
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(books) != 0 {
		t.Errorf("expected 0 books, got %d", len(books))
	}
}

// ---- Open Library ----

func TestOpenLibrarySearch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"docs": []any{
				map[string]any{
					"key":               "/works/OL27448W",
					"title":             "The Hobbit",
					"author_name":       []string{"J.R.R. Tolkien"},
					"first_publish_year": 1937,
					"isbn":              []string{"9780547928227"},
					"cover_i":           258523,
					"series":            []string{"Middle-earth"},
				},
			},
		})
	}))
	defer srv.Close()

	o := &openLibrary{http: testClient(srv)}
	books, err := o.search(context.Background(), "hobbit", "")
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(books) != 1 {
		t.Fatalf("expected 1 book, got %d", len(books))
	}
	b := books[0]
	if b.ID != "ol_/works/OL27448W" {
		t.Errorf("ID: got %q", b.ID)
	}
	if b.Title != "The Hobbit" {
		t.Errorf("Title: got %q", b.Title)
	}
	if b.ISBN != "9780547928227" {
		t.Errorf("ISBN: got %q", b.ISBN)
	}
	if b.Series != "Middle-earth" {
		t.Errorf("Series: got %q", b.Series)
	}
	if b.ReleaseDate == nil || b.ReleaseDate.Year() != 1937 {
		t.Errorf("ReleaseDate: got %v", b.ReleaseDate)
	}
}

func TestOpenLibraryGetBook(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"key":         "/works/OL27448W",
			"title":       "The Hobbit",
			"description": "A fantasy novel.",
			"covers":      []int{258523},
			"subjects":    []string{"Fantasy #1"},
		})
	}))
	defer srv.Close()

	o := &openLibrary{http: testClient(srv)}
	b, err := o.getBook(context.Background(), "ol_/works/OL27448W")
	if err != nil {
		t.Fatalf("getBook: %v", err)
	}
	if b.Title != "The Hobbit" {
		t.Errorf("Title: got %q", b.Title)
	}
	if b.Description != "A fantasy novel." {
		t.Errorf("Description: got %q", b.Description)
	}
	if b.CoverURL == "" {
		t.Error("CoverURL should be set when covers present")
	}
}

func TestOpenLibraryDescriptionObject(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"key":         "/works/OL1W",
			"title":       "Book",
			"description": map[string]any{"type": "/type/text", "value": "Object description."},
		})
	}))
	defer srv.Close()

	o := &openLibrary{http: testClient(srv)}
	b, err := o.getBook(context.Background(), "ol_/works/OL1W")
	if err != nil {
		t.Fatalf("getBook: %v", err)
	}
	if b.Description != "Object description." {
		t.Errorf("Description (object form): got %q", b.Description)
	}
}

// ---- Hardcover ----

func TestHardcoverSearch(t *testing.T) {
	hits := map[string]any{
		"hits": []any{
			map[string]any{
				"document": map[string]any{
					"id":           json.Number("42"),
					"title":        "Mistborn",
					"author_names": []string{"Brandon Sanderson"},
					"isbn_13":      "9780765311788",
					"release_date": "2006-07-17",
					"series_names": []string{"Mistborn"},
				},
			},
		},
	}
	hitsJSON, _ := json.Marshal(hits)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"search": map[string]any{
					"results": json.RawMessage(hitsJSON),
				},
			},
		})
	}))
	defer srv.Close()

	h := &hardcover{http: testClient(srv), apiKey: "test-key"}
	books, err := h.search(context.Background(), "mistborn", "")
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(books) != 1 {
		t.Fatalf("expected 1 book, got %d", len(books))
	}
	b := books[0]
	if b.ID != "hc_42" {
		t.Errorf("ID: got %q", b.ID)
	}
	if b.Title != "Mistborn" {
		t.Errorf("Title: got %q", b.Title)
	}
	if b.Series != "Mistborn" {
		t.Errorf("Series: got %q", b.Series)
	}
	if b.ISBN != "9780765311788" {
		t.Errorf("ISBN: got %q", b.ISBN)
	}
	if b.ReleaseDate == nil || b.ReleaseDate.Year() != 2006 {
		t.Errorf("ReleaseDate: got %v", b.ReleaseDate)
	}
}

func TestHardcoverGetBook(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"books": []any{
					map[string]any{
						"id":    42,
						"title": "Mistborn",
						"contributions": []any{
							map[string]any{"author": map[string]any{"name": "Brandon Sanderson"}},
						},
						"book_series": []any{
							map[string]any{
								"series_position": 1.0,
								"series":          map[string]any{"name": "Mistborn"},
							},
						},
						"book_isbns":   []any{map[string]any{"isbn13": "9780765311788"}},
						"release_date": "2006-07-17",
					},
				},
			},
		})
	}))
	defer srv.Close()

	h := &hardcover{http: testClient(srv), apiKey: "test-key"}
	b, err := h.getBook(context.Background(), "hc_42")
	if err != nil {
		t.Fatalf("getBook: %v", err)
	}
	if b.Title != "Mistborn" {
		t.Errorf("Title: got %q", b.Title)
	}
	if b.Author != "Brandon Sanderson" {
		t.Errorf("Author: got %q", b.Author)
	}
	if b.Series != "Mistborn" || b.SeriesPos != 1.0 {
		t.Errorf("Series: %q pos %v", b.Series, b.SeriesPos)
	}
}

func TestHardcoverAPIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"errors": []any{map[string]any{"message": "unauthorized"}},
		})
	}))
	defer srv.Close()

	h := &hardcover{http: testClient(srv), apiKey: "bad-key"}
	_, err := h.search(context.Background(), "anything", "")
	if err == nil {
		t.Error("expected error from API error response")
	}
}
