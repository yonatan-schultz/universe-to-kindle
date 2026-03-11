package converter

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Converter wraps Calibre's ebook-convert CLI.
type Converter struct {
	calibrePath string
}

// New returns a Converter. It verifies that ebook-convert is available.
func New() (*Converter, error) {
	path, err := exec.LookPath("ebook-convert")
	if err != nil {
		return nil, fmt.Errorf("ebook-convert not found in PATH; install Calibre: %w", err)
	}
	return &Converter{calibrePath: path}, nil
}

// Convert converts inputPath to the given output format (e.g. "mobi", "epub").
// Returns the path to the converted file.
func (c *Converter) Convert(inputPath, outputFormat string) (string, error) {
	ext := strings.TrimPrefix(filepath.Ext(inputPath), ".")
	if strings.EqualFold(ext, outputFormat) {
		return inputPath, nil
	}

	outputPath := strings.TrimSuffix(inputPath, filepath.Ext(inputPath)) + "." + outputFormat

	cmd := exec.Command(c.calibrePath,
		inputPath,
		outputPath,
		"--output-profile", "kindle",
		"--no-inline-toc",
	)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("ebook-convert: %w", err)
	}
	return outputPath, nil
}

// IsAvailable returns true if ebook-convert is in PATH.
func IsAvailable() bool {
	_, err := exec.LookPath("ebook-convert")
	return err == nil
}
