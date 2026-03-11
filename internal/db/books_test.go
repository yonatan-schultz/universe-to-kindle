package db

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func sampleBook(id string) WatchedBook {
	rd := time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC)
	return WatchedBook{
		ID:          id,
		Title:       "Test Book",
		Author:      "Test Author",
		Series:      "Test Series",
		SeriesPos:   1,
		ReleaseDate: &rd,
		CoverURL:    "https://example.com/cover.jpg",
		Description: "A test book.",
		ISBN:        "9781234567890",
	}
}

func TestAddAndGetBook(t *testing.T) {
	db := openTestDB(t)
	b := sampleBook("ol_1")
	if err := AddBook(db, b); err != nil {
		t.Fatalf("AddBook: %v", err)
	}
	got, err := GetBook(db, "ol_1")
	if err != nil {
		t.Fatalf("GetBook: %v", err)
	}
	if got == nil {
		t.Fatal("GetBook returned nil for existing book")
	}
	if got.Title != b.Title {
		t.Errorf("Title: got %q, want %q", got.Title, b.Title)
	}
	if got.Author != b.Author {
		t.Errorf("Author: got %q, want %q", got.Author, b.Author)
	}
	if got.ISBN != b.ISBN {
		t.Errorf("ISBN: got %q, want %q", got.ISBN, b.ISBN)
	}
	if got.ReleaseDate == nil || got.ReleaseDate.Year() != 2025 {
		t.Errorf("ReleaseDate not preserved: %v", got.ReleaseDate)
	}
	if got.Status != StatusWatching {
		t.Errorf("initial status: got %q, want %q", got.Status, StatusWatching)
	}
}

func TestGetBookNonexistent(t *testing.T) {
	db := openTestDB(t)
	got, err := GetBook(db, "does-not-exist")
	if err != nil {
		t.Fatalf("GetBook: %v", err)
	}
	if got != nil {
		t.Errorf("expected nil for missing book, got %+v", got)
	}
}

func TestAddBookIdempotent(t *testing.T) {
	db := openTestDB(t)
	b := sampleBook("ol_1")
	if err := AddBook(db, b); err != nil {
		t.Fatalf("first AddBook: %v", err)
	}
	// Second add with same ID must be a no-op (ON CONFLICT DO NOTHING).
	if err := AddBook(db, b); err != nil {
		t.Fatalf("second AddBook: %v", err)
	}
	books, err := ListBooks(db)
	if err != nil {
		t.Fatalf("ListBooks: %v", err)
	}
	if len(books) != 1 {
		t.Errorf("expected 1 book after duplicate add, got %d", len(books))
	}
}

func TestListBooksEmpty(t *testing.T) {
	db := openTestDB(t)
	books, err := ListBooks(db)
	if err != nil {
		t.Fatalf("ListBooks: %v", err)
	}
	if len(books) != 0 {
		t.Errorf("expected 0 books, got %d", len(books))
	}
}

func TestListBooksMultiple(t *testing.T) {
	db := openTestDB(t)
	for _, id := range []string{"ol_1", "ol_2", "ol_3"} {
		if err := AddBook(db, sampleBook(id)); err != nil {
			t.Fatalf("AddBook(%s): %v", id, err)
		}
	}
	books, err := ListBooks(db)
	if err != nil {
		t.Fatalf("ListBooks: %v", err)
	}
	if len(books) != 3 {
		t.Errorf("expected 3 books, got %d", len(books))
	}
}

func TestRemoveBook(t *testing.T) {
	db := openTestDB(t)
	if err := AddBook(db, sampleBook("ol_1")); err != nil {
		t.Fatalf("AddBook: %v", err)
	}
	if err := RemoveBook(db, "ol_1"); err != nil {
		t.Fatalf("RemoveBook: %v", err)
	}
	got, err := GetBook(db, "ol_1")
	if err != nil {
		t.Fatalf("GetBook after remove: %v", err)
	}
	if got != nil {
		t.Error("book still exists after removal")
	}
}

func TestRemoveBookNonexistent(t *testing.T) {
	db := openTestDB(t)
	if err := RemoveBook(db, "does-not-exist"); err != nil {
		t.Errorf("RemoveBook nonexistent: %v", err)
	}
}

func TestUpdateStatus(t *testing.T) {
	db := openTestDB(t)
	if err := AddBook(db, sampleBook("ol_1")); err != nil {
		t.Fatalf("AddBook: %v", err)
	}
	for _, status := range []BookStatus{StatusReleased, StatusFetching, StatusConverting, StatusDelivering, StatusDelivered} {
		if err := UpdateStatus(db, "ol_1", status); err != nil {
			t.Fatalf("UpdateStatus(%s): %v", status, err)
		}
		got, _ := GetBook(db, "ol_1")
		if got.Status != status {
			t.Errorf("status after update: got %q, want %q", got.Status, status)
		}
	}
}

func TestIncrementFailCount(t *testing.T) {
	db := openTestDB(t)
	if err := AddBook(db, sampleBook("ol_1")); err != nil {
		t.Fatalf("AddBook: %v", err)
	}
	for i := 1; i <= 3; i++ {
		count, err := IncrementFailCount(db, "ol_1")
		if err != nil {
			t.Fatalf("IncrementFailCount: %v", err)
		}
		if count != i {
			t.Errorf("fail_count after %d increments: got %d, want %d", i, count, i)
		}
	}
}

func TestGetReleasedBooksNullReleaseDate(t *testing.T) {
	db := openTestDB(t)
	// Book with no release date should be treated as already released.
	b := sampleBook("ol_1")
	b.ReleaseDate = nil
	if err := AddBook(db, b); err != nil {
		t.Fatalf("AddBook: %v", err)
	}
	books, err := GetReleasedBooks(db)
	if err != nil {
		t.Fatalf("GetReleasedBooks: %v", err)
	}
	if len(books) != 1 {
		t.Errorf("expected 1 released book, got %d", len(books))
	}
}

func TestGetReleasedBooksPastDate(t *testing.T) {
	db := openTestDB(t)
	past := time.Now().AddDate(0, 0, -1)
	b := sampleBook("ol_1")
	b.ReleaseDate = &past
	if err := AddBook(db, b); err != nil {
		t.Fatalf("AddBook: %v", err)
	}
	books, err := GetReleasedBooks(db)
	if err != nil {
		t.Fatalf("GetReleasedBooks: %v", err)
	}
	if len(books) != 1 {
		t.Errorf("expected 1 released book, got %d", len(books))
	}
}

func TestGetReleasedBooksFutureExcluded(t *testing.T) {
	db := openTestDB(t)
	future := time.Now().AddDate(0, 0, 30)
	b := sampleBook("ol_1")
	b.ReleaseDate = &future
	if err := AddBook(db, b); err != nil {
		t.Fatalf("AddBook: %v", err)
	}
	books, err := GetReleasedBooks(db)
	if err != nil {
		t.Fatalf("GetReleasedBooks: %v", err)
	}
	if len(books) != 0 {
		t.Errorf("future book should not appear in released list, got %d", len(books))
	}
}

func TestGetReleasedBooksExcludesDelivered(t *testing.T) {
	db := openTestDB(t)
	past := time.Now().AddDate(0, 0, -1)
	b := sampleBook("ol_1")
	b.ReleaseDate = &past
	if err := AddBook(db, b); err != nil {
		t.Fatalf("AddBook: %v", err)
	}
	if err := UpdateStatus(db, "ol_1", StatusDelivered); err != nil {
		t.Fatalf("UpdateStatus: %v", err)
	}
	books, err := GetReleasedBooks(db)
	if err != nil {
		t.Fatalf("GetReleasedBooks: %v", err)
	}
	if len(books) != 0 {
		t.Errorf("delivered book should not appear in released list, got %d", len(books))
	}
}

func TestGetReleasedBooksIncludesReleasedStatus(t *testing.T) {
	db := openTestDB(t)
	past := time.Now().AddDate(0, 0, -1)
	b := sampleBook("ol_1")
	b.ReleaseDate = &past
	if err := AddBook(db, b); err != nil {
		t.Fatalf("AddBook: %v", err)
	}
	if err := UpdateStatus(db, "ol_1", StatusReleased); err != nil {
		t.Fatalf("UpdateStatus: %v", err)
	}
	books, err := GetReleasedBooks(db)
	if err != nil {
		t.Fatalf("GetReleasedBooks: %v", err)
	}
	if len(books) != 1 {
		t.Errorf("book with status=released should be in released list, got %d", len(books))
	}
}

func TestBookNullableFields(t *testing.T) {
	db := openTestDB(t)
	// Book with minimal fields — no series, cover, description, isbn, release date.
	b := WatchedBook{ID: "ol_min", Title: "Minimal", Author: "Author"}
	if err := AddBook(db, b); err != nil {
		t.Fatalf("AddBook: %v", err)
	}
	got, err := GetBook(db, "ol_min")
	if err != nil {
		t.Fatalf("GetBook: %v", err)
	}
	if got.Series != "" || got.CoverURL != "" || got.ISBN != "" || got.ReleaseDate != nil {
		t.Errorf("nullable fields should be zero/nil: %+v", got)
	}
}
