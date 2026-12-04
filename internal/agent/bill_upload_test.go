package agent

import (
	"bytes"
	"context"
	"encoding/binary"
	"hash/crc32"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/api"
	"go-monolith/internal/bills"
	"go-monolith/internal/ingest"
)

// P72: a picture of a bill that says it is 20000×20000 gets a clear answer, and the model is not
// asked to read it.
func TestAPictureWithTooManyPixelsIsSaidSo(t *testing.T) {
	e := newBillEnv(t)
	var bomb bytes.Buffer
	bomb.WriteString("\x89PNG\r\n\x1a\n")
	ihdr := make([]byte, 17)
	copy(ihdr, "IHDR")
	binary.BigEndian.PutUint32(ihdr[4:], 20000)
	binary.BigEndian.PutUint32(ihdr[8:], 20000)
	ihdr[12] = 8
	_ = binary.Write(&bomb, binary.BigEndian, uint32(13))
	bomb.Write(ihdr)
	_ = binary.Write(&bomb, binary.BigEndian, crc32.ChecksumIEEE(ihdr))
	svc := bills.NewService(e.db, fakeText{madeUpBill}, ingest.NewImageOCRExtractor().WithPhotoCleanup(), bills.NewExtractor(e.model), e.store, nil)

	out, err := svc.Read(context.Background(), e.userID, e.session, "bomb.png", bomb.Bytes())

	require.NoError(t, err)
	assert.Contains(t, out, "Снимката е твърде голяма — над 60 мегапиксела")
	assert.Empty(t, e.model.Requests, "the model was not asked")
}

// billUpload sends a file to POST /v1/bills as Flet does.
func billUpload(t *testing.T, svc *bills.Service, userID uuid.UUID, session, name string, data []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	require.NoError(t, form.WriteField("session_id", session))
	part, err := form.CreateFormFile("file", name)
	require.NoError(t, err)
	_, err = part.Write(data)
	require.NoError(t, err)
	require.NoError(t, form.Close())
	req := httptest.NewRequest(http.MethodPost, "/v1/bills", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	req = req.WithContext(context.WithValue(req.Context(), api.ParsedUserIDKey, userID))
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

// P73: the upload of a bill checks its conversation's id as every endpoint does, and a file over
// the limit is a 413 also when it fits the room left for the form.
func TestABillUploadChecksItsSessionAndItsSize(t *testing.T) {
	e := newBillEnv(t)
	for _, session := range []string{"a\x01b", strings.Repeat("я", 129), "   "} {
		rec := billUpload(t, e.svc, e.userID, session, "bill.pdf", []byte("%PDF-1.4 a bill"))
		assert.Equal(t, http.StatusBadRequest, rec.Code, "%q", session)
	}
	assert.Empty(t, e.model.Requests, "nothing was read")

	big := append([]byte("%PDF-1.4 "), bytes.Repeat([]byte("x"), bills.MaxFileBytes)...)
	assert.Equal(t, http.StatusRequestEntityTooLarge, billUpload(t, e.svc, e.userID, e.session, "big.pdf", big).Code)

	e.reads(t, bills.Fields{IsBill: false})
	rec := billUpload(t, e.svc, e.userID, e.session, "bill.pdf", []byte("%PDF-1.4 a bill"))
	assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"message"`)
}
