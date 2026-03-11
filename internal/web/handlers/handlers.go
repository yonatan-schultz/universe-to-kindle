package handlers

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"html/template"
	"net/http"
	"sync"
	"time"

	"universe-to-kindle/internal/converter"
	"universe-to-kindle/internal/db"
	"universe-to-kindle/internal/mailer"
	"universe-to-kindle/internal/search"
	webtmpl "universe-to-kindle/internal/web/templates"
)

type Handler struct {
	db       *sql.DB
	settings *db.SettingsStore
	tmpl     *template.Template

	mu         sync.Mutex
	oauthState string
}

func New(database *sql.DB, store *db.SettingsStore) (*Handler, error) {
	tmpl, err := template.ParseFS(webtmpl.FS, "*.html")
	if err != nil {
		return nil, err
	}
	return &Handler{db: database, settings: store, tmpl: tmpl}, nil
}

func (h *Handler) render(w http.ResponseWriter, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := h.tmpl.ExecuteTemplate(w, name, data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (h *Handler) liveMailer() *mailer.Mailer {
	s := h.settings.All()
	return mailer.New(
		s[db.SettingOAuthClientID],
		s[db.SettingOAuthClientSecret],
		s[db.SettingOAuthRedirectURI],
		s[db.SettingOAuthTokenFile],
		s[db.SettingFromEmail],
	)
}

func (h *Handler) liveSearch() *search.Client {
	s := h.settings.All()
	return search.NewClient(search.Config{
		GoogleBooksAPIKey: s[db.SettingGoogleBooksAPIKey],
		HardcoverAPIKey:   s[db.SettingHardcoverAPIKey],
	})
}

// ── Watch list ────────────────────────────────────────────────────────────────

func (h *Handler) Index(w http.ResponseWriter, r *http.Request) {
	h.render(w, "index.html", nil)
}

func (h *Handler) Search(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	filter := r.URL.Query().Get("filter")

	if q == "" {
		h.render(w, "search_results.html", nil)
		return
	}

	client := h.liveSearch()
	var (
		results []search.Book
		err     error
	)
	switch filter {
	case "author":
		results, err = client.SearchByAuthor(q)
	case "title":
		results, err = client.SearchByTitle(q)
	case "series":
		results, err = client.SearchBySeries(q)
	default:
		results, err = client.Search(q)
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	watched := map[string]bool{}
	if wbs, err := db.ListBooks(h.db); err == nil {
		for _, b := range wbs {
			watched[b.ID] = true
		}
	}

	h.render(w, "search_results.html", map[string]any{
		"Results": results,
		"Watched": watched,
	})
}

func (h *Handler) Watch(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	id := r.FormValue("id")
	if id == "" {
		http.Error(w, "missing id", http.StatusBadRequest)
		return
	}

	book, err := h.liveSearch().GetVolume(id)
	if err != nil || book == nil {
		book = &search.Book{
			ID:     id,
			Title:  r.FormValue("title"),
			Author: r.FormValue("author"),
		}
	}

	if err := db.AddBook(h.db, db.WatchedBook{
		ID:          book.ID,
		Title:       book.Title,
		Author:      book.Author,
		Series:      book.Series,
		SeriesPos:   book.SeriesPos,
		ReleaseDate: book.ReleaseDate,
		CoverURL:    book.CoverURL,
		Description: book.Description,
		ISBN:        book.ISBN,
	}); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html")
	w.Write([]byte(`<button class="btn btn-watching" disabled>Watching</button>`))
}

func (h *Handler) Unwatch(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := db.RemoveBook(h.db, r.FormValue("id")); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	books, err := db.ListBooks(h.db)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.render(w, "watchlist.html", map[string]any{"Books": books})
}

func (h *Handler) WatchList(w http.ResponseWriter, r *http.Request) {
	books, err := db.ListBooks(h.db)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.render(w, "watchlist.html", map[string]any{"Books": books})
}

// ── Settings ──────────────────────────────────────────────────────────────────

// secretSettingKeys lists keys that must never be sent to the template.
var secretSettingKeys = []string{
	db.SettingOAuthClientSecret,
	db.SettingHardcoverAPIKey,
	db.SettingZLibraryPassword,
	db.SettingMobilismPassword,
}

func (h *Handler) Settings(w http.ResponseWriter, r *http.Request) {
	s := h.settings.All()
	// Scrub secret values — the template uses HasSecret() instead.
	for _, k := range secretSettingKeys {
		delete(s, k)
	}
	h.render(w, "settings.html", map[string]any{
		"S":                s,
		"HasSecret":        h.settings.HasValue,
		"Authorized":       h.liveMailer().IsAuthorized(),
		"CalibreAvailable": converter.IsAvailable(),
		"Flash":            r.URL.Query().Get("flash"),
		"Error":            r.URL.Query().Get("error"),
	})
}

// SaveSettings handles POST /settings.
// Secret fields are only written when a non-empty value is submitted,
// so leaving a password field blank preserves the stored value.
func (h *Handler) SaveSettings(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Non-secret: always write (allows clearing the field).
	plain := []string{
		db.SettingKindleEmail,
		db.SettingFromEmail,
		db.SettingOAuthClientID,
		db.SettingOAuthRedirectURI,
		db.SettingGoogleBooksAPIKey,
		db.SettingZLibraryBaseURL,
		db.SettingZLibraryEmail,
		db.SettingMobilismUsername,
	}
	// Secret: only write if the user typed a new value.
	secret := []string{
		db.SettingOAuthClientSecret,
		db.SettingHardcoverAPIKey,
		db.SettingZLibraryPassword,
		db.SettingMobilismPassword,
	}

	toSave := make(map[string]string)
	for _, k := range plain {
		toSave[k] = r.FormValue(k)
	}
	for _, k := range secret {
		if v := r.FormValue(k); v != "" {
			toSave[k] = v
		}
	}

	if err := h.settings.Set(toSave); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<div id="flash" class="flash-ok">Settings saved.</div>`))
		return
	}
	http.Redirect(w, r, "/settings?flash=Settings+saved", http.StatusFound)
}

// ── Test endpoints ────────────────────────────────────────────────────────────

func (h *Handler) TestGmail(w http.ResponseWriter, r *http.Request) {
	m := h.liveMailer()
	if !m.IsAuthorized() {
		h.testResult(w, false, "Not authorized — complete the OAuth flow first")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	to := h.settings.Get(db.SettingKindleEmail)
	if to == "" {
		h.testResult(w, false, "Kindle email is not configured")
		return
	}
	if err := m.SendText(ctx, to, "Universe to Kindle — test", "This is a test email from Universe to Kindle."); err != nil {
		h.testResult(w, false, fmt.Sprintf("Send failed: %v", err))
		return
	}
	h.testResult(w, true, fmt.Sprintf("Test email sent to %s", to))
}

func (h *Handler) TestGoogleBooks(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	results, err := h.liveSearch().SearchWithContext(ctx, "foundation")
	if err != nil {
		h.testResult(w, false, fmt.Sprintf("Search failed: %v", err))
		return
	}
	h.testResult(w, true, fmt.Sprintf("OK — %d results for 'foundation'", len(results)))
}

func (h *Handler) TestHardcover(w http.ResponseWriter, r *http.Request) {
	key := h.settings.Get(db.SettingHardcoverAPIKey)
	if key == "" {
		h.testResult(w, false, "No Hardcover API key configured")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	client := search.NewClient(search.Config{HardcoverAPIKey: key})
	results, err := client.SearchWithContext(ctx, "mistborn")
	if err != nil {
		h.testResult(w, false, fmt.Sprintf("Hardcover search failed: %v", err))
		return
	}
	h.testResult(w, true, fmt.Sprintf("OK — %d results for 'mistborn'", len(results)))
}

func (h *Handler) testResult(w http.ResponseWriter, ok bool, msg string) {
	w.Header().Set("Content-Type", "text/html")
	cls, icon := "test-err", "✗"
	if ok {
		cls, icon = "test-ok", "✓"
	}
	fmt.Fprintf(w, `<span class="%s">%s %s</span>`, cls, icon, template.HTMLEscapeString(msg))
}

// ── OAuth ─────────────────────────────────────────────────────────────────────

func (h *Handler) OAuthStart(w http.ResponseWriter, r *http.Request) {
	state := randomHex(16)
	h.mu.Lock()
	h.oauthState = state
	h.mu.Unlock()
	http.Redirect(w, r, h.liveMailer().AuthURL(state), http.StatusFound)
}

func (h *Handler) OAuthCallback(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	expected := h.oauthState
	h.mu.Unlock()

	if r.URL.Query().Get("state") != expected || expected == "" {
		http.Redirect(w, r, "/settings?error=invalid+oauth+state", http.StatusFound)
		return
	}
	code := r.URL.Query().Get("code")
	if code == "" {
		http.Redirect(w, r, "/settings?error=missing+oauth+code", http.StatusFound)
		return
	}
	if err := h.liveMailer().ExchangeCode(r.Context(), code); err != nil {
		http.Redirect(w, r, "/settings?error=oauth+exchange+failed", http.StatusFound)
		return
	}
	h.mu.Lock()
	h.oauthState = ""
	h.mu.Unlock()
	http.Redirect(w, r, "/settings?flash=Successfully+authorized+with+Google", http.StatusFound)
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
