package ingest

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"io"
)

// MaxPicturePixels bounds the pictures OCR reads (P72). A picture is decoded whole: a PNG of 47 KB
// that says it is 20000×20000 took 381 MB in the backend before a pixel was read. The owner's phone
// photos are up to about 50 megapixels, so 60 leaves them be.
const MaxPicturePixels = 60_000_000

// ErrPictureTooLarge is a picture of more than MaxPicturePixels pixels.
var ErrPictureTooLarge = errors.New("the picture has too many pixels")

// checkPictureSize reads the size a picture's header gives (image.DecodeConfig: no pixel is
// decoded) and fails with ErrPictureTooLarge for one over MaxPicturePixels. It gives back a reader
// of the whole picture, the header included. A format Go does not know is let through: Tesseract
// decides about it, as before.
func checkPictureSize(r io.Reader) (io.Reader, error) {
	var head bytes.Buffer
	cfg, _, err := image.DecodeConfig(io.TeeReader(r, &head))
	whole := io.MultiReader(&head, r)
	if err != nil {
		return whole, nil
	}
	if pixels := int64(cfg.Width) * int64(cfg.Height); pixels > MaxPicturePixels {
		return nil, fmt.Errorf("%w: %d×%d is %d megapixels, at most %d", ErrPictureTooLarge,
			cfg.Width, cfg.Height, pixels/1_000_000, MaxPicturePixels/1_000_000)
	}
	return whole, nil
}
