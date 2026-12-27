package ingest

import (
	"context"
	"io"
)

// Extractor takes the text out of one kind of files.
type Extractor interface {
	Name() string
	Supports(mimeType, ext string) bool
	Extract(ctx context.Context, reader io.Reader) (string, error)
}
