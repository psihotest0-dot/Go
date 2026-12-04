package ingest

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pngHeader is the start of a PNG that says it is w×h: its signature and its IHDR chunk, all that
// image.DecodeConfig reads. A picture bomb is no more than this and a little compressed nothing.
func pngHeader(w, h uint32) []byte {
	var b bytes.Buffer
	b.WriteString("\x89PNG\r\n\x1a\n")
	ihdr := make([]byte, 17)
	copy(ihdr, "IHDR")
	binary.BigEndian.PutUint32(ihdr[4:], w)
	binary.BigEndian.PutUint32(ihdr[8:], h)
	ihdr[12] = 8 // bit depth; colour type 0 (grey), the rest 0
	_ = binary.Write(&b, binary.BigEndian, uint32(13))
	b.Write(ihdr)
	_ = binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(ihdr))
	return b.Bytes()
}

// P72: a picture that says it is 20000×20000 is refused from its header, on both ways of reading
// it, and it is not tried again.
func TestAPictureWithTooManyPixelsIsRefused(t *testing.T) {
	bomb := pngHeader(20000, 20000)
	for _, e := range []*ImageOCRExtractor{NewImageOCRExtractor(), NewImageOCRExtractor().WithPhotoCleanup()} {
		e.photoRunFn = func(context.Context, []byte, string) (string, float64, error) { panic("the picture was read") }
		_, err := e.Extract(t.Context(), bytes.NewReader(bomb))
		require.ErrorIs(t, err, ErrPictureTooLarge)
		assert.Contains(t, err.Error(), "400 megapixels")
		assert.True(t, IsPermanent(err))
	}
}

// Up to the limit nothing is taken from the picture: the reader gives it back whole.
func TestAPictureUpToTheLimitIsReadWhole(t *testing.T) {
	for _, picture := range [][]byte{
		append(pngHeader(7745, 7745), "rest of the picture"...), // 59.98 megapixels
		[]byte("GIF89a, a format the check does not know"),
		{},
	} {
		r, err := checkPictureSize(bytes.NewReader(picture))
		require.NoError(t, err)
		got, err := io.ReadAll(r)
		require.NoError(t, err)
		assert.Equal(t, picture, got)
	}
	_, err := checkPictureSize(bytes.NewReader(pngHeader(7746, 7746)))
	assert.True(t, errors.Is(err, ErrPictureTooLarge), "60.0 megapixels and a little")
}
