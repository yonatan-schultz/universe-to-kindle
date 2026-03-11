package search

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// openLibrary implements the Open Library search API (no API key required).
// https://openlibrary.org/dev/docs/api
type openLibrary struct {
	http *http.Client
}

func (o *openLibrary) prefix() string { return "ol_" }

func (o *openLibrary) search(ctx context.Context, query, filter string) ([]Book, error) {
	params := url.Values{}
	params.Set("limit", "20")
	params.Set("fields", "key,title,author_name,first_publish_year,isbn,cover_i,subject,series")

	switch filter {
	case "author":
		params.Set("author", query)
	case "title":
		params.Set("title", query)
	case "series":
		params.Set("q", query+" series")
	default:
		params.Set("q", query)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"https://openlibrary.org/search.json?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "universe-to-kindle/1.0 (book watcher)")

	resp, err := o.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("open library: %w", err)
	}
	defer resp.Body.Close()

	var result struct {
		Docs []olDoc `json:"docs"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("open library decode: %w", err)
	}

	books := make([]Book, 0, len(result.Docs))
	for _, doc := range result.Docs {
		books = append(books, doc.toBook())
	}
	return books, nil
}

func (o *openLibrary) getBook(ctx context.Context, id string) (*Book, error) {
	workID := strings.TrimPrefix(id, "ol_")
	if !strings.HasPrefix(workID, "/works/") {
		workID = "/works/" + workID
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"https://openlibrary.org"+workID+".json", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "universe-to-kindle/1.0 (book watcher)")

	resp, err := o.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var work struct {
		Key     string `json:"key"`
		Title   string `json:"title"`
		Authors []struct {
			Author struct {
				Key string `json:"key"`
			} `json:"author"`
		} `json:"authors"`
		Description olDescription `json:"description"`
		Subjects    []string      `json:"subjects"`
		Covers      []int         `json:"covers"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&work); err != nil {
		return nil, err
	}

	b := &Book{
		ID:          "ol_" + work.Key,
		Title:       work.Title,
		Description: work.Description.Value,
	}
	if len(work.Covers) > 0 {
		b.CoverURL = fmt.Sprintf("https://covers.openlibrary.org/b/id/%d-M.jpg", work.Covers[0])
	}
	b.Series, b.SeriesPos = extractSeries(work.Subjects)
	return b, nil
}

// olDescription handles both string and {value: "..."} forms of the description field.
type olDescription struct {
	Value string
}

func (d *olDescription) UnmarshalJSON(data []byte) error {
	// Try plain string first.
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		d.Value = s
		return nil
	}
	// Try {type, value} object.
	var obj struct {
		Value string `json:"value"`
	}
	if err := json.Unmarshal(data, &obj); err == nil {
		d.Value = obj.Value
	}
	return nil
}

type olDoc struct {
	Key              string   `json:"key"`
	Title            string   `json:"title"`
	AuthorName       []string `json:"author_name"`
	FirstPublishYear int      `json:"first_publish_year"`
	ISBN             []string `json:"isbn"`
	CoverI           int      `json:"cover_i"`
	Subject          []string `json:"subject"`
	Series           []string `json:"series"`
}

func (d olDoc) toBook() Book {
	b := Book{
		ID:     "ol_" + d.Key,
		Title:  d.Title,
		Author: strings.Join(d.AuthorName, ", "),
	}
	if d.CoverI > 0 {
		b.CoverURL = fmt.Sprintf("https://covers.openlibrary.org/b/id/%d-M.jpg", d.CoverI)
	}
	if d.FirstPublishYear > 0 {
		b.ReleaseDate = parseDate(strconv.Itoa(d.FirstPublishYear))
	}
	for _, isbn := range d.ISBN {
		if len(isbn) == 13 {
			b.ISBN = isbn
			break
		}
	}
	// Series from the series field (most reliable).
	if len(d.Series) > 0 {
		b.Series = d.Series[0]
	} else {
		b.Series, b.SeriesPos = extractSeries(d.Subject)
	}
	return b
}

// extractSeries tries to pull a series name + position out of subject tags.
// Open Library sometimes encodes series as "Name Series" or "Name #N".
func extractSeries(subjects []string) (string, float64) {
	for _, s := range subjects {
		lower := strings.ToLower(s)
		if strings.Contains(lower, "series") || strings.Contains(lower, "#") {
			return s, 0
		}
	}
	return "", 0
}
