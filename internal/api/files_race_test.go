package api_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/api"
	"go-monolith/internal/db"
)

// P77: the same file uploaded twice at once. The other upload's row is inserted in a transaction
// that is still open: the look-up by hash does not see it, the insert waits on the unique index,
// and fails with 23505 when the transaction commits. That is the same file, not a 500.
func TestTheSameFileUploadedTwiceAtOnceIsTheSameFile(t *testing.T) {
	apiService, database, userID := setupAPI(t)
	api.UseTempUploadDir(t)
	ctx := context.Background()
	content := []byte("the same notes, uploaded from two windows at once")
	sum := sha256.Sum256(content)

	tx, err := database.SqlDB.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	other, err := database.Queries.WithTx(tx).CreateIngestedFile(ctx, db.CreateIngestedFileParams{
		UserID: userID, FileName: "notes.txt", FileHash: hex.EncodeToString(sum[:]),
		MimeType: "text/plain", FileSize: int64(len(content)), Status: "pending", LocalPath: "storage/other",
	})
	require.NoError(t, err)

	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("file", "notes.txt")
	require.NoError(t, err)
	_, err = part.Write(content)
	require.NoError(t, err)
	require.NoError(t, form.Close())
	req := withUser(httptest.NewRequest(http.MethodPost, "/v1/files", &body), userID)
	req.Header.Set("Content-Type", form.FormDataContentType())
	rec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		apiService.CreateFileHandler(nil)(rec, req)
	}()

	// The upload's insert waits on the open transaction: then it commits.
	deadline := time.Now().Add(10 * time.Second)
	for {
		var waiting int
		require.NoError(t, database.SqlDB.QueryRowContext(ctx,
			`SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND pid <> pg_backend_pid() AND query ILIKE '%INSERT INTO ingested_files%'`).Scan(&waiting))
		if waiting > 0 {
			break
		}
		require.True(t, time.Now().Before(deadline), "the upload never waited on the other one's row")
		time.Sleep(20 * time.Millisecond)
	}
	require.NoError(t, tx.Commit())
	<-done

	require.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	var got struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
	assert.Equal(t, other.ID.String(), got.ID, "the file the other upload recorded")
}
