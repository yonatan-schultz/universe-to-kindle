package scraper

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
)

// ZLibrary scrapes Z-Library for ebook downloads.
type ZLibrary struct {
	baseURL  string
	email    string
	password string
	client   *http.Client
	loggedIn bool
}

func NewZLibrary(baseURL, email, password string) *ZLibrary {
	jar, _ := cookiejar.New(nil)
	return &ZLibrary{
		baseURL:  strings.TrimRight(baseURL, "/"),
		email:    email,
		password: password,
		client:   &http.Client{Timeout: 30 * time.Second, Jar: jar},
	}
}

func (z *ZLibrary) Name() string { return "z-library" }

func (z *ZLibrary) login(ctx context.Context) error {
	if z.loggedIn || z.email == "" {
		return nil
	}
	body := url.Values{}
	body.Set("email", z.email)
	body.Set("password", z.password)
	body.Set("remember", "on")

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		z.baseURL+"/eapi/user/login",
		strings.NewReader(body.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := z.client.Do(req)
	if err != nil {
		return fmt.Errorf("login request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("login: HTTP %d", resp.StatusCode)
	}
	z.loggedIn = true
	return nil
}

func (z *ZLibrary) Search(ctx context.Context, title, author string) ([]Result, error) {
	if err := z.login(ctx); err != nil {
		return nil, fmt.Errorf("z-library login: %w", err)
	}

	q := url.QueryEscape(title + " " + author)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		z.baseURL+"/s/"+q, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; universe-to-kindle/1.0)")

	resp, err := z.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("z-library search: HTTP %d", resp.StatusCode)
	}

	doc, err := goquery.NewDocumentFromReader(resp.Body)
	if err != nil {
		return nil, err
	}

	var results []Result
	doc.Find(".book-item, .resItemBox, [itemtype='http://schema.org/Book']").Each(func(_ int, s *goquery.Selection) {
		bookTitle := strings.TrimSpace(s.Find("h3.title, .title, [itemprop='name']").First().Text())
		bookAuthor := strings.TrimSpace(s.Find(".authors, [itemprop='author']").First().Text())
		href, exists := s.Find("a.book-cover, a[href*='/book/']").First().Attr("href")
		if !exists {
			return
		}
		format := strings.ToLower(strings.TrimSpace(s.Find(".property_files .property__value, .extensions").First().Text()))

		if !strings.HasPrefix(href, "http") {
			href = z.baseURL + href
		}
		ext := detectFormat(format)
		if ext == "" {
			ext = "epub"
		}
		results = append(results, Result{
			Title:  bookTitle,
			Author: bookAuthor,
			URL:    href,
			Format: ext,
			Source: "z-library",
		})
	})
	return results, nil
}

func (z *ZLibrary) Download(ctx context.Context, result Result) (io.ReadCloser, error) {
	// First fetch the book page to find the direct download link.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, result.URL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; universe-to-kindle/1.0)")

	resp, err := z.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	doc, err := goquery.NewDocumentFromReader(resp.Body)
	if err != nil {
		return nil, err
	}

	dlURL, exists := doc.Find("a.btn-primary[href*='/dl/'], a[href*='/download/'], .book-details-button a[href]").
		FilterFunction(func(_ int, s *goquery.Selection) bool {
			href, _ := s.Attr("href")
			return strings.Contains(href, "/dl/") || strings.Contains(href, "/download/")
		}).First().Attr("href")

	if !exists || dlURL == "" {
		return nil, fmt.Errorf("z-library: no download link found on book page")
	}
	if !strings.HasPrefix(dlURL, "http") {
		dlURL = z.baseURL + dlURL
	}

	dlReq, err := http.NewRequestWithContext(ctx, http.MethodGet, dlURL, nil)
	if err != nil {
		return nil, err
	}
	dlReq.Header.Set("User-Agent", "Mozilla/5.0 (compatible; universe-to-kindle/1.0)")

	dlResp, err := z.client.Do(dlReq)
	if err != nil {
		return nil, err
	}
	if dlResp.StatusCode != http.StatusOK {
		dlResp.Body.Close()
		return nil, fmt.Errorf("z-library download: HTTP %d", dlResp.StatusCode)
	}
	return dlResp.Body, nil
}

func detectFormat(s string) string {
	s = strings.ToLower(s)
	switch {
	case strings.Contains(s, "epub"):
		return "epub"
	case strings.Contains(s, "mobi"):
		return "mobi"
	case strings.Contains(s, "pdf"):
		return "pdf"
	case strings.Contains(s, "azw"):
		return "mobi"
	default:
		return ""
	}
}
