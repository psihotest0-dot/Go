package userfiles

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"go-monolith/internal/api"
)

// The two stores of the owner (2026-11-23): the folder of Lili's files, which he reads, changes
// and deletes, and the library, where what was added is not touched again. A file of the folder
// he likes goes into the library with one button:
//
//	POST /workspace/files/{name}/library   the text of the file becomes a document of the library
//
// It is the road of a document the server fetched itself (api.LibraryAdder: stored, refused when
// the library has the same text, queued for the ingest). The file stays in the folder. A file changed
// since and added again is a second document with the day in its name: two with one name and two texts
// got "в твоите записи има два варианта" (P190, 2026-12-23). "Запази го в библиотеката" in the chat
// goes the same way (codeanswers/library_save.go).

// LibraryAdder puts a document into the library of a user (api.LibraryAdder).
type LibraryAdder interface {
	AddVersion(ctx context.Context, userID uuid.UUID, name string, src io.Reader) (api.AddedFile, error)
}

// ErrNoLibrary: the files cannot reach the library.
var ErrNoLibrary = errors.New("the library cannot be reached from the files")

// HasLibrary tells whether files can go into the library.
func (s *Store) HasLibrary() bool { return s.library != nil }

// ToLibrary puts the text of a file of the folder into the library.
func (s *Store) ToLibrary(ctx context.Context, userID uuid.UUID, name string) (api.AddedFile, error) {
	text, _, err := s.Text(userID, name)
	if err != nil {
		return api.AddedFile{}, err
	}
	return s.TextToLibrary(ctx, userID, name, text)
}

// TextToLibrary puts a text that is in no file of the folder into the library under a name.
func (s *Store) TextToLibrary(ctx context.Context, userID uuid.UUID, name, text string) (api.AddedFile, error) {
	if s.library == nil {
		return api.AddedFile{}, ErrNoLibrary
	}
	added, err := s.library.AddVersion(ctx, userID, name, strings.NewReader(text))
	if err != nil {
		return api.AddedFile{}, fmt.Errorf("%w: %w", errLibrary, err)
	}
	slog.InfoContext(ctx, "a file of the folder went into the library", "file_id", added.ID, "duplicate", added.Duplicate, "second_version", added.Earlier != "", "bytes", added.Size)
	return added, nil
}

// errLibrary marks a failure of the library, not of the folder.
var errLibrary = errors.New("the library did not take the file")

// WithLibrary lets the files of the folder be added to the library. Call it before RegisterRoutes;
// without it the route answers that the library is not there.
func (s *Store) WithLibrary(a LibraryAdder) *Store {
	s.library = a
	return s
}

// libraryResponse is the document of the library a file became.
type libraryResponse struct {
	FileID    uuid.UUID `json:"file_id"`
	FileName  string    `json:"file_name"`
	Duplicate bool      `json:"duplicate"`
	Size      int64     `json:"size"`
	// Earlier is the name of the document of the library this one is a newer text of, "" for none.
	Earlier string `json:"earlier,omitempty"`
}

// libraryHandler puts a file of the folder into the library; one whose text is there already is a 200 instead
// of a 201.
func (s *Store) libraryHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := requestUser(w, r)
	if !ok {
		return
	}
	if s.library == nil {
		http.Error(w, ErrNoLibrary.Error(), http.StatusServiceUnavailable)
		return
	}
	added, err := s.ToLibrary(r.Context(), userID, r.PathValue("name"))
	switch {
	case err == nil:
	case !errors.Is(err, errLibrary):
		fail(w, r, "read a file for the library", err)
		return
	case errors.Is(err, api.ErrAddTooLarge):
		http.Error(w, "the file is larger than what the library takes", http.StatusRequestEntityTooLarge)
		return
	case errors.Is(err, api.ErrAddEmpty):
		http.Error(w, "the file is empty", http.StatusBadRequest)
		return
	default:
		slog.ErrorContext(r.Context(), "failed to add a file of the folder to the library", "err", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	status := http.StatusCreated
	if added.Duplicate {
		status = http.StatusOK
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(libraryResponse{FileID: added.ID, FileName: added.Name, Duplicate: added.Duplicate, Size: added.Size, Earlier: added.Earlier})
}
