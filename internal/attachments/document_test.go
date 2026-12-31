package attachments

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/api"
	"go-monolith/internal/ingest"
)

// fakeReader gives a text, or an error, for any document.
type fakeReader struct {
	text string
	err  error
}

func (f fakeReader) Extract(_ context.Context, _ string, r io.Reader) (string, error) {
	_, _ = io.Copy(io.Discard, r)
	return f.text, f.err
}

// sendDocument posts a document the way the paperclip of Flet does.
func (e *env) sendDocument(t *testing.T, session, name string, content []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	require.NoError(t, form.WriteField("session_id", session))
	part, err := form.CreateFormFile("file", name)
	require.NoError(t, err)
	_, err = part.Write(content)
	require.NoError(t, err)
	require.NoError(t, form.Close())

	mux := http.NewServeMux()
	e.svc.RegisterRoutes(mux)
	req := httptest.NewRequest(http.MethodPost, "/chat/attachments/document", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	req = req.WithContext(context.WithValue(req.Context(), api.ParsedUserIDKey, e.userID))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestADocumentIsAttachedAsItsTextUnderItsName(t *testing.T) {
	e := newEnv(t)
	e.svc.WithDocuments(ingest.NewManager())
	page := "<html><body><h1>Доклад</h1><p>Първият ред на доклада.</p><p>Вторият ред.</p></body></html>"

	rec := e.sendDocument(t, "s1", "доклад.html", []byte(page))
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var added Added
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &added))
	assert.Equal(t, "доклад.html", added.Name, "the document keeps its own name")

	files, err := e.svc.Files(e.ctx, e.userID, "s1")
	require.NoError(t, err)
	require.Len(t, files, 1)
	assert.Contains(t, files[0].Content, "Първият ред на доклада.")
	assert.NotContains(t, files[0].Content, "<p>", "the text, not the markup")
}

// originalsKept keeps the attached documents in memory.
type originalsKept map[uuid.UUID]string

func (k originalsKept) KeepOriginal(_, id uuid.UUID, name string, data []byte) error {
	k[id] = name + "=" + string(data)
	return nil
}

func (k originalsKept) DropOriginal(_, id uuid.UUID) error {
	delete(k, id)
	return nil
}

func TestTheDocumentItselfIsKeptAsLongAsItIsAttached(t *testing.T) {
	e := newEnv(t)
	kept := originalsKept{}
	e.svc.WithDocuments(fakeReader{text: "text"}).WithOriginals(kept)
	require.Equal(t, http.StatusCreated, e.sendDocument(t, "s1", "doc.pdf", []byte("%PDF-1.4")).Code)

	files, err := e.svc.List(e.ctx, e.userID, "s1")
	require.NoError(t, err)
	require.Len(t, files, 1)
	assert.Equal(t, originalsKept{files[0].ID: "doc.pdf=%PDF-1.4"}, kept, "all of it, also what the reader left")

	require.NoError(t, e.svc.Delete(e.ctx, e.userID, files[0].ID))
	assert.Empty(t, kept)
}

func TestADocumentTheReaderRefusesIsAnsweredWithItsReason(t *testing.T) {
	e := newEnv(t)
	for _, c := range []struct {
		err  error
		code int
	}{
		{fmt.Errorf("pdf: %w", ingest.ErrUnsupported), http.StatusUnsupportedMediaType},
		{ingest.ErrNoText, http.StatusUnprocessableEntity},
		{fmt.Errorf("pdf: %w", ingest.ErrPasswordProtected), http.StatusUnprocessableEntity},
		{ingest.ErrInputTooLarge, http.StatusRequestEntityTooLarge},
		{context.DeadlineExceeded, http.StatusGatewayTimeout},
	} {
		e.svc.WithDocuments(fakeReader{err: c.err})
		rec := e.sendDocument(t, "s1", "doc.pdf", []byte("%PDF-1.4"))
		assert.Equal(t, c.code, rec.Code, c.err.Error())
	}
	files, err := e.svc.Files(e.ctx, e.userID, "s1")
	require.NoError(t, err)
	assert.Empty(t, files)
}

// A photo of a mountain was attached as "ИХ" (P176, group 3, 2026-12-23).
func TestAPictureWithNoWordsHasNoText(t *testing.T) {
	e := newEnv(t)
	for text, code := range map[string]int{"ИХ": http.StatusUnprocessableEntity, " ~ | —\n| i .": http.StatusUnprocessableEntity,
		"ИЗХОД": http.StatusCreated, "12,50": http.StatusCreated} {
		e.svc.WithDocuments(fakeReader{text: text})
		assert.Equal(t, code, e.sendDocument(t, "s1", fmt.Sprintf("снимка%d.png", len(text)), []byte("png")).Code, text)
	}
}

func TestADocumentWithTooMuchTextBelongsInTheLibrary(t *testing.T) {
	e := newEnv(t)
	e.svc.WithDocuments(fakeReader{text: strings.Repeat("Ред от дълга книга.\n", MaxFileBytes/20+100)})
	rec := e.sendDocument(t, "s1", "book.pdf", []byte("%PDF-1.4"))
	assert.Equal(t, http.StatusRequestEntityTooLarge, rec.Code)
	assert.Contains(t, rec.Body.String(), "too large to attach")
}

func TestADocumentNeedsASessionAFileAndAReader(t *testing.T) {
	e := newEnv(t)
	rec := e.sendDocument(t, "s1", "doc.pdf", []byte("%PDF-1.4"))
	assert.Equal(t, http.StatusNotImplemented, rec.Code, "a server without a reader says so")

	e.svc.WithDocuments(fakeReader{text: "text"})
	rec = e.sendDocument(t, "", "doc.pdf", []byte("%PDF-1.4"))
	assert.Equal(t, http.StatusBadRequest, rec.Code)

	rec = e.serve(e.userID, http.MethodPost, "/chat/attachments/document", "not a form")
	assert.Equal(t, http.StatusBadRequest, rec.Code)

	rec = e.serve(uuid.Nil, http.MethodPost, "/chat/attachments/document", nil)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
}

func TestTheLimitsAreTheNewOnes(t *testing.T) {
	assert.Equal(t, 1<<20, MaxFileBytes)
	assert.Equal(t, 4<<20, MaxSessionBytes)
	assert.Contains(t, ErrTooLarge.Error(), "1024 KB")
	assert.Contains(t, ErrSessionFull.Error(), "4 MB")
}

// A scan with pages whose OCR failed was attached as if it was whole (the reading of 2026-12-27).
func TestAPartOfADocumentThatWasNotReadIsTold(t *testing.T) {
	e := newEnv(t)
	e.svc.WithDocuments(ingest.NewManager())
	var book bytes.Buffer
	w := zip.NewWriter(&book)
	for name, page := range map[string]string{"one.xhtml": "Първа глава е цяла.", "two.xhtml": "Втора глава е повредена."} {
		f, err := w.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		require.NoError(t, err)
		_, err = io.WriteString(f, "<html><body><p>"+page+"</p></body></html>")
		require.NoError(t, err)
	}
	require.NoError(t, w.Close())
	raw := book.Bytes()
	raw[bytes.Index(raw, []byte("повредена"))] ^= 1 // the checksum of the second chapter is wrong

	rec := e.sendDocument(t, "s1", "книга.epub", raw)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var added Added
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &added))
	assert.Equal(t, "глава „two.xhtml“", added.UnreadParts)

	files, err := e.svc.Files(e.ctx, e.userID, "s1")
	require.NoError(t, err)
	require.Len(t, files, 1)
	assert.True(t, strings.HasPrefix(files[0].Content, "[Бележка: от този документ не се прочетоха: глава „two.xhtml“."), files[0].Content)
	assert.Contains(t, files[0].Content, "Първа глава е цяла.")
}
