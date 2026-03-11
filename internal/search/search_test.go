package search

import (
	"testing"
	"time"
)

func TestDeduplicateByISBN(t *testing.T) {
	t1 := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	books := []Book{
		{ID: "ol_/works/OL1W", Title: "Foundation", Author: "Isaac Asimov", ISBN: "9780553382579", ReleaseDate: &t1},
		{ID: "gb_xyz", Title: "Foundation", Author: "Asimov, Isaac", ISBN: "9780553382579", CoverURL: "https://cover.jpg"},
	}
	got := deduplicate(books)
	if len(got) != 1 {
		t.Fatalf("expected 1 deduplicated result, got %d", len(got))
	}
	// gb_ ranks higher than ol_, so its fields win.
	if got[0].ID != "gb_xyz" {
		t.Errorf("higher-rank source should win: got ID %q", got[0].ID)
	}
	// Lower-rank fields should fill in gaps.
	if got[0].ReleaseDate == nil {
		t.Error("ReleaseDate from lower-rank source should be merged in")
	}
	if got[0].CoverURL != "https://cover.jpg" {
		t.Errorf("CoverURL not merged: %q", got[0].CoverURL)
	}
}

func TestDeduplicateByNormalisedKey(t *testing.T) {
	books := []Book{
		{ID: "ol_1", Title: "The Way of Kings", Author: "Brandon Sanderson"},
		{ID: "gb_1", Title: "The Way of Kings", Author: "Sanderson, Brandon"},
	}
	got := deduplicate(books)
	if len(got) != 1 {
		t.Fatalf("expected 1 result, got %d", len(got))
	}
}

func TestDeduplicateDistinctBooks(t *testing.T) {
	books := []Book{
		{ID: "ol_1", Title: "Dune", Author: "Frank Herbert", ISBN: "111"},
		{ID: "ol_2", Title: "Foundation", Author: "Isaac Asimov", ISBN: "222"},
	}
	got := deduplicate(books)
	if len(got) != 2 {
		t.Fatalf("expected 2 results, got %d", len(got))
	}
}

func TestDeduplicateEmpty(t *testing.T) {
	if got := deduplicate(nil); len(got) != 0 {
		t.Fatalf("expected 0 results, got %d", len(got))
	}
}

func TestMergePreservesHigherRank(t *testing.T) {
	hc := Book{ID: "hc_1", Title: "Mistborn", Author: "Sanderson", Series: "Mistborn", SeriesPos: 1}
	ol := Book{ID: "ol_1", Title: "Mistborn", Author: "Brandon Sanderson", CoverURL: "https://cover.jpg"}

	// hc_ rank 3, ol_ rank 1 — hc should win on series; ol fills cover
	result := merge(hc, ol)
	if result.Series != "Mistborn" {
		t.Errorf("Series not preserved from higher-rank source")
	}
	if result.CoverURL != "https://cover.jpg" {
		t.Errorf("CoverURL not filled from lower-rank source: %q", result.CoverURL)
	}
}

func TestRank(t *testing.T) {
	cases := map[string]int{"hc_1": 3, "gb_1": 2, "ol_1": 1}
	for id, want := range cases {
		if got := rank(id); got != want {
			t.Errorf("rank(%q) = %d, want %d", id, got, want)
		}
	}
}

func TestNormalise(t *testing.T) {
	cases := [][2]string{
		{"The Way of Kings!", "thewayofkings"},
		{"Foundation (2nd ed.)", "foundation2nded"},
		{"Дюна", ""},
	}
	for _, tc := range cases {
		if got := normalize(tc[0]); got != tc[1] {
			t.Errorf("normalize(%q) = %q, want %q", tc[0], got, tc[1])
		}
	}
}

func TestParseDate(t *testing.T) {
	cases := []struct {
		in   string
		year int
	}{
		{"2024-03-15", 2024},
		{"2024-03", 2024},
		{"2024", 2024},
		{"not-a-date", 0},
	}
	for _, tc := range cases {
		got := parseDate(tc.in)
		if tc.year == 0 {
			if got != nil {
				t.Errorf("parseDate(%q): expected nil", tc.in)
			}
		} else {
			if got == nil || got.Year() != tc.year {
				t.Errorf("parseDate(%q): got %v, want year %d", tc.in, got, tc.year)
			}
		}
	}
}
