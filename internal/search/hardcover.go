package search

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// hardcover implements the Hardcover GraphQL API.
// Get a free API key at https://hardcover.app/account/api
type hardcover struct {
	http   *http.Client
	apiKey string
}

func (h *hardcover) prefix() string { return "hc_" }

const hardcoverEndpoint = "https://api.hardcover.app/v1/graphql"

func (h *hardcover) do(ctx context.Context, query string, variables map[string]any) (json.RawMessage, error) {
	body, _ := json.Marshal(map[string]any{
		"query":     query,
		"variables": variables,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, hardcoverEndpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+h.apiKey)

	resp, err := h.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("hardcover: %w", err)
	}
	defer resp.Body.Close()

	var result struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("hardcover decode: %w", err)
	}
	if len(result.Errors) > 0 {
		return nil, fmt.Errorf("hardcover API: %s", result.Errors[0].Message)
	}
	return result.Data, nil
}

func (h *hardcover) search(ctx context.Context, query, filter string) ([]Book, error) {
	// Hardcover search uses a unified search endpoint.
	const gql = `
	query SearchBooks($query: String!) {
		search(query: $query, query_type: "Book", per_page: 20) {
			results
		}
	}`

	q := query
	if filter == "author" {
		q = "author:" + query
	}

	data, err := h.do(ctx, gql, map[string]any{"query": q})
	if err != nil {
		return nil, err
	}

	var resp struct {
		Search struct {
			Results json.RawMessage `json:"results"`
		} `json:"search"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, err
	}

	// Hardcover returns search results as a raw JSON blob with typed hits.
	var hits struct {
		Hits []struct {
			Document hcBook `json:"document"`
		} `json:"hits"`
	}
	if err := json.Unmarshal(resp.Search.Results, &hits); err != nil {
		return nil, err
	}

	books := make([]Book, 0, len(hits.Hits))
	for _, hit := range hits.Hits {
		books = append(books, hit.Document.toBook())
	}
	return books, nil
}

func (h *hardcover) getBook(ctx context.Context, id string) (*Book, error) {
	rawID := strings.TrimPrefix(id, "hc_")
	intID, _ := strconv.Atoi(rawID)

	const gql = `
	query GetBook($id: Int!) {
		books(where: {id: {_eq: $id}}) {
			id
			title
			release_date
			description
			image { url }
			contributions { author { name } }
			book_series { series_position series { name } }
			book_isbns { isbn13 }
		}
	}`

	data, err := h.do(ctx, gql, map[string]any{"id": intID})
	if err != nil {
		return nil, err
	}

	var resp struct {
		Books []hcBookDetail `json:"books"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, err
	}
	if len(resp.Books) == 0 {
		return nil, nil
	}
	b := resp.Books[0].toBook()
	return &b, nil
}

// hcBook is the shape returned by Hardcover's search endpoint.
type hcBook struct {
	ID          json.Number `json:"id"`
	Title       string      `json:"title"`
	ReleaseDate string      `json:"release_date"`
	Description string      `json:"description"`
	Image       struct {
		URL string `json:"url"`
	} `json:"image"`
	AuthorNames []string `json:"author_names"`
	Series      []string `json:"series_names"`
	ISBN13      string   `json:"isbn_13"`
}

func (b hcBook) toBook() Book {
	book := Book{
		ID:          "hc_" + b.ID.String(),
		Title:       b.Title,
		Author:      strings.Join(b.AuthorNames, ", "),
		Description: b.Description,
		CoverURL:    b.Image.URL,
		ISBN:        b.ISBN13,
	}
	if len(b.Series) > 0 {
		book.Series = b.Series[0]
	}
	if b.ReleaseDate != "" {
		book.ReleaseDate = parseDate(b.ReleaseDate)
	}
	return book
}

// hcBookDetail is the shape from the books() query.
type hcBookDetail struct {
	ID          int    `json:"id"`
	Title       string `json:"title"`
	ReleaseDate string `json:"release_date"`
	Description string `json:"description"`
	Image       struct {
		URL string `json:"url"`
	} `json:"image"`
	Contributions []struct {
		Author struct {
			Name string `json:"name"`
		} `json:"author"`
	} `json:"contributions"`
	BookSeries []struct {
		SeriesPosition float64 `json:"series_position"`
		Series         struct {
			Name string `json:"name"`
		} `json:"series"`
	} `json:"book_series"`
	BookISBNs []struct {
		ISBN13 string `json:"isbn13"`
	} `json:"book_isbns"`
}

func (b hcBookDetail) toBook() Book {
	authors := make([]string, 0, len(b.Contributions))
	for _, c := range b.Contributions {
		authors = append(authors, c.Author.Name)
	}
	book := Book{
		ID:          "hc_" + strconv.Itoa(b.ID),
		Title:       b.Title,
		Author:      strings.Join(authors, ", "),
		Description: b.Description,
		CoverURL:    b.Image.URL,
	}
	if len(b.BookSeries) > 0 {
		book.Series = b.BookSeries[0].Series.Name
		book.SeriesPos = b.BookSeries[0].SeriesPosition
	}
	if len(b.BookISBNs) > 0 {
		book.ISBN = b.BookISBNs[0].ISBN13
	}
	if b.ReleaseDate != "" {
		book.ReleaseDate = parseDate(b.ReleaseDate)
	}
	return book
}
