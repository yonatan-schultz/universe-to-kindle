package scraper

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ArchiveOrg scrapes the Internet Archive (archive.org).
type ArchiveOrg struct {
	client *http.Client
}

func NewArchiveOrg() *ArchiveOrg {
	return &ArchiveOrg{
		client: &http.Client{Timeout: 30 * time.Second},
	}
}

func (a *ArchiveOrg) Name() string { return "archive.org" }

func (a *ArchiveOrg) Search(ctx context.Context, title, author string) ([]Result, error) {
	q := fmt.Sprintf(`title:(%s) AND creator:(%s) AND mediatype:texts`, title, author)
	params := url.Values{}
	params.Set("q", q)
	params.Set("fl[]", "identifier,title,creator")
	params.Set("rows", "5")
	params.Set("output", "json")

	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"https://archive.org/advancedsearch.php?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}

	resp, err := a.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var result struct {
		Response struct {
			Docs []struct {
				Identifier string `json:"identifier"`
				Title      string `json:"title"`
				Creator    string `json:"creator"`
			} `json:"docs"`
		} `json:"response"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("decode: %w", err)
	}

	var results []Result
	for _, doc := range result.Response.Docs {
		files, err := a.getFiles(ctx, doc.Identifier)
		if err != nil {
			continue
		}
		for _, f := range files {
			results = append(results, Result{
				Title:  doc.Title,
				Author: doc.Creator,
				URL:    fmt.Sprintf("https://archive.org/download/%s/%s", doc.Identifier, f.name),
				Format: f.format,
				Source: "archive.org",
			})
		}
	}
	return results, nil
}

type archiveFile struct {
	name   string
	format string
}

func (a *ArchiveOrg) getFiles(ctx context.Context, identifier string) ([]archiveFile, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"https://archive.org/metadata/"+identifier+"/files", nil)
	if err != nil {
		return nil, err
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var result struct {
		Result []struct {
			Name   string `json:"name"`
			Format string `json:"format"`
		} `json:"result"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, err
	}

	var files []archiveFile
	for _, f := range result.Result {
		ext := strings.ToLower(f.Format)
		switch ext {
		case "epub", "epub zip":
			files = append(files, archiveFile{f.Name, "epub"})
		case "mobi":
			files = append(files, archiveFile{f.Name, "mobi"})
		case "pdf":
			files = append(files, archiveFile{f.Name, "pdf"})
		}
	}
	return files, nil
}

func (a *ArchiveOrg) Download(ctx context.Context, result Result) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, result.URL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("archive.org: HTTP %d", resp.StatusCode)
	}
	return resp.Body, nil
}
