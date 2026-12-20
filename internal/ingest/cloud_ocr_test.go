package ingest

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/config"
)

// fakeSpend is the daily limit of the paid model.
type fakeSpend struct {
	refuse error
	added  float64
}

func (s *fakeSpend) Allow() error    { return s.refuse }
func (s *fakeSpend) Add(usd float64) { s.added += usd }

// cloudServer answers /v1/tools/ocr with status and body, and counts the requests.
func cloudServer(t *testing.T, status int, body string) (*CloudOCR, *fakeSpend, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		assert.Equal(t, "Bearer test-key", r.Header.Get("Authorization"))
		mr, err := r.MultipartReader()
		require.NoError(t, err)
		first, err := mr.NextPart()
		require.NoError(t, err)
		assert.Equal(t, "purpose", first.FormName(), "the provider wants the purpose before the file")
		purpose, _ := io.ReadAll(first)
		assert.Equal(t, "text_recognition", string(purpose))
		file, err := mr.NextPart()
		require.NoError(t, err)
		assert.Equal(t, "file", file.FormName())
		assert.Equal(t, "picture.png", file.FileName())
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	spend := &fakeSpend{}
	c := NewCloudOCR("test-key", spend, []string{PlaceBills})
	c.url = srv.URL
	return c, spend, &calls
}

// pngBytes is enough of a PNG for the name it is sent under.
var pngBytes = []byte("\x89PNG\r\n\x1a\n0000IHDR")

func TestTheCloudsReadingIsPaidAndCleaned(t *testing.T) {
	c, spend, _ := cloudServer(t, http.StatusOK, "\n\n\n"+`{"object":"ocr.result","page_count":1,"pages":[{"index":0,"text":"## Rechnung\n<table><tr><td>Summe</td><td>58,40</td></tr></table>","finish_reason":"stop"}]}`)
	text, outcome := c.For(PlaceBills).read(t.Context(), pngBytes)
	assert.Equal(t, cloudRead, outcome)
	assert.Equal(t, "Rechnung\nSumme | 58,40", text)
	assert.InDelta(t, 0.000225, spend.added, 1e-12)
}

func TestACloudReadingCutAtTheLengthLimitIsPaidButNotUsed(t *testing.T) {
	c, spend, _ := cloudServer(t, http.StatusOK, `{"page_count":1,"pages":[{"text":"<table><tr><td></td>","finish_reason":"length"}]}`)
	text, outcome := c.For(PlaceBills).read(t.Context(), pngBytes)
	assert.Equal(t, cloudCut, outcome)
	assert.Empty(t, text)
	assert.InDelta(t, 0.000225, spend.added, 1e-12)
}

func TestACloudReadingThatFailedAfterItStartedIsNotPaid(t *testing.T) {
	c, spend, _ := cloudServer(t, http.StatusOK, `{"error":{"message":"OCR did not finish in time"}}`)
	_, outcome := c.For(PlaceBills).read(t.Context(), pngBytes)
	assert.Equal(t, cloudFailed, outcome)
	assert.Zero(t, spend.added)
}

func TestTheCloudsRefusalsAreOutcomes(t *testing.T) {
	for status, want := range map[int]string{
		http.StatusTooManyRequests: cloudBusy,
		http.StatusPaymentRequired: cloudNoBalance,
		http.StatusBadGateway:      cloudFailed,
	} {
		// An answer that would read well otherwise: the status decides.
		c, spend, _ := cloudServer(t, status, `{"page_count":1,"pages":[{"text":"Rechnung 58,40","finish_reason":"stop"}]}`)
		_, outcome := c.For(PlaceBills).read(t.Context(), pngBytes)
		assert.Equal(t, want, outcome, status)
		assert.Zero(t, spend.added)
	}
}

func TestAnAnswerWithoutAPageCountIsPaidByItsPagesAndANullErrorIsNoError(t *testing.T) {
	c, spend, _ := cloudServer(t, http.StatusOK, `{"pages":[{"text":"Rechnung 58,40","finish_reason":"stop"}],"error":null}`)
	text, outcome := c.For(PlaceBills).read(t.Context(), pngBytes)
	assert.Equal(t, cloudRead, outcome)
	assert.Equal(t, "Rechnung 58,40", text)
	assert.InDelta(t, 0.000225, spend.added, 1e-12)
}

func TestACloudAnswerWithoutTextIsEmptyButPaid(t *testing.T) {
	c, spend, _ := cloudServer(t, http.StatusOK, `{"page_count":1,"pages":[{"text":"## 1","finish_reason":"stop"}]}`)
	text, outcome := c.For(PlaceBills).read(t.Context(), pngBytes)
	assert.Equal(t, cloudEmpty, outcome)
	assert.Empty(t, text)
	assert.InDelta(t, 0.000225, spend.added, 1e-12)
}

func TestNothingIsSentAtTheDailyLimit(t *testing.T) {
	c, spend, calls := cloudServer(t, http.StatusOK, `{}`)
	spend.refuse = errors.New("the daily limit of the paid LLM is reached")
	_, outcome := c.For(PlaceBills).read(t.Context(), pngBytes)
	assert.Equal(t, cloudLimit, outcome)
	assert.Zero(t, calls.Load())
}

func TestTheCloudReadsOnlyInItsPlaces(t *testing.T) {
	c := NewCloudOCR("k", nil, []string{PlaceBills})
	assert.NotNil(t, c.For(PlaceBills))
	assert.Nil(t, c.For(PlaceLibrary))
	assert.Nil(t, (*CloudOCR)(nil).For(PlaceBills), "the cloud's OCR is off")
	assert.ElementsMatch(t, config.DeepSeekOCRPlaceNames, []string{PlaceLibrary, PlaceBills, PlaceAttachments})
}

func TestTheTwoReadingsAreMerged(t *testing.T) {
	c, _, _ := cloudServer(t, http.StatusOK, `{"page_count":1,"pages":[{"text":"Betrag: 58,40 EUR","finish_reason":"stop"}]}`)
	text, err := c.For(PlaceBills).combine(t.Context(), pngBytes, func() (tessReading, error) {
		return tessReading{text: "Tesseract's own text", lines: []tessLine{
			{"IBAN DE12 5001 0517 0648 4898 90", 70}, {"Betrag: 58,40 EUR", 90},
		}}, nil
	})
	require.NoError(t, err)
	assert.Equal(t, "IBAN DE12 5001 0517 0648 4898 90\nBetrag: 58,40 EUR", text)
}

func TestWhenTheCloudFailsTesseractsReadingStays(t *testing.T) {
	c, _, _ := cloudServer(t, http.StatusTooManyRequests, `{}`)
	text, err := c.For(PlaceBills).combine(t.Context(), pngBytes, func() (tessReading, error) {
		return tessReading{text: "Tesseract's text"}, nil
	})
	require.NoError(t, err)
	assert.Equal(t, "Tesseract's text", text)
}

func TestWhenTesseractFailsTheCloudsReadingIsUsedAlone(t *testing.T) {
	c, _, _ := cloudServer(t, http.StatusOK, `{"page_count":1,"pages":[{"text":"Только облако","finish_reason":"stop"}]}`)
	text, err := c.For(PlaceBills).combine(t.Context(), pngBytes, func() (tessReading, error) {
		return tessReading{}, errors.New("tesseract crashed")
	})
	require.NoError(t, err)
	assert.Equal(t, "Только облако", text)

	c, _, _ = cloudServer(t, http.StatusBadGateway, `{}`)
	_, err = c.For(PlaceBills).combine(t.Context(), pngBytes, func() (tessReading, error) {
		return tessReading{}, errors.New("tesseract crashed")
	})
	require.ErrorContains(t, err, "tesseract crashed", "both failed: Tesseract's error")
}

func TestWithoutTheCloudOnlyTesseractReads(t *testing.T) {
	var r *CloudReading
	text, err := r.combine(t.Context(), pngBytes, func() (tessReading, error) { return tessReading{text: "alone"}, nil })
	require.NoError(t, err)
	assert.Equal(t, "alone", text)
}

func TestTheCloudReachesThePicturesAndTheScannedPages(t *testing.T) {
	r := NewCloudOCR("k", nil, []string{PlaceAttachments}).For(PlaceAttachments)
	seen := 0
	for _, ex := range NewManager(WithPhotos(), WithCloud(r)).extractors {
		switch x := ex.(type) {
		case *ImageOCRExtractor:
			assert.Same(t, r, x.cloud)
			assert.True(t, x.photo, "the photo path stays")
			seen++
		case *PDFExtractor:
			assert.Same(t, r, x.cloud)
			seen++
		}
	}
	assert.Equal(t, 2, seen)
	for _, ex := range NewManager(WithCloud(nil)).extractors {
		if x, ok := ex.(*ImageOCRExtractor); ok {
			assert.Nil(t, x.cloud)
		}
	}
}

func TestTheKeyIsKeptOutOfALoggedError(t *testing.T) {
	err := redactKey(errors.New(`Post "https://x?k=sk-secret": dial tcp`), "sk-secret")
	assert.False(t, strings.Contains(err.Error(), "sk-secret"))
}
