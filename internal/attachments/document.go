package attachments

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"

	"go-monolith/internal/api"
	"go-monolith/internal/ingest"
	"go-monolith/metrics"
)

// A document attached with the paperclip (P117, the owner, 2026-12-06): a PDF, a DOCX, an EPUB, a
// picture of text - anything the library can read. The paperclip took only text until then, so a
// PDF was refused before it reached the backend. The backend reads the text out of the document
// the way the library does (ingest.Manager) and attaches that text under the document's own name;
// the document itself is kept only for a while, to be worked on (WithOriginals). A document whose text is over MaxFileBytes belongs in the
// library, and the answer says so.

const (
	// MaxDocumentBytes bounds the document sent: a long book is for the library.
	MaxDocumentBytes = 50 << 20
	// documentTimeout bounds the reading of its text (a scanned PDF is read by OCR).
	documentTimeout = 3 * time.Minute
)

// DocumentReader reads the text of a document (ingest.Manager).
type DocumentReader interface {
	Extract(ctx context.Context, filename string, r io.Reader) (string, error)
}

// OriginalKeeper keeps the document of an attachment (userfiles.Store).
type OriginalKeeper interface {
	KeepOriginal(userID, id uuid.UUID, name string, data []byte) error
	DropOriginal(userID, id uuid.UUID) error
}

// WithOriginals keeps the attached documents, so that their pages can be worked on (P202).
func (s *Service) WithOriginals(k OriginalKeeper) *Service {
	s.originals = k
	return s
}

// ErrDocumentTextTooLarge is a document whose text is over MaxFileBytes.
var ErrDocumentTextTooLarge = errors.New("the text of the document is too large to attach")

// WithDocuments lets the paperclip take documents (POST /chat/attachments/document), read by r.
func (s *Service) WithDocuments(r DocumentReader) *Service {
	s.documents = r
	return s
}

// documentHandler is POST /chat/attachments/document: a multipart form with session_id and file.
func (s *Service) documentHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := r.Context().Value(api.ParsedUserIDKey).(uuid.UUID)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if s.documents == nil {
		http.Error(w, "documents cannot be attached on this server", http.StatusNotImplemented)
		return
	}
	// The form is read part by part, each with a bound of its own (as bills/http.go reads a bill).
	api.SetUploadReadDeadline(w)
	r.Body = http.MaxBytesReader(w, r.Body, MaxDocumentBytes+1<<20)
	tooLarge := fmt.Sprintf("the document is over %d MB", MaxDocumentBytes>>20)
	reader, err := r.MultipartReader()
	if err != nil {
		http.Error(w, "a multipart form with file and session_id is required", http.StatusBadRequest)
		return
	}
	var session, fileName string
	var data []byte
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var over *http.MaxBytesError
			if errors.As(err, &over) {
				http.Error(w, tooLarge, http.StatusRequestEntityTooLarge)
				return
			}
			http.Error(w, "invalid multipart form", http.StatusBadRequest)
			return
		}
		switch part.FormName() {
		case "session_id":
			b, _ := io.ReadAll(io.LimitReader(part, 4*MaxSessionIDRunes+1))
			session = strings.TrimSpace(string(b))
		case "file":
			fileName = part.FileName()
			data, err = io.ReadAll(io.LimitReader(part, MaxDocumentBytes+1))
			if err != nil {
				var over *http.MaxBytesError
				if errors.As(err, &over) {
					http.Error(w, tooLarge, http.StatusRequestEntityTooLarge)
					return
				}
				http.Error(w, "invalid multipart form", http.StatusBadRequest)
				return
			}
		}
		_ = part.Close()
	}
	if data == nil {
		http.Error(w, "the form has no file", http.StatusBadRequest)
		return
	}
	if len(data) > MaxDocumentBytes {
		http.Error(w, tooLarge, http.StatusRequestEntityTooLarge)
		return
	}
	if !validSession(session) {
		http.Error(w, ErrBadSession.Error(), http.StatusBadRequest)
		return
	}
	name, err := CleanName(filepath.Base(fileName))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), documentTimeout)
	defer cancel()
	added, err := s.AddDocument(ctx, userID, session, name, bytes.NewReader(data))
	switch {
	case err == nil:
		status := http.StatusOK
		if added.Created {
			status = http.StatusCreated
		}
		writeJSON(w, status, added)
	case errors.Is(err, ErrDocumentTextTooLarge), errors.Is(err, ErrTooLarge), errors.Is(err, ingest.ErrInputTooLarge),
		errors.Is(err, ingest.ErrTextTooLarge), errors.Is(err, ingest.ErrArchiveTooLarge), errors.Is(err, ingest.ErrPictureTooLarge):
		http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
	case errors.Is(err, ErrTooMany), errors.Is(err, ErrSessionFull):
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
	case errors.Is(err, ingest.ErrUnsupported):
		http.Error(w, "this kind of document cannot be read", http.StatusUnsupportedMediaType)
	case errors.Is(err, ingest.ErrNoText), errors.Is(err, ingest.ErrEmptyFile), errors.Is(err, ErrEmpty):
		http.Error(w, "no text was found in the document", http.StatusUnprocessableEntity)
	case errors.Is(err, ingest.ErrPasswordProtected):
		http.Error(w, "the document is protected by a password", http.StatusUnprocessableEntity)
	case errors.Is(err, ErrBadSession), errors.Is(err, ErrBadName), errors.Is(err, ErrBinary):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case errors.Is(err, context.DeadlineExceeded):
		http.Error(w, "reading the document took too long", http.StatusGatewayTimeout)
	default:
		slog.ErrorContext(r.Context(), "failed to attach a document", "err", err)
		http.Error(w, "the text of the document could not be read", http.StatusUnprocessableEntity)
	}
}

// unreadNote is the first line of the text of a document a part of which could not be read, with what is missing:
// the model reads the document in later turns too, and must not take the part for the whole.
const unreadNote = "[Бележка: от този документ не се прочетоха: %s. Текстът им липсва тук.]\n\n"

// AddDocument reads the text of a document and attaches it under the document's name. What of it could not be
// read is told in the answer and in the text itself (until 2026-12-31 only the log knew).
func (s *Service) AddDocument(ctx context.Context, userID uuid.UUID, sessionID, name string, r io.Reader) (Added, error) {
	var original bytes.Buffer
	if s.originals != nil {
		r = io.TeeReader(r, &original)
	}
	var unread ingest.Unread
	text, err := s.documents.Extract(ingest.WithUnread(ctx, &unread), name, r)
	if err != nil {
		metrics.ChatAttachments.WithLabelValues("document_failed").Inc()
		return Added{}, err
	}
	if !hasWord(text) {
		// A photo of a mountain was attached as "ИХ", read out of its edges (P176, 2026-12-23).
		metrics.ChatAttachments.WithLabelValues("document_failed").Inc()
		return Added{}, ingest.ErrNoText
	}
	left := unread.Text()
	if left != "" {
		text = fmt.Sprintf(unreadNote, left) + text
	}
	if len(text) > MaxFileBytes {
		metrics.ChatAttachments.WithLabelValues("rejected").Inc()
		return Added{}, fmt.Errorf("%w: %d KB of text, the limit is %d KB", ErrDocumentTextTooLarge, len(text)>>10, MaxFileBytes>>10)
	}
	added, err := s.Add(ctx, userID, sessionID, name, text)
	if err == nil {
		if s.originals != nil {
			s.keepOriginal(ctx, userID, added.Info, r, &original)
		}
		added.UnreadParts = left
		slog.InfoContext(ctx, "a document was attached as its text", "bytes", added.Bytes, "lines", added.Lines, "all_read", left == "")
	}
	return added, err
}

// keepOriginal keeps an attached document of which original has what was read, and r the rest. Its text is attached
// already, so a failure is only logged.
func (s *Service) keepOriginal(ctx context.Context, userID uuid.UUID, a Info, r io.Reader, original *bytes.Buffer) {
	_, err := io.Copy(io.Discard, r)
	if err == nil {
		err = s.originals.KeepOriginal(userID, a.ID, a.Name, original.Bytes())
	}
	if err != nil {
		slog.WarnContext(ctx, "an attached document could not be kept; only its text is there", "attachment_id", a.ID, "err", err)
	}
}

// minDocumentLetters: a text with fewer letters and digits is what the OCR made of a picture with none.
const minDocumentLetters = 4

func hasWord(text string) bool {
	n := 0
	for _, r := range text {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if n++; n == minDocumentLetters {
				return true
			}
		}
	}
	return false
}
