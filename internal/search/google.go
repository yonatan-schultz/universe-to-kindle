package search

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

type googleBooks struct {
	http   *http.Client
	apiKey string
}

func (g *googleBooks) prefix() string { return "gb_" }

func (g *googleBooks) search(ctx context.Context, query, filter string) ([]Book, error) {
	q := query
	switch filter {
	case "author":
		q = "inauthor:" + query
	case "title":
		q = "intitle:" + query
	case "series":
		q = query + " series"
	}

	params := url.Values{}
	params.Set("q", q)
	params.Set("maxResults", "20")
	params.Set("printType", "books")
	if g.apiKey != "" {
		params.Set("key", g.apiKey)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"https://www.googleapis.com/books/v1/volumes?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := g.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("google books: %w", err)
	}
	defer resp.Body.Close()

	var result struct {
		Items []googleVolume `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("google books decode: %w", err)
	}

	books := make([]Book, 0, len(result.Items))
	for _, item := range result.Items {
		books = append(books, item.toBook())
	}
	return books, nil
}

func (g *googleBooks) getBook(ctx context.Context, id string) (*Book, error) {
	rawID := strings.TrimPrefix(id, "gb_")
	u := "https://www.googleapis.com/books/v1/volumes/" + rawID
	if g.apiKey != "" {
		u += "?key=" + g.apiKey
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := g.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var item googleVolume
	if err := json.NewDecoder(resp.Body).Decode(&item); err != nil {
		return nil, err
	}
	b := item.toBook()
	return &b, nil
}

type googleVolume struct {
	ID         string `json:"id"`
	VolumeInfo struct {
		Title               string   `json:"title"`
		Authors             []string `json:"authors"`
		Description         string   `json:"description"`
		PublishedDate       string   `json:"publishedDate"`
		IndustryIdentifiers []struct {
			Type       string `json:"type"`
			Identifier string `json:"identifier"`
		} `json:"industryIdentifiers"`
		ImageLinks struct {
			Thumbnail string `json:"thumbnail"`
		} `json:"imageLinks"`
	} `json:"volumeInfo"`
}

func (v googleVolume) toBook() Book {
	info := v.VolumeInfo
	b := Book{
		ID:          "gb_" + v.ID,
		Title:       info.Title,
		Author:      strings.Join(info.Authors, ", "),
		Description: info.Description,
		// Google serves cover images over HTTP; force HTTPS.
		CoverURL: strings.Replace(info.ImageLinks.Thumbnail, "http://", "https://", 1),
	}
	if info.PublishedDate != "" {
		b.ReleaseDate = parseDate(info.PublishedDate)
	}
	for _, id := range info.IndustryIdentifiers {
		if id.Type == "ISBN_13" {
			b.ISBN = id.Identifier
			break
		}
	}
	return b
}
