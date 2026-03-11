package handlers

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"universe-to-kindle/internal/crypto"
	"universe-to-kindle/internal/db"
)

func testHandler(t *testing.T) *Handler {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	enc, _ := crypto.New(make([]byte, 32))
	store := db.NewSettingsStore(database, enc)

	h, err := New(database, store)
	if err != nil {
		t.Fatalf("handlers.New: %v", err)
	}
	return h
}

func TestIndexReturns200(t *testing.T) {
	h := testHandler(t)
	rec := httptest.NewRecorder()
	h.Index(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK {
		t.Errorf("Index: got %d, want 200", rec.Code)
	}
}

func TestWatchListEmpty(t *testing.T) {
	h := testHandler(t)
	rec := httptest.NewRecorder()
	h.WatchList(rec, httptest.NewRequest(http.MethodGet, "/watchlist", nil))
	if rec.Code != http.StatusOK {
		t.Errorf("WatchList: got %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "not watching") {
		t.Error("empty watch list should mention no books being watched")
	}
}

func TestSettingsPageRendersForm(t *testing.T) {
	h := testHandler(t)
	rec := httptest.NewRecorder()
	h.Settings(rec, httptest.NewRequest(http.MethodGet, "/settings", nil))
	if rec.Code != http.StatusOK {
		t.Errorf("Settings: got %d", rec.Code)
	}
	body := rec.Body.String()
	for _, field := range []string{"kindle_email", "from_email", "google_oauth_client_id"} {
		if !strings.Contains(body, field) {
			t.Errorf("Settings page missing field %q", field)
		}
	}
}

func TestSettingsPageNeverRendersSecretValues(t *testing.T) {
	h := testHandler(t)
	h.settings.Set(map[string]string{
		db.SettingOAuthClientSecret: "secretvalue123",
		db.SettingHardcoverAPIKey:   "hc-key-456",
		db.SettingZLibraryPassword:  "zlibpass789",
		db.SettingMobilismPassword:  "mobpass000",
	})

	rec := httptest.NewRecorder()
	h.Settings(rec, httptest.NewRequest(http.MethodGet, "/settings", nil))

	body := rec.Body.String()
	for _, secret := range []string{"secretvalue123", "hc-key-456", "zlibpass789", "mobpass000"} {
		if strings.Contains(body, secret) {
			t.Errorf("Settings page leaked secret value: %q appears in HTML", secret)
		}
	}
}

func TestSaveSettingsPlainField(t *testing.T) {
	h := testHandler(t)

	form := url.Values{}
	form.Set("kindle_email", "saved@kindle.com")
	form.Set("from_email", "me@gmail.com")
	form.Set("google_oauth_redirect_uri", "http://localhost:8080/oauth/callback")

	req := httptest.NewRequest(http.MethodPost, "/settings", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.SaveSettings(rec, req)

	if rec.Code != http.StatusFound {
		t.Errorf("SaveSettings: got %d, want 302", rec.Code)
	}
	if got := h.settings.Get(db.SettingKindleEmail); got != "saved@kindle.com" {
		t.Errorf("KindleEmail not saved: got %q", got)
	}
}

func TestSaveSettingsSecretNotOverwrittenByBlank(t *testing.T) {
	h := testHandler(t)
	h.settings.Set(map[string]string{db.SettingOAuthClientSecret: "original-secret"})

	// Submit with blank secret field.
	form := url.Values{}
	form.Set("kindle_email", "test@kindle.com")
	form.Set("google_oauth_client_secret", "") // blank
	form.Set("google_oauth_redirect_uri", "http://localhost:8080/oauth/callback")

	req := httptest.NewRequest(http.MethodPost, "/settings", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	h.SaveSettings(httptest.NewRecorder(), req)

	if got := h.settings.Get(db.SettingOAuthClientSecret); got != "original-secret" {
		t.Errorf("blank secret field overwrote stored value: got %q", got)
	}
}

func TestSaveSettingsSecretUpdatedWhenProvided(t *testing.T) {
	h := testHandler(t)
	h.settings.Set(map[string]string{db.SettingOAuthClientSecret: "old-secret"})

	form := url.Values{}
	form.Set("kindle_email", "test@kindle.com")
	form.Set("google_oauth_client_secret", "new-secret")
	form.Set("google_oauth_redirect_uri", "http://localhost:8080/oauth/callback")

	req := httptest.NewRequest(http.MethodPost, "/settings", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	h.SaveSettings(httptest.NewRecorder(), req)

	if got := h.settings.Get(db.SettingOAuthClientSecret); got != "new-secret" {
		t.Errorf("new secret not saved: got %q", got)
	}
}

func TestOAuthCallbackRejectsInvalidState(t *testing.T) {
	h := testHandler(t)
	h.mu.Lock()
	h.oauthState = "validstate"
	h.mu.Unlock()

	req := httptest.NewRequest(http.MethodGet, "/oauth/callback?state=WRONG&code=abc123", nil)
	rec := httptest.NewRecorder()
	h.OAuthCallback(rec, req)

	if rec.Code != http.StatusFound {
		t.Fatalf("expected redirect, got %d", rec.Code)
	}
	loc := rec.Header().Get("Location")
	if !strings.Contains(loc, "error=invalid") {
		t.Errorf("invalid state should redirect with error, got location %q", loc)
	}
	// State must not be cleared on invalid attempt.
	h.mu.Lock()
	state := h.oauthState
	h.mu.Unlock()
	if state != "validstate" {
		t.Error("oauthState should not be cleared on failed validation")
	}
}

func TestOAuthCallbackRejectsEmptyState(t *testing.T) {
	h := testHandler(t)
	// No state set — must reject any callback.
	req := httptest.NewRequest(http.MethodGet, "/oauth/callback?state=anything&code=abc", nil)
	rec := httptest.NewRecorder()
	h.OAuthCallback(rec, req)
	if !strings.Contains(rec.Header().Get("Location"), "error=invalid") {
		t.Error("empty oauthState should reject callback")
	}
}

func TestWatchMissingID(t *testing.T) {
	h := testHandler(t)
	form := url.Values{}
	req := httptest.NewRequest(http.MethodPost, "/watch", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.Watch(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("Watch with no ID: got %d, want 400", rec.Code)
	}
}

func TestUnwatchNonexistent(t *testing.T) {
	h := testHandler(t)
	form := url.Values{}
	form.Set("id", "does-not-exist")
	req := httptest.NewRequest(http.MethodPost, "/unwatch", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.Unwatch(rec, req)
	// Should succeed gracefully (DELETE of nonexistent row is a no-op in SQLite).
	if rec.Code != http.StatusOK {
		t.Errorf("Unwatch nonexistent: got %d, want 200", rec.Code)
	}
}
