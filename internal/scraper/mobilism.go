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

const mobilismBase = "https://forum.mobilism.org"

// Mobilism scrapes forum.mobilism.org for ebook posts.
type Mobilism struct {
	username string
	password string
	client   *http.Client
	loggedIn bool
}

func NewMobilism(username, password string) *Mobilism {
	jar, _ := cookiejar.New(nil)
	return &Mobilism{
		username: username,
		password: password,
		client:   &http.Client{Timeout: 30 * time.Second, Jar: jar},
	}
}

func (m *Mobilism) Name() string { return "mobilism" }

func (m *Mobilism) login(ctx context.Context) error {
	if m.loggedIn || m.username == "" {
		return nil
	}

	// Fetch login page first to get the hidden form token.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		mobilismBase+"/ucp.php?mode=login", nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; universe-to-kindle/1.0)")

	resp, err := m.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	doc, err := goquery.NewDocumentFromReader(resp.Body)
	if err != nil {
		return err
	}
	sid, _ := doc.Find(`input[name="sid"]`).Attr("value")

	body := url.Values{}
	body.Set("username", m.username)
	body.Set("password", m.password)
	body.Set("login", "Login")
	body.Set("redirect", "./index.php")
	body.Set("sid", sid)

	loginReq, err := http.NewRequestWithContext(ctx, http.MethodPost,
		mobilismBase+"/ucp.php?mode=login",
		strings.NewReader(body.Encode()))
	if err != nil {
		return err
	}
	loginReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	loginReq.Header.Set("User-Agent", "Mozilla/5.0 (compatible; universe-to-kindle/1.0)")
	loginReq.Header.Set("Referer", mobilismBase+"/ucp.php?mode=login")

	loginResp, err := m.client.Do(loginReq)
	if err != nil {
		return err
	}
	loginResp.Body.Close()

	if loginResp.StatusCode != http.StatusOK && loginResp.StatusCode != http.StatusFound {
		return fmt.Errorf("mobilism login: HTTP %d", loginResp.StatusCode)
	}
	m.loggedIn = true
	return nil
}

func (m *Mobilism) Search(ctx context.Context, title, author string) ([]Result, error) {
	if err := m.login(ctx); err != nil {
		return nil, fmt.Errorf("mobilism login: %w", err)
	}

	params := url.Values{}
	params.Set("keywords", title)
	params.Set("fid[]", "1110") // ebooks forum ID
	params.Set("sr", "topics")
	params.Set("sf", "titleonly")

	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		mobilismBase+"/search.php?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; universe-to-kindle/1.0)")

	resp, err := m.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("mobilism search: HTTP %d", resp.StatusCode)
	}

	doc, err := goquery.NewDocumentFromReader(resp.Body)
	if err != nil {
		return nil, err
	}

	var results []Result
	doc.Find(".topictitle, a.topictitle").Each(func(_ int, s *goquery.Selection) {
		href, exists := s.Attr("href")
		if !exists {
			return
		}
		text := strings.TrimSpace(s.Text())
		if !strings.HasPrefix(href, "http") {
			href = mobilismBase + "/" + strings.TrimPrefix(href, "./")
		}
		// Determine format from title text
		ext := detectFormat(text)
		if ext == "" {
			ext = "epub"
		}
		results = append(results, Result{
			Title:  text,
			Author: author,
			URL:    href,
			Format: ext,
			Source: "mobilism",
		})
	})
	return results, nil
}

func (m *Mobilism) Download(ctx context.Context, result Result) (io.ReadCloser, error) {
	// Fetch the forum post to find the magnet/direct download link.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, result.URL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; universe-to-kindle/1.0)")

	resp, err := m.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	doc, err := goquery.NewDocumentFromReader(resp.Body)
	if err != nil {
		return nil, err
	}

	// Look for direct download links in post body.
	var dlURL string
	doc.Find(".postbody a[href]").Each(func(_ int, s *goquery.Selection) {
		if dlURL != "" {
			return
		}
		href, _ := s.Attr("href")
		lower := strings.ToLower(href)
		if strings.Contains(lower, ".epub") ||
			strings.Contains(lower, ".mobi") ||
			strings.Contains(lower, ".pdf") ||
			strings.Contains(href, "drive.google.com") ||
			strings.Contains(href, "mediafire.com") ||
			strings.Contains(href, "rapidgator") {
			dlURL = href
		}
	})

	if dlURL == "" {
		return nil, fmt.Errorf("mobilism: no direct download link found in post")
	}

	dlReq, err := http.NewRequestWithContext(ctx, http.MethodGet, dlURL, nil)
	if err != nil {
		return nil, err
	}
	dlReq.Header.Set("User-Agent", "Mozilla/5.0 (compatible; universe-to-kindle/1.0)")

	dlResp, err := m.client.Do(dlReq)
	if err != nil {
		return nil, err
	}
	if dlResp.StatusCode != http.StatusOK {
		dlResp.Body.Close()
		return nil, fmt.Errorf("mobilism download: HTTP %d", dlResp.StatusCode)
	}
	return dlResp.Body, nil
}
