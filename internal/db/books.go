package db

import (
	"database/sql"
	"fmt"
	"time"
)

type BookStatus string

const (
	StatusWatching   BookStatus = "watching"
	StatusReleased   BookStatus = "released"
	StatusFetching   BookStatus = "fetching"
	StatusConverting BookStatus = "converting"
	StatusDelivering BookStatus = "delivering"
	StatusDelivered  BookStatus = "delivered"
	StatusFailed     BookStatus = "failed"
)

// MaxFetchAttempts is the number of times we try scraping before giving up.
const MaxFetchAttempts = 48

type WatchedBook struct {
	ID          string
	Title       string
	Author      string
	Series      string
	SeriesPos   float64
	ReleaseDate *time.Time
	CoverURL    string
	Description string
	ISBN        string
	Status      BookStatus
	FailCount   int
	AddedAt     time.Time
}

func AddBook(db *sql.DB, b WatchedBook) error {
	var releaseDate *string
	if b.ReleaseDate != nil {
		s := b.ReleaseDate.Format("2006-01-02")
		releaseDate = &s
	}
	_, err := db.Exec(`
		INSERT INTO watched_books (id, title, author, series, series_pos, release_date, cover_url, description, isbn, status)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO NOTHING`,
		b.ID, b.Title, b.Author, b.Series, b.SeriesPos, releaseDate, b.CoverURL, b.Description, b.ISBN, StatusWatching,
	)
	return err
}

func RemoveBook(db *sql.DB, id string) error {
	_, err := db.Exec(`DELETE FROM watched_books WHERE id = ?`, id)
	return err
}

func ListBooks(db *sql.DB) ([]WatchedBook, error) {
	rows, err := db.Query(`
		SELECT id, title, author, series, series_pos, release_date, cover_url, description, isbn, status, fail_count, added_at
		FROM watched_books ORDER BY added_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanBooks(rows)
}

func GetBook(db *sql.DB, id string) (*WatchedBook, error) {
	rows, err := db.Query(`
		SELECT id, title, author, series, series_pos, release_date, cover_url, description, isbn, status, fail_count, added_at
		FROM watched_books WHERE id = ?`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	books, err := scanBooks(rows)
	if err != nil {
		return nil, err
	}
	if len(books) == 0 {
		return nil, nil
	}
	return &books[0], nil
}

func UpdateStatus(db *sql.DB, id string, status BookStatus) error {
	_, err := db.Exec(`UPDATE watched_books SET status = ? WHERE id = ?`, status, id)
	return err
}

func IncrementFailCount(db *sql.DB, id string) (int, error) {
	_, err := db.Exec(`UPDATE watched_books SET fail_count = fail_count + 1 WHERE id = ?`, id)
	if err != nil {
		return 0, err
	}
	var count int
	err = db.QueryRow(`SELECT fail_count FROM watched_books WHERE id = ?`, id).Scan(&count)
	return count, err
}

// GetReleasedBooks returns books that are past their release date and not yet delivered.
func GetReleasedBooks(db *sql.DB) ([]WatchedBook, error) {
	rows, err := db.Query(`
		SELECT id, title, author, series, series_pos, release_date, cover_url, description, isbn, status, fail_count, added_at
		FROM watched_books
		WHERE status IN ('watching', 'released')
		  AND (release_date IS NULL OR release_date <= date('now'))
		ORDER BY release_date ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanBooks(rows)
}

func scanBooks(rows *sql.Rows) ([]WatchedBook, error) {
	var books []WatchedBook
	for rows.Next() {
		var b WatchedBook
		var releaseDate sql.NullString
		var series sql.NullString
		var seriesPos sql.NullFloat64
		var coverURL sql.NullString
		var description sql.NullString
		var isbn sql.NullString
		var addedAt string

		err := rows.Scan(
			&b.ID, &b.Title, &b.Author, &series, &seriesPos,
			&releaseDate, &coverURL, &description, &isbn, &b.Status, &b.FailCount, &addedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
		b.Series = series.String
		b.SeriesPos = seriesPos.Float64
		b.CoverURL = coverURL.String
		b.Description = description.String
		b.ISBN = isbn.String

		if releaseDate.Valid && releaseDate.String != "" {
			t, err := time.Parse("2006-01-02", releaseDate.String)
			if err == nil {
				b.ReleaseDate = &t
			}
		}
		// SQLite datetime('now') returns "2006-01-02 15:04:05" (space, no T/Z).
		// Try both formats for compatibility with any explicitly inserted RFC3339 values.
		if t, err := time.Parse("2006-01-02 15:04:05", addedAt); err == nil {
			b.AddedAt = t
		} else {
			b.AddedAt, _ = time.Parse("2006-01-02T15:04:05Z", addedAt)
		}
		books = append(books, b)
	}
	return books, rows.Err()
}
