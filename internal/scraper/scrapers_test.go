package scraper

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

// redirectTransport rewrites every outgoing request to the given target,
// preserving path and query. Lets us intercept hardcoded URLs in scrapers.
type redirectTransport struct {
	target *url.URL
}

func (t *redirectTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.URL.Scheme = t.target.Scheme
	req.URL.Host = t.target.Host
	return http.DefaultTransport.RoundTrip(req)
}

func redirectClient(srv *httptest.Server) *http.Client {
	u, _ := url.Parse(srv.URL)
	jar, _ := cookiejar.New(nil)
	return &http.Client{
		Transport: &redirectTransport{target: u},
		Timeout:   5 * time.Second,
		Jar:       jar,
	}
}

// ---- detectFormat ----

func TestDetectFormat(t *testing.T) {
	cases := map[string]string{
		"EPUB":     "epub",
		"epub zip": "epub",
		"MOBI":     "mobi",
		"AZW3":     "mobi",
		"PDF":      "pdf",
		"unknown":  "",
		"":         "",
	}
	for input, want := range cases {
		got := detectFormat(input)
		if got != want {
			t.Errorf("detectFormat(%q) = %q, want %q", input, got, want)
		}
	}
}

// ---- ZLibrary ----

func TestZLibraryName(t *testing.T) {
	z := NewZLibrary("https://z-library.sk", "", "")
	if z.Name() != "z-library" {
		t.Errorf("Name: got %q", z.Name())
	}
}

func TestZLibraryLoginSkippedWhenNoEmail(t *testing.T) {
	// With no email, login should be a no-op (never hits the network).
	z := NewZLibrary("http://unreachable.invalid", "", "")
	if err := z.login(context.Background()); err != nil {
		t.Errorf("login with no email should be no-op, got: %v", err)
	}
}

func TestZLibraryLoginSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	z := NewZLibrary(srv.URL, "user@test.com", "pass")
	if err := z.login(context.Background()); err != nil {
		t.Fatalf("login: %v", err)
	}
	if !z.loggedIn {
		t.Error("loggedIn should be true after successful login")
	}
}

func TestZLibraryLoginFailsOnHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	z := NewZLibrary(srv.URL, "user@test.com", "wrongpass")
	if err := z.login(context.Background()); err == nil {
		t.Error("expected error on login HTTP 401")
	}
}

func TestZLibrarySearchNoResults(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><body></body></html>`)
	}))
	defer srv.Close()

	z := NewZLibrary(srv.URL, "", "")
	results, err := z.Search(context.Background(), "Dune", "Herbert")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(results) != 0 {
		t.Errorf("expected 0 results, got %d", len(results))
	}
}

func TestZLibrarySearchWithResults(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><body>
			<div class="resItemBox" itemtype="http://schema.org/Book">
				<h3 class="title"><a href="/book/1">Foundation</a></h3>
				<div class="authors">Isaac Asimov</div>
				<a class="book-cover" href="/book/1">Cover</a>
				<div class="property_files"><div class="property__value">EPUB</div></div>
			</div>
		</body></html>`)
	}))
	defer srv.Close()

	z := NewZLibrary(srv.URL, "", "")
	results, err := z.Search(context.Background(), "Foundation", "Asimov")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(results) == 0 {
		t.Fatal("expected at least 1 result")
	}
	if results[0].Format != "epub" {
		t.Errorf("Format: got %q, want epub", results[0].Format)
	}
}

func TestZLibraryDownloadSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/book/1":
			// Book page with download link.
			fmt.Fprint(w, `<html><body>
				<a class="btn-primary" href="/dl/abc123">Download</a>
			</body></html>`)
		case r.URL.Path == "/dl/abc123":
			fmt.Fprint(w, "epub-bytes")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	z := NewZLibrary(srv.URL, "", "")
	rc, err := z.Download(context.Background(), Result{URL: srv.URL + "/book/1", Format: "epub"})
	if err != nil {
		t.Fatalf("Download: %v", err)
	}
	defer rc.Close()
	body, _ := io.ReadAll(rc)
	if string(body) != "epub-bytes" {
		t.Errorf("body: got %q", body)
	}
}

func TestZLibraryDownloadNoLink(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><body><p>No download here.</p></body></html>`)
	}))
	defer srv.Close()

	z := NewZLibrary(srv.URL, "", "")
	_, err := z.Download(context.Background(), Result{URL: srv.URL + "/book/1"})
	if err == nil {
		t.Error("expected error when no download link found")
	}
}

// ---- Archive.org ----

func TestArchiveOrgName(t *testing.T) {
	a := NewArchiveOrg()
	if a.Name() != "archive.org" {
		t.Errorf("Name: got %q", a.Name())
	}
}

func TestArchiveOrgSearchEmpty(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"response": map[string]any{"docs": []any{}},
		})
	}))
	defer srv.Close()

	a := &ArchiveOrg{client: redirectClient(srv)}
	results, err := a.Search(context.Background(), "Dune", "Herbert")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(results) != 0 {
		t.Errorf("expected 0 results, got %d", len(results))
	}
}

func TestArchiveOrgSearchWithResults(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/advancedsearch.php":
			json.NewEncoder(w).Encode(map[string]any{
				"response": map[string]any{
					"docs": []any{
						map[string]any{"identifier": "dune_frank_herbert", "title": "Dune", "creator": "Frank Herbert"},
					},
				},
			})
		case r.URL.Path == "/metadata/dune_frank_herbert/files":
			json.NewEncoder(w).Encode(map[string]any{
				"result": []any{
					map[string]any{"name": "dune.epub", "format": "EPUB"},
					map[string]any{"name": "dune.pdf", "format": "PDF"},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	a := &ArchiveOrg{client: redirectClient(srv)}
	results, err := a.Search(context.Background(), "Dune", "Frank Herbert")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(results) == 0 {
		t.Fatal("expected results")
	}
	// Should include epub and pdf.
	formats := map[string]bool{}
	for _, r := range results {
		formats[r.Format] = true
	}
	if !formats["epub"] {
		t.Error("expected epub result")
	}
}

func TestArchiveOrgDownloadSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "epub-content")
	}))
	defer srv.Close()

	a := &ArchiveOrg{client: redirectClient(srv)}
	rc, err := a.Download(context.Background(), Result{URL: srv.URL + "/download/id/book.epub"})
	if err != nil {
		t.Fatalf("Download: %v", err)
	}
	defer rc.Close()
	body, _ := io.ReadAll(rc)
	if string(body) != "epub-content" {
		t.Errorf("body: got %q", body)
	}
}

func TestArchiveOrgDownloadHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer srv.Close()

	a := &ArchiveOrg{client: redirectClient(srv)}
	_, err := a.Download(context.Background(), Result{URL: srv.URL + "/download/x/x.epub"})
	if err == nil {
		t.Error("expected error on HTTP 404")
	}
}

// ---- Mobilism ----

func TestMobilismName(t *testing.T) {
	m := NewMobilism("user", "pass")
	if m.Name() != "mobilism" {
		t.Errorf("Name: got %q", m.Name())
	}
}

func TestMobilismLoginSkippedWhenNoUsername(t *testing.T) {
	m := NewMobilism("", "")
	if err := m.login(context.Background()); err != nil {
		t.Errorf("login with no username should be no-op, got: %v", err)
	}
}

func TestMobilismSearchNoResults(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Login page and search both return empty HTML.
		fmt.Fprint(w, `<html><body></body></html>`)
	}))
	defer srv.Close()

	m := &Mobilism{
		username: "",
		password: "",
		client:   redirectClient(srv),
		loggedIn: true, // skip login
	}
	results, err := m.Search(context.Background(), "Dune", "Herbert")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(results) != 0 {
		t.Errorf("expected 0 results, got %d", len(results))
	}
}

func TestMobilismSearchWithResults(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><body>
			<a class="topictitle" href="./viewtopic.php?t=1">Foundation [EPUB]</a>
			<a class="topictitle" href="./viewtopic.php?t=2">Foundation v2 [MOBI]</a>
		</body></html>`)
	}))
	defer srv.Close()

	m := &Mobilism{
		username: "",
		password: "",
		client:   redirectClient(srv),
		loggedIn: true,
	}
	results, err := m.Search(context.Background(), "Foundation", "Asimov")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}
	if results[0].Format != "epub" {
		t.Errorf("result[0] Format: got %q, want epub", results[0].Format)
	}
	if results[1].Format != "mobi" {
		t.Errorf("result[1] Format: got %q, want mobi", results[1].Format)
	}
}

func TestMobilismDownloadSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/viewtopic.php":
			fmt.Fprint(w, `<html><body>
				<div class="postbody">
					<a href="https://example.com/book.epub">Download EPUB</a>
				</div>
			</body></html>`)
		default:
			// Serve the file download.
			fmt.Fprint(w, "epub-bytes")
		}
	}))
	defer srv.Close()

	m := &Mobilism{
		username: "",
		password: "",
		client:   redirectClient(srv),
		loggedIn: true,
	}
	rc, err := m.Download(context.Background(), Result{URL: srv.URL + "/viewtopic.php"})
	if err != nil {
		t.Fatalf("Download: %v", err)
	}
	defer rc.Close()
}

func TestMobilismDownloadNoLink(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><body><div class="postbody"><p>No links here.</p></div></body></html>`)
	}))
	defer srv.Close()

	m := &Mobilism{
		username: "",
		password: "",
		client:   redirectClient(srv),
		loggedIn: true,
	}
	_, err := m.Download(context.Background(), Result{URL: srv.URL + "/viewtopic.php"})
	if err == nil {
		t.Error("expected error when no download link found")
	}
}
