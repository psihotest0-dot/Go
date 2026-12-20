package ingest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"strings"
	"time"

	"go-monolith/metrics"
)

// The cloud's OCR (P172, the owner, 2026-12-20): DeepSeek's POST /v1/tools/ocr reads a picture a
// second time, next to Tesseract, in the places the owner turned it on for (DEEPSEEK_OCR_ENABLED,
// DEEPSEEK_OCR_PLACES): the scanned pages and pictures of the library, the bills (a photo sent to
// Telegram is read as one first), and the documents attached to a conversation (the paperclip, a
// document or picture sent to Telegram). The two readings are merged (ocr_merge.go). Whatever goes
// wrong in the cloud - an error, the daily limit of the paid model, a busy account, an answer cut at
// the length limit (it loops on a painting or a screenshot of code) - leaves Tesseract's reading as
// it was: it is never retried.

// The places the cloud's OCR can be turned on for (config.DeepSeekOCRPlaceNames has the same names).
const (
	PlaceLibrary     = "library"
	PlaceBills       = "bills"
	PlaceAttachments = "attachments"
)

const (
	// cloudOCRURL is DeepSeek's OCR (api-docs.deepseek.com/guides/ocr).
	cloudOCRURL = "https://api.deepseek.com/v1/tools/ocr"
	// cloudOCRPagePrice is what a page costs: $0.225 for 1000 (the pricing page, 2026-12-20). A
	// picture is one page.
	cloudOCRPagePrice = 0.225 / 1000
	// cloudOCRTimeout bounds one picture: it takes ~2.7 s; the provider gives up after 180 s.
	cloudOCRTimeout = 60 * time.Second
	// cloudOCRMaxAnswer bounds the answer read: a page cut at 8192 tokens is ~20 KB of text.
	cloudOCRMaxAnswer = 4 << 20
)

// The outcomes of a cloud reading, in cloud_ocr_readings_total{outcome}.
const (
	cloudRead      = "read"       // its text was used
	cloudOnly      = "cloud_only" // Tesseract failed, the cloud's text was used alone
	cloudCut       = "cut"        // cut at the length limit (a loop): not used, but paid
	cloudEmpty     = "empty"      // nothing readable in it
	cloudFailed    = "failed"     // an error, a timeout, an answer that is not one
	cloudBusy      = "busy"       // 429: the account's 15 readings at once are taken
	cloudNoBalance = "no_balance" // 402
	cloudLimit     = "limit"      // the daily limit of the paid model is reached; nothing was sent
)

// SpendLimit is the daily limit of the paid model (llm.SpendGuard): one limit for everything paid.
type SpendLimit interface {
	Allow() error
	Add(usd float64)
}

// CloudOCR is the account of the cloud's OCR and the places it is on for.
type CloudOCR struct {
	url    string
	key    string
	client *http.Client
	spend  SpendLimit
	places map[string]bool
}

// NewCloudOCR is the cloud's OCR with the key of the paid account, its daily limit, and the places it
// reads in.
func NewCloudOCR(key string, spend SpendLimit, places []string) *CloudOCR {
	c := &CloudOCR{url: cloudOCRURL, key: key, client: &http.Client{Timeout: cloudOCRTimeout}, spend: spend, places: map[string]bool{}}
	for _, p := range places {
		c.places[p] = true
	}
	return c
}

// For is the cloud's reading in a place, or nil when it is not on there (or c is nil).
func (c *CloudOCR) For(place string) *CloudReading {
	if c == nil || !c.places[place] {
		return nil
	}
	return &CloudReading{ocr: c, place: place}
}

// CloudReading is the cloud's OCR in one place (its name is in the metrics and the log).
type CloudReading struct {
	ocr   *CloudOCR
	place string
}

// cloudAnswer is the part of the answer of /v1/tools/ocr that is used.
type cloudAnswer struct {
	PageCount int `json:"page_count"`
	Pages     []struct {
		Text         string `json:"text"`
		FinishReason string `json:"finish_reason"`
	} `json:"pages"`
	Error json.RawMessage `json:"error"`
}

// read sends the picture to the cloud and returns its text, cleaned (cleanCloudText), and the outcome.
// The text is never logged: a bill has an address and an account in it.
func (r *CloudReading) read(ctx context.Context, picture []byte) (string, string) {
	c := r.ocr
	if c.spend != nil {
		if err := c.spend.Allow(); err != nil {
			return "", cloudLimit
		}
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	// The provider wants the purpose before the file.
	if err := form.WriteField("purpose", "text_recognition"); err != nil {
		return "", cloudFailed
	}
	part, err := form.CreateFormFile("file", pictureName(picture))
	if err != nil {
		return "", cloudFailed
	}
	if _, err := part.Write(picture); err != nil {
		return "", cloudFailed
	}
	if err := form.Close(); err != nil {
		return "", cloudFailed
	}
	ctx, cancel := context.WithTimeout(ctx, cloudOCRTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, &body)
	if err != nil {
		return "", cloudFailed
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("Content-Type", form.FormDataContentType())
	resp, err := c.client.Do(req)
	if err != nil {
		slog.WarnContext(ctx, "cloud OCR request failed", slog.String("place", r.place), slog.Any("error", redactKey(err, c.key)))
		return "", cloudFailed
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		return "", cloudBusy
	case resp.StatusCode == http.StatusPaymentRequired:
		slog.WarnContext(ctx, "cloud OCR: the paid account has no balance", slog.String("place", r.place))
		return "", cloudNoBalance
	case resp.StatusCode != http.StatusOK:
		slog.WarnContext(ctx, "cloud OCR answered with an error", slog.String("place", r.place), slog.Int("status", resp.StatusCode))
		return "", cloudFailed
	}
	// The provider sends newlines while it works, then one JSON object; the decoder skips them.
	var answer cloudAnswer
	if err := json.NewDecoder(io.LimitReader(resp.Body, cloudOCRMaxAnswer)).Decode(&answer); err != nil {
		slog.WarnContext(ctx, "cloud OCR answer could not be read", slog.String("place", r.place), slog.Any("error", err))
		return "", cloudFailed
	}
	// A reading that failed after it started is a 200 with an error in it, and is not paid.
	if len(answer.Error) > 0 && string(answer.Error) != "null" {
		slog.WarnContext(ctx, "cloud OCR failed", slog.String("place", r.place), slog.String("error", truncateForLog(string(answer.Error))))
		return "", cloudFailed
	}
	pages := answer.PageCount
	if pages == 0 {
		pages = len(answer.Pages)
	}
	if c.spend != nil && pages > 0 {
		c.spend.Add(float64(pages) * cloudOCRPagePrice)
	}
	var texts []string
	for _, p := range answer.Pages {
		if p.FinishReason == "length" {
			return "", cloudCut
		}
		texts = append(texts, p.Text)
	}
	text := cleanCloudText(strings.Join(texts, "\n\n"))
	if !hasReadableText(text) {
		return "", cloudEmpty
	}
	return text, cloudRead
}

// combine reads the picture with Tesseract (tess) and in the cloud at the same time and merges the
// two readings. Without a cloud reading in this place (r is nil) it is Tesseract's reading alone.
func (r *CloudReading) combine(ctx context.Context, picture []byte, tess func() (tessReading, error)) (string, error) {
	if r == nil {
		t, err := tess()
		return t.text, err
	}
	started := time.Now()
	type cloudResult struct{ text, outcome string }
	done := make(chan cloudResult, 1)
	go func() {
		text, outcome := r.read(ctx, picture)
		done <- cloudResult{text, outcome}
	}()
	t, tessErr := tess()
	c := <-done

	outcome, added := c.outcome, 0
	text, err := t.text, tessErr
	if c.outcome == cloudRead {
		if tessErr != nil {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			outcome, text, err = cloudOnly, c.text, nil
		} else {
			text, added = mergeReadings(t.lines, c.text)
		}
	}
	metrics.CloudOCRReadings.WithLabelValues(r.place, outcome).Inc()
	metrics.CloudOCRLinesAdded.Add(float64(added))
	slog.InfoContext(ctx, "cloud OCR", slog.String("place", r.place), slog.String("outcome", outcome),
		slog.Int("tesseract_lines_added", added), slog.Duration("took", time.Since(started)))
	return text, err
}

// pictureName is the name the picture is sent under (the provider tells the format by the content).
func pictureName(picture []byte) string {
	switch http.DetectContentType(picture) {
	case "image/jpeg":
		return "picture.jpg"
	case "image/png":
		return "picture.png"
	case "image/webp":
		return "picture.webp"
	case "image/gif":
		return "picture.gif"
	case "image/bmp":
		return "picture.bmp"
	}
	return "picture.png"
}

// redactKey keeps the key out of an error that is logged.
func redactKey(err error, key string) error {
	if key == "" || !strings.Contains(err.Error(), key) {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), key, "***"))
}

// truncateForLog keeps an error of the provider short in the log.
func truncateForLog(s string) string {
	const limit = 300
	if len(s) > limit {
		return s[:limit] + "…"
	}
	return s
}
