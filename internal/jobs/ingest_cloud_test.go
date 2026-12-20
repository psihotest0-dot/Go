package jobs

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"testing"

	dto "github.com/prometheus/client_model/go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/ingest"
	"go-monolith/metrics"
)

// spentToday is a daily limit of the paid model that is reached: nothing goes to the cloud.
type spentToday struct{}

func (spentToday) Allow() error { return errors.New("the daily limit of the paid LLM is reached") }
func (spentToday) Add(float64)  {}

// The library's worker reads its pictures in the cloud when the cloud's OCR is on there (P172): with the
// daily limit reached nothing is sent, but the reading is counted as stopped by the limit.
func TestTheLibrarysPicturesGoToTheCloudWhenItIsOnThere(t *testing.T) {
	r := ingest.NewCloudOCR("k", spentToday{}, []string{ingest.PlaceLibrary}).For(ingest.PlaceLibrary)
	require.NotNil(t, r)
	w := NewIngestFileWorker(nil, nil, nil).WithCloudOCR(r)

	var picture bytes.Buffer
	require.NoError(t, png.Encode(&picture, image.NewGray(image.Rect(0, 0, 64, 64))))
	stopped := metrics.CloudOCRReadings.WithLabelValues(ingest.PlaceLibrary, "limit")
	count := func() float64 {
		var m dto.Metric
		require.NoError(t, stopped.Write(&m))
		return m.GetCounter().GetValue()
	}
	before := count()
	_, _ = w.manager.Extract(t.Context(), "scan.png", bytes.NewReader(picture.Bytes()))
	assert.Equal(t, before+1, count())
}
