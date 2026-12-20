package ingest

import (
	"bytes"
	"image"
	"image/png"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

// printedPage is a clean picture of rows of text (a 7 x 13 bitmap font blown up five times).
func printedPage(t *testing.T, rows ...string) []byte {
	t.Helper()
	small := image.NewGray(image.Rect(0, 0, 160, 20+17*len(rows)))
	draw.Draw(small, small.Rect, image.White, image.Point{}, draw.Src)
	d := font.Drawer{Dst: small, Src: image.Black, Face: basicfont.Face7x13}
	for i, r := range rows {
		d.Dot = fixed.P(8, 16+i*17)
		d.DrawString(r)
	}
	big := image.NewGray(image.Rect(0, 0, small.Rect.Dx()*5, small.Rect.Dy()*5))
	draw.NearestNeighbor.Scale(big, big.Rect, small, small.Rect, draw.Src, nil)
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, big))
	return b.Bytes()
}

// A picture of the library (not read as a phone photo) is read by the real Tesseract and in the
// cloud, and the line the cloud left out comes back from Tesseract's lines.
func TestAPictureIsReadInTheCloudAndTesseractsLinesFillItsGaps(t *testing.T) {
	requireTools(t, "tesseract")
	if !OCRLanguagesInstalled(t.Context(), "eng") {
		t.Skip("eng.traineddata is not installed")
	}
	c, _, calls := cloudServer(t, http.StatusOK, `{"page_count":1,"pages":[{"text":"Summe 58,40 EUR","finish_reason":"stop"}]}`)
	e := NewImageOCRExtractor().WithLanguages("eng").WithCloud(c.For(PlaceBills))
	require.False(t, e.photo)

	text, err := e.Extract(t.Context(), bytes.NewReader(printedPage(t, "Rechnung Nr 4711", "Summe 58,40 EUR")))
	require.NoError(t, err)
	assert.Equal(t, int32(1), calls.Load())
	assert.True(t, strings.HasPrefix(text, "Rechnung"), text)
	assert.Contains(t, text, "4711")
	assert.Contains(t, text, "Summe 58,40 EUR")
}

// A scanned page of a PDF (no text of its own) is read in the cloud too.
func TestAScannedPageIsReadInTheCloud(t *testing.T) {
	e := NewPDFExtractor()
	requireTools(t, e.pdftotext, e.pdfinfo, e.pdftoppm, "tesseract")
	c, _, calls := cloudServer(t, http.StatusOK, `{"page_count":1,"pages":[{"text":"Seite aus der Wolke","finish_reason":"stop"}]}`)

	text, err := e.WithCloud(c.For(PlaceBills)).Extract(t.Context(), bytes.NewReader(blankPagesPDF(1)))
	require.NoError(t, err)
	assert.Equal(t, int32(1), calls.Load())
	assert.Contains(t, text, "Seite aus der Wolke")
}
