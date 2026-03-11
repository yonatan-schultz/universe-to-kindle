package converter

import (
	"testing"
)

func TestIsAvailable(t *testing.T) {
	// Just ensure it doesn't panic and returns a bool.
	_ = IsAvailable()
}

func TestConvertSameFormat(t *testing.T) {
	// When input is already the target format, Convert must return it unchanged
	// without calling ebook-convert at all.
	c := &Converter{calibrePath: "/nonexistent-calibre"}
	got, err := c.Convert("/tmp/book.mobi", "mobi")
	if err != nil {
		t.Fatalf("Convert same format: %v", err)
	}
	if got != "/tmp/book.mobi" {
		t.Errorf("expected input path returned unchanged, got %q", got)
	}
}

func TestConvertSameFormatCaseInsensitive(t *testing.T) {
	c := &Converter{calibrePath: "/nonexistent-calibre"}
	got, err := c.Convert("/tmp/book.EPUB", "epub")
	if err != nil {
		t.Fatalf("Convert same format (case): %v", err)
	}
	if got != "/tmp/book.EPUB" {
		t.Errorf("expected input path returned unchanged, got %q", got)
	}
}

func TestNewFailsWithoutCalibre(t *testing.T) {
	if IsAvailable() {
		t.Skip("Calibre is installed; skipping unavailability test")
	}
	_, err := New()
	if err == nil {
		t.Error("New() should fail when ebook-convert is not in PATH")
	}
}
