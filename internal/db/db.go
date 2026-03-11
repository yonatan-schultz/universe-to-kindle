package db

import (
	"database/sql"
	"fmt"

	_ "modernc.org/sqlite"
)

func Open(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open db: %w", err)
	}
	db.SetMaxOpenConns(1)
	if err := migrate(db); err != nil {
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return db, nil
}

func migrate(db *sql.DB) error {
	_, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS watched_books (
			id           TEXT PRIMARY KEY,
			title        TEXT NOT NULL,
			author       TEXT NOT NULL,
			series       TEXT,
			series_pos   REAL,
			release_date TEXT,
			cover_url    TEXT,
			description  TEXT,
			isbn         TEXT,
			status       TEXT NOT NULL DEFAULT 'watching',
			fail_count   INTEGER NOT NULL DEFAULT 0,
			added_at     DATETIME NOT NULL DEFAULT (datetime('now'))
		);

		CREATE TABLE IF NOT EXISTS settings (
			key   TEXT PRIMARY KEY,
			value TEXT NOT NULL DEFAULT ''
		);
	`)
	return err
}
