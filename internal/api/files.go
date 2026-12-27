package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"go-monolith/internal/config"
	"go-monolith/internal/db"
	"go-monolith/internal/jobs"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
)

// FilePrefixes lists the path prefixes the file endpoints are registered under.
// The documented API lives under /v1/files, while the chat UI calls /files next
// to /messages and /memories. Serving both keeps existing clients working and
// prevents the UI from hitting a 404 when it lists files.
var FilePrefixes = []string{"/v1/files", "/files"}

// categoryPathSuffix addresses the category sub-resource of a file.
const categoryPathSuffix = "/category"

var (
	// errInvalidFilePath marks a path that is not /[v1/]files/{id}[/category].
	errInvalidFilePath = errors.New("invalid file path")
	// errInvalidFileID marks a path whose id segment is not a UUID.
	errInvalidFileID = errors.New("invalid file id")
)

// RegisterFileRoutes wires the file collection and item endpoints onto mux
// under every prefix in FilePrefixes.
func (a *API) RegisterFileRoutes(mux *http.ServeMux, riverClient *river.Client[pgx.Tx]) {
	collection := func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			a.CreateFileHandler(riverClient)(w, r)
		case http.MethodGet:
			a.GetFilesHandler(w, r)
		default:
			slog.WarnContext(r.Context(), "method not allowed", slog.String("method", r.Method), slog.String("path", r.URL.Path))
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		}
	}

	item := func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, categoryPathSuffix) {
			a.FileCategoryHandler(w, r)
			return
		}
		a.FileByIDHandler(w, r)
	}

	for _, prefix := range FilePrefixes {
		mux.HandleFunc(prefix, collection)
		mux.HandleFunc(prefix+"/", item)
	}
}

// parseFilePath extracts the file id from a files path and reports whether the
// path addresses the category sub-resource. Both the /v1/files/{id} and the
// /files/{id} forms are accepted.
func parseFilePath(path string) (uuid.UUID, bool, error) {
	var rest string
	found := false
	for _, prefix := range FilePrefixes {
		if trimmed, ok := strings.CutPrefix(path, prefix+"/"); ok {
			rest, found = trimmed, true
			break
		}
	}
	if !found {
		return uuid.Nil, false, errInvalidFilePath
	}

	rest, category := strings.CutSuffix(rest, categoryPathSuffix)
	if rest == "" || strings.Contains(rest, "/") {
		return uuid.Nil, false, errInvalidFilePath
	}

	fileID, err := uuid.Parse(rest)
	if err != nil {
		return uuid.Nil, false, errInvalidFileID
	}
	return fileID, category, nil
}

// parseFileRequest resolves the file id addressed by r and answers the request
// with 400 when the path is not a valid files path. The boolean result is false
// once a response has been written.
func parseFileRequest(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool, bool) {
	fileID, category, err := parseFilePath(r.URL.Path)
	if err != nil {
		msg := "invalid path"
		if errors.Is(err, errInvalidFileID) {
			msg = "invalid file id"
		}
		slog.WarnContext(r.Context(), msg, slog.String("path", r.URL.Path))
		http.Error(w, msg, http.StatusBadRequest)
		return uuid.Nil, false, false
	}
	return fileID, category, true
}

// fileChunkCount returns how many embedded chunks belong to the file. Counting
// is best effort: a failure must not hide the file metadata the client asked
// for, but it is logged because a silent zero looks like "not embedded".
func (a *API) fileChunkCount(ctx context.Context, fileID, userID uuid.UUID) int64 {
	count, err := a.db.Queries.GetIngestedFileChunkCount(ctx, db.GetIngestedFileChunkCountParams{
		FileID: fileID,
		UserID: userID,
	})
	if err != nil {
		slog.ErrorContext(ctx, "failed to count file chunks",
			slog.Any("error", err),
			slog.String("file_id", fileID.String()))
		return 0
	}
	return count
}

// CreateFileHandler takes an uploaded file, keeps it on disk and queues it for ingest; the same content twice
// is a 409 (POST /v1/files).
func (a *API) CreateFileHandler(riverClient *river.Client[pgx.Tx]) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			slog.WarnContext(r.Context(), "method not allowed", slog.String("method", r.Method), slog.String("path", r.URL.Path))
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		userID, ok := r.Context().Value(ParsedUserIDKey).(uuid.UUID)
		if !ok {
			slog.WarnContext(r.Context(), "unauthorized access attempt", slog.String("path", r.URL.Path))
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		// The file is streamed straight into uploadDir while it is hashed, so the
		// request body never has to fit in memory.
		upload, err := a.spoolUpload(w, r, a.uploadLimitBytes())
		if err != nil {
			var clientErr *clientError
			if errors.As(err, &clientErr) {
				if clientErr.status >= http.StatusInternalServerError {
					slog.ErrorContext(r.Context(), "failed to accept upload", slog.Any("error", err), slog.String("path", r.URL.Path))
				} else {
					slog.WarnContext(r.Context(), "rejected upload", slog.String("reason", clientErr.msg), slog.String("path", r.URL.Path))
				}
				http.Error(w, clientErr.msg, clientErr.status)
				return
			}
			writeInternalError(w, r, "failed to accept upload", err)
			return
		}

		// Every failure path below has to leave neither a row nor a file behind.
		committed := false
		defer func() {
			if !committed {
				upload.discard()
			}
		}()

		ingestedFile, existing, err := a.registerUpload(r.Context(), riverClient, userID, upload)
		var failed *registerError
		if errors.As(err, &failed) {
			writeInternalError(w, r, failed.msg, failed.err)
			return
		}
		if existing {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict) // 409
			_ = json.NewEncoder(w).Encode(toIngestedFileDTO(ingestedFile, a.fileChunkCount(r.Context(), ingestedFile.ID, userID)))
			return
		}

		committed = true
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(toIngestedFileDTO(ingestedFile, 0))
	}
}

// registerError is a failure of registerUpload, with the text the server logs for it.
type registerError struct {
	msg string
	err error
}

func (e *registerError) Error() string { return e.msg + ": " + e.err.Error() }
func (e *registerError) Unwrap() error { return e.err }

// fileLookupFailed answers a file that could not be read by its id: 404 when there is none, 500
// when the database failed (the code review of 2026-11-27: every failure was a 404).
func fileLookupFailed(w http.ResponseWriter, r *http.Request, fileID uuid.UUID, err error) {
	if errors.Is(err, sql.ErrNoRows) {
		slog.WarnContext(r.Context(), "file not found", slog.String("id", fileID.String()), slog.String("path", r.URL.Path))
		http.Error(w, "file not found", http.StatusNotFound)
		return
	}
	slog.ErrorContext(r.Context(), "failed to read a file by its id", slog.String("id", fileID.String()), slog.Any("error", err))
	http.Error(w, "failed to read the file", http.StatusInternalServerError)
}

// registerUpload records a spooled upload as a file of the user and queues its ingest, or
// returns the file the user already has with the same content (existing is true, and
// nothing is recorded: the caller removes the spooled copy). It is the part of an upload
// that the file endpoint and the library tool of the chat have in common.
//
// riverClient may be nil (tests): the row is made and no job is queued. The row and its job are one
// transaction, so a failure leaves neither: a server stopped between the two left a file that waited for
// ever (until 2026-12-27).
func (a *API) registerUpload(ctx context.Context, riverClient *river.Client[pgx.Tx], userID uuid.UUID, upload *spooledUpload) (file db.IngestedFile, existing bool, err error) {
	existingFile, err := a.db.Queries.GetIngestedFileByHash(ctx, db.GetIngestedFileByHashParams{
		UserID:   userID,
		FileHash: upload.hash,
	})
	switch {
	case err == nil:
		return existingFile, true, nil
	case !errors.Is(err, sql.ErrNoRows):
		return db.IngestedFile{}, false, &registerError{msg: "failed to check existing file by hash", err: err}
	}

	ingestedFile, err := a.createFileWithJob(ctx, riverClient, db.CreateIngestedFileParams{
		UserID:    userID,
		FileName:  upload.fileName,
		FileHash:  upload.hash,
		MimeType:  upload.mimeType,
		FileSize:  upload.size,
		Status:    "pending",
		LocalPath: upload.path,
	})
	if db.IsUniqueViolation(err) {
		// The same file uploaded twice at once (P77): the other upload recorded it between the
		// look-up above and this insert. It is the same file, as for an upload after it.
		existingFile, getErr := a.db.Queries.GetIngestedFileByHash(ctx, db.GetIngestedFileByHashParams{
			UserID:   userID,
			FileHash: upload.hash,
		})
		if getErr != nil {
			return db.IngestedFile{}, false, &registerError{msg: "failed to read the file another upload recorded", err: getErr}
		}
		return existingFile, true, nil
	}
	if err != nil {
		return db.IngestedFile{}, false, &registerError{msg: "failed to record file and its job in database", err: err}
	}
	return ingestedFile, false, nil
}

// createFileWithJob records a file and queues its ingest, both or neither.
func (a *API) createFileWithJob(ctx context.Context, riverClient *river.Client[pgx.Tx], file db.CreateIngestedFileParams) (db.IngestedFile, error) {
	tx, err := a.db.Pool.Begin(ctx)
	if err != nil {
		return db.IngestedFile{}, fmt.Errorf("begin: %w", err)
	}
	// After a commit it does nothing; the request may be over by now, and the connection has to be clean.
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	row, err := db.CreateIngestedFileTx(ctx, tx, file)
	if err != nil {
		return db.IngestedFile{}, fmt.Errorf("record the file: %w", err)
	}
	if riverClient != nil {
		if _, err := riverClient.InsertTx(ctx, tx, jobs.IngestFileArgs{FileID: row.ID}, jobs.IngestInsertOpts()); err != nil {
			return db.IngestedFile{}, fmt.Errorf("queue the ingest: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return db.IngestedFile{}, fmt.Errorf("commit: %w", err)
	}
	return row, nil
}

// GetFilesHandler lists the files of the user's library (GET /v1/files).
func (a *API) GetFilesHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		slog.WarnContext(r.Context(), "method not allowed", slog.String("method", r.Method), slog.String("path", r.URL.Path))
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	userID, ok := r.Context().Value(ParsedUserIDKey).(uuid.UUID)
	if !ok {
		slog.WarnContext(r.Context(), "unauthorized access attempt", slog.String("path", r.URL.Path))
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	filesDB, err := a.db.Queries.GetIngestedFiles(r.Context(), userID)
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to get files", slog.Any("error", err))
		http.Error(w, "failed to get files", http.StatusInternalServerError)
		return
	}

	// Chunk counts are fetched in one aggregate query instead of one query per
	// file, so a large library stays a constant number of round trips.
	chunkCounts, err := a.db.Queries.GetUserChunkCountsByFile(r.Context(), userID)
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to get file chunk counts", slog.Any("error", err))
		http.Error(w, "failed to get files", http.StatusInternalServerError)
		return
	}

	countsByFile := make(map[uuid.UUID]int64, len(chunkCounts))
	for _, row := range chunkCounts {
		countsByFile[row.FileID] = row.ChunkCount
	}

	dtos := make([]IngestedFileDTO, 0, len(filesDB))
	for _, f := range filesDB {
		dtos = append(dtos, toIngestedFileDTO(f, countsByFile[f.ID]))
	}

	slog.Info("listed files",
		slog.String("user_id", userID.String()),
		slog.Int("count", len(dtos)))

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(dtos)
}

// FileByIDHandler gives or deletes one file; the file of another user is a 404 (GET, DELETE /v1/files/{id}).
func (a *API) FileByIDHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := r.Context().Value(ParsedUserIDKey).(uuid.UUID)
	if !ok {
		slog.WarnContext(r.Context(), "unauthorized access attempt", slog.String("path", r.URL.Path))
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	fileID, category, ok := parseFileRequest(w, r)
	if !ok {
		return
	}
	if category {
		// The category sub-resource is routed to its own handler.
		slog.WarnContext(r.Context(), "invalid path", slog.String("path", r.URL.Path))
		http.Error(w, "invalid path", http.StatusBadRequest)
		return
	}

	file, err := a.db.Queries.GetIngestedFileByID(r.Context(), fileID)
	if err != nil {
		fileLookupFailed(w, r, fileID, err)
		return
	}

	// Another user's file is answered exactly like a missing one: a 403 would tell
	// which ids exist.
	if file.UserID != userID {
		slog.WarnContext(r.Context(), "access to another user's file", slog.String("id", fileID.String()), slog.String("path", r.URL.Path))
		http.Error(w, "file not found", http.StatusNotFound)
		return
	}

	// A deleted row is kept as a record, but it is gone as far as clients are
	// concerned.
	if file.DeletedAt.Valid {
		slog.WarnContext(r.Context(), "access to soft deleted file", slog.String("id", fileID.String()), slog.String("path", r.URL.Path))
		http.Error(w, "file not found", http.StatusNotFound)
		return
	}

	switch r.Method {
	case http.MethodGet:
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(toIngestedFileDTO(file, a.fileChunkCount(r.Context(), file.ID, userID)))

	case http.MethodDelete:
		// The row stays as a record; the chunks and the original upload go (see
		// db.DeleteFile for why they are no longer kept).
		chunks, err := a.db.DeleteFile(r.Context(), userID, fileID)
		if err != nil {
			slog.ErrorContext(r.Context(), "failed to delete file from db", slog.Any("error", err))
			http.Error(w, "failed to delete file from db", http.StatusInternalServerError)
			return
		}
		removeOriginal(r.Context(), file.LocalPath)

		slog.Info("deleted ingested file",
			slog.String("file_id", fileID.String()),
			slog.Int64("chunks", chunks),
			slog.String("local_path", file.LocalPath))

		w.WriteHeader(http.StatusNoContent)
	default:
		slog.WarnContext(r.Context(), "method not allowed", slog.String("method", r.Method), slog.String("path", r.URL.Path))
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// FileCategoryHandler sets the category of a file by hand (PATCH /v1/files/{id}/category).
func (a *API) FileCategoryHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPatch {
		slog.WarnContext(r.Context(), "method not allowed", slog.String("method", r.Method), slog.String("path", r.URL.Path))
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	userID, ok := r.Context().Value(ParsedUserIDKey).(uuid.UUID)
	if !ok {
		slog.WarnContext(r.Context(), "unauthorized access attempt", slog.String("path", r.URL.Path))
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	fileID, category, ok := parseFileRequest(w, r)
	if !ok {
		return
	}
	if !category {
		slog.WarnContext(r.Context(), "invalid path", slog.String("path", r.URL.Path))
		http.Error(w, "invalid path", http.StatusBadRequest)
		return
	}

	var req struct {
		Category string `json:"category"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if !config.IsFileCategory(req.Category) {
		http.Error(w, "category must be one of: "+strings.Join(config.FileCategories, ", "), http.StatusBadRequest)
		return
	}

	// First verify the file exists and belongs to the user
	file, err := a.db.Queries.GetIngestedFileByID(r.Context(), fileID)
	if err != nil {
		fileLookupFailed(w, r, fileID, err)
		return
	}

	if file.UserID != userID {
		slog.WarnContext(r.Context(), "access to another user's file", slog.String("id", fileID.String()), slog.String("path", r.URL.Path))
		http.Error(w, "file not found", http.StatusNotFound)
		return
	}
	if file.DeletedAt.Valid {
		slog.WarnContext(r.Context(), "category of a soft deleted file", slog.String("id", fileID.String()), slog.String("path", r.URL.Path))
		http.Error(w, "file not found", http.StatusNotFound)
		return
	}

	err = a.db.Queries.UpdateIngestedFileCategory(r.Context(), db.UpdateIngestedFileCategoryParams{
		ID:       fileID,
		Category: req.Category,
		UserID:   userID,
	})
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to update file category", slog.Any("error", err))
		http.Error(w, "failed to update file category", http.StatusInternalServerError)
		return
	}

	// Fetch updated file to return
	updatedFile, err := a.db.Queries.GetIngestedFileByID(r.Context(), fileID)
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to fetch updated file", slog.Any("error", err))
		http.Error(w, "failed to fetch updated file", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(toIngestedFileDTO(updatedFile, a.fileChunkCount(r.Context(), updatedFile.ID, userID)))
}
