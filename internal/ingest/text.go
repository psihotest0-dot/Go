package ingest

import (
	"context"
	"io"
	"strings"
)

// TextExtractor reads files that are text already.
type TextExtractor struct{}

func NewTextExtractor() *TextExtractor {
	return &TextExtractor{}
}

func (e *TextExtractor) Name() string {
	return "TextExtractor"
}

// Supports tells whether the type or the extension is one of plain text, Markdown, CSV, JSON, YAML or a log.
func (e *TextExtractor) Supports(mimeType, ext string) bool {
	if strings.HasPrefix(mimeType, "text/plain") ||
		strings.HasPrefix(mimeType, "text/markdown") ||
		strings.HasPrefix(mimeType, "text/csv") ||
		strings.HasPrefix(mimeType, "application/json") ||
		strings.HasPrefix(mimeType, "application/yaml") ||
		strings.HasPrefix(mimeType, "application/x-yaml") ||
		strings.HasPrefix(mimeType, "text/yaml") ||
		strings.HasPrefix(mimeType, "text/x-yaml") {
		return true
	}

	exts := []string{".txt", ".md", ".csv", ".json", ".yaml", ".yml", ".log"}
	ext = strings.ToLower(ext)
	for _, x := range exts {
		if x == ext {
			return true
		}
	}

	return false
}

func (e *TextExtractor) Extract(ctx context.Context, r io.Reader) (string, error) {
	raw, err := io.ReadAll(r)
	if err != nil {
		return "", err
	}
	return decodeText(raw), nil
}
