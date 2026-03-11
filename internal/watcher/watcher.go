package watcher

import (
	"context"
	"database/sql"
	"log"
	"time"

	"universe-to-kindle/internal/db"
)

// RunFunc is called for each book that is past its release date.
// It should run the full fetch → convert → deliver pipeline.
type RunFunc func(ctx context.Context, book db.WatchedBook) error

// Watcher polls watched books and triggers the pipeline when they are released.
type Watcher struct {
	db     *sql.DB
	run    RunFunc
	stopCh chan struct{}
}

func New(database *sql.DB, run RunFunc) *Watcher {
	return &Watcher{
		db:     database,
		run:    run,
		stopCh: make(chan struct{}),
	}
}

func (w *Watcher) Start() {
	go w.loop()
}

func (w *Watcher) Stop() {
	close(w.stopCh)
}

func (w *Watcher) loop() {
	ticker := time.NewTicker(2 * time.Hour)
	defer ticker.Stop()

	w.check() // run once immediately on start

	for {
		select {
		case <-ticker.C:
			w.check()
		case <-w.stopCh:
			return
		}
	}
}

func (w *Watcher) check() {
	books, err := db.GetReleasedBooks(w.db)
	if err != nil {
		log.Printf("watcher: list released books: %v", err)
		return
	}
	for _, b := range books {
		b := b
		go w.process(b)
	}
}

func (w *Watcher) process(book db.WatchedBook) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()

	if err := w.run(ctx, book); err != nil {
		log.Printf("watcher: pipeline failed for %q: %v", book.Title, err)
		failCount, _ := db.IncrementFailCount(w.db, book.ID)
		if failCount >= db.MaxFetchAttempts {
			log.Printf("watcher: giving up on %q after %d attempts", book.Title, failCount)
			_ = db.UpdateStatus(w.db, book.ID, db.StatusFailed)
		} else {
			_ = db.UpdateStatus(w.db, book.ID, db.StatusReleased)
		}
	}
}
