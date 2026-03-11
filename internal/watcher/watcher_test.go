package watcher

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"universe-to-kindle/internal/db"
)

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	return database
}

func addPastBook(t *testing.T, database *sql.DB, id string) {
	t.Helper()
	past := time.Now().AddDate(0, 0, -1)
	b := db.WatchedBook{ID: id, Title: "Book " + id, Author: "Author", ReleaseDate: &past}
	if err := db.AddBook(database, b); err != nil {
		t.Fatalf("AddBook: %v", err)
	}
}

func TestProcessCallsRunFunc(t *testing.T) {
	database := openTestDB(t)
	addPastBook(t, database, "ol_1")

	var called int32
	w := New(database, func(_ context.Context, _ db.WatchedBook) error {
		atomic.AddInt32(&called, 1)
		return nil
	})

	book, _ := db.GetBook(database, "ol_1")
	w.process(*book)

	if atomic.LoadInt32(&called) != 1 {
		t.Errorf("RunFunc called %d times, want 1", called)
	}
}

func TestProcessSuccessDoesNotChangeStatus(t *testing.T) {
	database := openTestDB(t)
	addPastBook(t, database, "ol_1")

	w := New(database, func(_ context.Context, _ db.WatchedBook) error {
		return nil
	})

	book, _ := db.GetBook(database, "ol_1")
	w.process(*book)

	// Status untouched on success — the RunFunc owns status transitions.
	got, _ := db.GetBook(database, "ol_1")
	if got.Status != db.StatusWatching {
		t.Errorf("status after success: got %q, want watching", got.Status)
	}
}

func TestProcessFailureIncrementsFailCount(t *testing.T) {
	database := openTestDB(t)
	addPastBook(t, database, "ol_1")

	w := New(database, func(_ context.Context, _ db.WatchedBook) error {
		return errors.New("scrape failed")
	})

	book, _ := db.GetBook(database, "ol_1")
	w.process(*book)

	got, _ := db.GetBook(database, "ol_1")
	if got.FailCount != 1 {
		t.Errorf("fail_count after 1 failure: got %d, want 1", got.FailCount)
	}
	// Status reset to released for retry.
	if got.Status != db.StatusReleased {
		t.Errorf("status after failure: got %q, want released", got.Status)
	}
}

func TestProcessGivesUpAfterMaxAttempts(t *testing.T) {
	database := openTestDB(t)
	addPastBook(t, database, "ol_1")

	// Set fail_count to MaxFetchAttempts - 1 so the next failure hits the limit.
	for i := 0; i < db.MaxFetchAttempts-1; i++ {
		db.IncrementFailCount(database, "ol_1")
	}

	w := New(database, func(_ context.Context, _ db.WatchedBook) error {
		return errors.New("still failing")
	})

	book, _ := db.GetBook(database, "ol_1")
	w.process(*book)

	got, _ := db.GetBook(database, "ol_1")
	if got.Status != db.StatusFailed {
		t.Errorf("status after max attempts: got %q, want failed", got.Status)
	}
}

func TestCheckProcessesReleasedBooks(t *testing.T) {
	database := openTestDB(t)
	addPastBook(t, database, "ol_1")
	addPastBook(t, database, "ol_2")

	// Future book — should NOT be processed.
	future := time.Now().AddDate(0, 1, 0)
	db.AddBook(database, db.WatchedBook{ID: "ol_future", Title: "Future", Author: "Author", ReleaseDate: &future})

	var called int32
	w := New(database, func(_ context.Context, _ db.WatchedBook) error {
		atomic.AddInt32(&called, 1)
		return nil
	})

	w.check()

	// Give goroutines time to finish.
	time.Sleep(50 * time.Millisecond)

	if n := atomic.LoadInt32(&called); n != 2 {
		t.Errorf("RunFunc called %d times, want 2 (past books only)", n)
	}
}

func TestWatcherStartStop(t *testing.T) {
	database := openTestDB(t)
	w := New(database, func(_ context.Context, _ db.WatchedBook) error { return nil })
	w.Start()
	// Give the goroutine a moment to run the initial check.
	time.Sleep(10 * time.Millisecond)
	w.Stop()
}
