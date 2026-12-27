package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"

	"go-monolith/internal/config"
	"go-monolith/internal/db"
	"go-monolith/internal/ingest"
	"go-monolith/internal/llm"
	"go-monolith/internal/textutil"

	"github.com/google/uuid"
	pgvector "github.com/pgvector/pgvector-go"
)

// maxSnippetRunes caps the source snippet returned with a message.
const maxSnippetRunes = 600

// API serves the messages, the memories and the files.
type API struct {
	db       *db.Database
	embedder llm.Embedder
	// uploadLimit is the upload size cap in bytes; zero means maxUploadBytes.
	uploadLimit int64
	// notedLines gives the lines "📅 Запомних …" of the events noted from the person's messages
	// (P154, future.Store.NotedLines); nil while the memory of the future is off.
	notedLines NotedLinesFunc
}

// NotedLinesFunc gives, by the id of a message of the person, the line "📅 Запомних …" of the
// event noted from it.
type NotedLinesFunc func(ctx context.Context, userID uuid.UUID, messageIDs []uuid.UUID) (map[uuid.UUID]string, error)

// WithNotedLines lets the history show again the line "📅 Запомних …" under the answer to a
// message that told an event of the future (P154).
func (a *API) WithNotedLines(f NotedLinesFunc) *API {
	a.notedLines = f
	return a
}

func New(db *db.Database, embedder llm.Embedder) *API {
	return &API{db: db, embedder: embedder}
}

// WithUploadLimit sets the largest accepted upload in bytes (MAX_UPLOAD_MB).
func (a *API) WithUploadLimit(n int64) *API {
	a.uploadLimit = n
	return a
}

func (a *API) uploadLimitBytes() int64 {
	if a.uploadLimit > 0 {
		return a.uploadLimit
	}
	return maxUploadBytes
}

func (a *API) HealthzHandler(w http.ResponseWriter, r *http.Request) {
	if err := a.db.Pool.Ping(r.Context()); err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("Service Unavailable"))
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("OK"))
}

func (a *API) MetricsHandler(w http.ResponseWriter, r *http.Request) {
	promhttp.Handler().ServeHTTP(w, r)
}

// CreateMessageHandler stores one message of a conversation, without an answer (POST /messages).
func (a *API) CreateMessageHandler(w http.ResponseWriter, r *http.Request) {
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

	var req struct {
		SessionID string `json:"session_id"`
		Role      string `json:"role"`
		Content   string `json:"content"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}

	if err := validateMessageInput(req.SessionID, req.Role, req.Content); err != nil {
		slog.WarnContext(r.Context(), "invalid message payload", slog.Any("error", err), slog.String("path", r.URL.Path))
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	msg, err := a.db.Queries.CreateMessage(r.Context(), db.CreateMessageParams{
		UserID:    userID,
		SessionID: req.SessionID,
		Role:      req.Role,
		Content:   req.Content,
	})
	if err != nil {
		writeInternalError(w, r, "failed to create message", err)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(toMessageDTO(msg))
}

const (
	// defaultMessagesLimit is used when the client asks for no specific page
	// size. GetMessagesBySession always requires a LIMIT, so leaving it at the
	// zero value would silently return an empty page for every session.
	defaultMessagesLimit = 50
	// maxMessagesLimit caps the page size so a single request cannot pull the
	// complete history of a large session out of the database.
	maxMessagesLimit = 200
)

// parseMessagesLimit resolves the "limit" query parameter into a usable page
// size, falling back to defaultMessagesLimit when it is absent.
func parseMessagesLimit(raw string) (int32, error) {
	if raw == "" {
		return defaultMessagesLimit, nil
	}

	limit, err := strconv.Atoi(raw)
	if err != nil || limit <= 0 {
		return 0, errors.New("limit must be a positive integer")
	}
	if limit > maxMessagesLimit {
		limit = maxMessagesLimit
	}
	return int32(limit), nil //nolint:gosec // G109: 1..maxMessagesLimit, checked above
}

// GetMessagesHandler gives a page of messages, oldest first, with their sources and ratings (GET /messages):
// of one conversation, older than "before", or the newest of all when no conversation is named.
func (a *API) GetMessagesHandler(w http.ResponseWriter, r *http.Request) {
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

	sessionID := r.URL.Query().Get("session_id")

	limit, err := parseMessagesLimit(r.URL.Query().Get("limit"))
	if err != nil {
		slog.WarnContext(r.Context(), "invalid limit parameter", slog.Any("error", err), slog.String("path", r.URL.Path))
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// "before" is the id of the oldest message the client shows: the page is the messages
	// older than it, so a long conversation can be read backwards page by page.
	var beforeID uuid.UUID
	beforeRaw := r.URL.Query().Get("before")
	if beforeRaw != "" {
		if sessionID == "" {
			http.Error(w, "before needs a session_id", http.StatusBadRequest)
			return
		}
		beforeID, err = uuid.Parse(beforeRaw)
		if err != nil {
			http.Error(w, "before must be the id of a message", http.StatusBadRequest)
			return
		}
	}

	// A session id is optional because a client that starts a fresh session on
	// every load has no way of naming the conversation it wants to restore,
	// and refusing the request left users with what looked like lost history
	// even though the rows were still there. Without an id the most recent
	// messages the user owns are returned; each one still carries its
	// session_id, so conversations remain distinguishable.
	var msgs []db.Message
	switch {
	case sessionID == "":
		msgs, err = a.db.Queries.GetRecentMessagesByUser(r.Context(), db.GetRecentMessagesByUserParams{
			UserID: userID,
			Limit:  limit,
		})
	case beforeRaw != "":
		// A message of another person or another conversation is not found, the same as one
		// that does not exist: nothing tells whether it is somebody else's.
		var at time.Time
		at, err = a.db.Queries.GetMessageCursor(r.Context(), db.GetMessageCursorParams{
			ID: beforeID, UserID: userID, SessionID: sessionID,
		})
		if errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "message not found", http.StatusNotFound)
			return
		}
		if err == nil {
			msgs, err = a.db.Queries.GetMessagesBySessionBefore(r.Context(), db.GetMessagesBySessionBeforeParams{
				UserID:    userID,
				SessionID: sessionID,
				BeforeAt:  at,
				BeforeID:  beforeID,
				RowLimit:  limit,
			})
		}
	default:
		msgs, err = a.db.Queries.GetMessagesBySession(r.Context(), db.GetMessagesBySessionParams{
			UserID:    userID,
			SessionID: sessionID,
			Limit:     limit,
		})
	}
	if err != nil {
		writeInternalError(w, r, "failed to get messages", err)
		return
	}

	// Both queries return newest first because that is what a LIMIT page needs.
	// A transcript is rendered oldest first, so reverse before building the
	// response instead of relying on every client to sort it back.
	slices.Reverse(msgs)

	// Fetch all necessary chunks for sources
	var allChunkIDs []uuid.UUID
	for _, m := range msgs {
		if m.SourceChunkIds.Valid {
			var dbChunks []DBChunkInfo
			if err := json.Unmarshal(m.SourceChunkIds.RawMessage, &dbChunks); err == nil {
				for _, c := range dbChunks {
					allChunkIDs = append(allChunkIDs, c.ChunkID)
				}
			}
		}
	}

	chunksMap := make(map[uuid.UUID]db.GetDocumentChunksWithFileRow)
	if len(allChunkIDs) > 0 {
		chunks, chunkErr := a.db.Queries.GetDocumentChunksWithFile(r.Context(), db.GetDocumentChunksWithFileParams{
			ChunkIds: allChunkIDs,
			UserID:   userID,
		})
		if chunkErr == nil {
			for _, chunk := range chunks {
				chunksMap[chunk.ID] = chunk
			}
		} else {
			slog.ErrorContext(r.Context(), "failed to get document chunks with file", slog.Any("error", chunkErr))
		}
	}

	// The 👍/👎 of the answers (P167). Without them the page is still right, only unrated.
	var answerIDs []uuid.UUID
	for _, m := range msgs {
		if m.Role == "assistant" {
			answerIDs = append(answerIDs, m.ID)
		}
	}
	ratings, ratingErr := a.db.AnswerRatings(r.Context(), userID, answerIDs)
	if ratingErr != nil {
		slog.ErrorContext(r.Context(), "failed to read the ratings of the answers", slog.Any("error", ratingErr))
	}

	noted := a.notedOfAnswers(r.Context(), userID, msgs)

	dtos := make([]MessageDTO, 0, len(msgs))
	for _, m := range msgs {
		dto := toMessageDTO(m)
		dto.Rating = ratings[m.ID]
		dto.Noted = noted[m.ID]
		if m.SourceChunkIds.Valid {
			var dbChunks []DBChunkInfo
			if err := json.Unmarshal(m.SourceChunkIds.RawMessage, &dbChunks); err == nil {
				sources := []SourceInfo{}
				for _, c := range dbChunks {
					if chunk, ok := chunksMap[c.ChunkID]; ok {
						snippet := chunk.Text
						sourceType := "text"
						if chunk.ChunkType == "concept_summary" {
							sourceType = "concept"
						} else if strings.Contains(snippet, OCRMarker) {
							sourceType = "ocr"
							snippet = strings.ReplaceAll(snippet, OCRMarker, "")
						}
						snippet = textutil.Cut(strings.TrimSpace(snippet), maxSnippetRunes, "...")

						score, scoreType := historicSourceScore(c, sourceType)

						sources = append(sources, SourceInfo{
							ChunkID:        chunk.ID,
							FileName:       chunk.FileName,
							ContentSnippet: snippet,
							Score:          score,
							ScoreType:      scoreType,
							SourceType:     sourceType,
						}.At(ingest.PlaceOf(chunk.Metadata)))
					}
				}
				dto.Sources = sources
			}
		}
		dtos = append(dtos, dto)
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(dtos)
}

// notedOfAnswers gives the line "📅 Запомних …" to the answer that follows a message of the person
// which told an event kept (P154), by the id of the answer, as the stream showed it under that
// answer. msgs are oldest first. Without the events the page is still right, only without the
// lines.
func (a *API) notedOfAnswers(ctx context.Context, userID uuid.UUID, msgs []db.Message) map[uuid.UUID]string {
	out := map[uuid.UUID]string{}
	if a.notedLines == nil {
		return out
	}
	var asked []uuid.UUID
	for _, m := range msgs {
		if m.Role == "user" {
			asked = append(asked, m.ID)
		}
	}
	lines, err := a.notedLines(ctx, userID, asked)
	if err != nil {
		slog.ErrorContext(ctx, "failed to read the events noted from the messages", slog.Any("error", err))
		return out
	}
	line := ""
	for _, m := range msgs {
		switch m.Role {
		case "user":
			line = lines[m.ID]
		case "assistant":
			if line != "" {
				out[m.ID] = line
				line = ""
			}
		}
	}
	return out
}

// CreateMemoryHandler stores a memory with its vector; one that holds a secret is refused (POST /memories).
func (a *API) CreateMemoryHandler(w http.ResponseWriter, r *http.Request) {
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

	var req struct {
		Content         string          `json:"content"`
		Status          string          `json:"status"`
		SourceMessageID uuid.NullUUID   `json:"source_message_id"`
		Importance      int32           `json:"importance"`
		Metadata        json.RawMessage `json:"metadata"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}

	if req.Status == "" {
		req.Status = "candidate"
	}

	if err := validateMemoryInput(req.Content, req.Status, req.Importance); err != nil {
		slog.WarnContext(r.Context(), "invalid memory payload", slog.Any("error", err), slog.String("path", r.URL.Path))
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	metadata, err := memoryMetadata(req.Metadata)
	if err != nil {
		slog.WarnContext(r.Context(), "invalid memory payload", slog.Any("error", err), slog.String("path", r.URL.Path))
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if err := db.CheckMemorySecret(r.Context(), "api", req.Content); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest) // the message names the kind, never the value
		return
	}

	contentHash := db.GenerateHash(req.Content)
	existingMem, err := a.db.Queries.GetMemoryByHash(r.Context(), db.GetMemoryByHashParams{
		UserID:      userID,
		ContentHash: contentHash,
	})
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		writeInternalError(w, r, "failed to get memory by hash", err)
		return
	}
	if err == nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict) // 409 Conflict
		_ = json.NewEncoder(w).Encode(toMemoryDTO(existingMem))
		return
	}

	var newEmbedding pgvector.Vector
	var newEmbeddingModel string

	if strings.TrimSpace(req.Content) != "" {
		vectors, embedErr := a.embedder.EmbedTexts(r.Context(), []string{req.Content}, false)
		if embedErr != nil {
			writeInternalError(w, r, "failed to generate embedding", embedErr)
			return
		}
		if len(vectors) == 0 {
			slog.ErrorContext(r.Context(), "embedder returned no vectors")
			http.Error(w, "failed to generate valid embedding", http.StatusInternalServerError)
			return
		}
		if len(vectors[0]) != config.VectorDimension {
			slog.ErrorContext(r.Context(), "embedder returned vector with invalid dimension", slog.Int("dim", len(vectors[0])))
			http.Error(w, "failed to generate valid embedding", http.StatusInternalServerError)
			return
		}
		newEmbedding = pgvector.NewVector(vectors[0])
		newEmbeddingModel = config.DefaultEmbedModel
	}

	mem, err := a.db.CreateMemoryWithCheck(r.Context(), db.CreateMemoryParams{
		UserID:          userID,
		Content:         req.Content,
		Status:          req.Status,
		SourceMessageID: req.SourceMessageID,
		Importance:      req.Importance,
		Metadata:        db.WithoutMemoryThemes(metadata), // only the theme job writes them
		Embedding:       newEmbedding,
		EmbeddingModel:  newEmbeddingModel,
	})

	if errors.Is(err, db.ErrMemoryExists) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict) // 409 Conflict
		_ = json.NewEncoder(w).Encode(toMemoryDTO(mem))
		return
	} else if err != nil {
		writeInternalError(w, r, "failed to create memory", err)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(toMemoryDTO(mem))
}

// GetMemoriesHandler lists the memories of the user, of one status when it is given (GET /memories).
func (a *API) GetMemoriesHandler(w http.ResponseWriter, r *http.Request) {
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

	statusFilter := r.URL.Query().Get("status")
	var statusParam sql.NullString
	if statusFilter != "" {
		statusParam = sql.NullString{String: statusFilter, Valid: true}
	}

	mems, err := a.db.Queries.GetMemories(r.Context(), db.GetMemoriesParams{
		UserID: userID,
		Status: statusParam,
	})
	if err != nil {
		writeInternalError(w, r, "failed to get memories", err)
		return
	}

	dtos := make([]MemoryDTO, 0, len(mems))
	for _, m := range mems {
		if strings.TrimSpace(m.Content) != "" {
			dtos = append(dtos, toMemoryDTO(m))
		}
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(dtos)
}

// memoryIDSegment returns the {id} of /memories/{id}. Anything after it
// (/memories/{id}/something) is a different resource that does not exist, so it
// is not accepted as the memory.
func memoryIDSegment(path string) (string, bool) {
	id := strings.TrimPrefix(path, "/memories/")
	if id == path || id == "" || strings.Contains(id, "/") {
		return "", false
	}
	return id, true
}

// MemoryByIDHandler changes or deletes one memory (PUT, DELETE /memories/{id}).
func (a *API) MemoryByIDHandler(w http.ResponseWriter, r *http.Request) {
	idStr, ok := memoryIDSegment(r.URL.Path)
	if !ok {
		slog.WarnContext(r.Context(), "no such memory path", slog.String("path", r.URL.Path))
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	memoryID, err := uuid.Parse(idStr)
	if err != nil {
		slog.WarnContext(r.Context(), "invalid memory id", slog.String("id", idStr), slog.String("path", r.URL.Path))
		http.Error(w, "invalid memory id", http.StatusBadRequest)
		return
	}

	userID, ok := r.Context().Value(ParsedUserIDKey).(uuid.UUID)
	if !ok {
		slog.WarnContext(r.Context(), "unauthorized access attempt", slog.String("path", r.URL.Path))
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	switch r.Method {
	case http.MethodPut:
		var req struct {
			Content    string          `json:"content"`
			Status     string          `json:"status"`
			Importance int32           `json:"importance"`
			Metadata   json.RawMessage `json:"metadata"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}

		if err := validateMemoryInput(req.Content, req.Status, req.Importance); err != nil {
			slog.WarnContext(r.Context(), "invalid memory payload", slog.Any("error", err), slog.String("path", r.URL.Path))
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		metadata, err := memoryMetadata(req.Metadata)
		if err != nil {
			slog.WarnContext(r.Context(), "invalid memory payload", slog.Any("error", err), slog.String("path", r.URL.Path))
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		existingMem, dbErr := a.db.Queries.GetMemoryByID(r.Context(), db.GetMemoryByIDParams{
			ID:     memoryID,
			UserID: userID,
		})
		if dbErr != nil {
			if errors.Is(dbErr, sql.ErrNoRows) {
				http.Error(w, "memory not found", http.StatusNotFound)
			} else {
				writeInternalError(w, r, "failed to get existing memory", dbErr)
			}
			return
		}

		if err := db.CheckMemorySecret(r.Context(), "api", req.Content); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		newContentHash := db.GenerateHash(req.Content)
		var newEmbedding *pgvector.Vector
		var newEmbeddingModel sql.NullString

		if newContentHash != existingMem.ContentHash {
			vectors, embedErr := a.embedder.EmbedTexts(r.Context(), []string{req.Content}, false)
			if embedErr != nil {
				writeInternalError(w, r, "failed to generate embedding", embedErr)
				return
			}
			if len(vectors) == 0 {
				slog.ErrorContext(r.Context(), "embedder returned no vectors")
				http.Error(w, "failed to generate valid embedding", http.StatusInternalServerError)
				return
			}
			if len(vectors[0]) != config.VectorDimension {
				slog.ErrorContext(r.Context(), "embedder returned vector with invalid dimension", slog.Int("dim", len(vectors[0])))
				http.Error(w, "failed to generate valid embedding", http.StatusInternalServerError)
				return
			}
			vec := pgvector.NewVector(vectors[0])
			newEmbedding = &vec
			newEmbeddingModel = sql.NullString{String: config.DefaultEmbedModel, Valid: true}
		}

		mem, dbErr := a.db.UpdateMemoryWithCheck(r.Context(), db.UpdateMemoryParams{
			ID:         memoryID,
			UserID:     userID,
			Content:    sql.NullString{String: req.Content, Valid: true},
			Status:     sql.NullString{String: req.Status, Valid: true},
			Importance: sql.NullInt32{Int32: req.Importance, Valid: true},
			// A new text loses its themes (step 2.12): the vector above is made from the text
			// alone, and the theme job gives the memory new ones later.
			Metadata:       db.MemoryMetadataForUpdate(metadata, existingMem.Metadata, newContentHash != existingMem.ContentHash),
			Embedding:      newEmbedding,
			EmbeddingModel: newEmbeddingModel,
		})
		if errors.Is(dbErr, db.ErrMemoryExists) {
			http.Error(w, "Memory already exists", http.StatusConflict)
			return
		} else if dbErr != nil {
			writeInternalError(w, r, "failed to update memory", dbErr)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(toMemoryDTO(mem))

	case http.MethodDelete:
		deleted, err := a.db.Queries.DeleteMemory(r.Context(), db.DeleteMemoryParams{
			ID:     memoryID,
			UserID: userID,
		})
		if err != nil {
			writeInternalError(w, r, "failed to delete memory", err)
			return
		}
		// A memory that is not there (or is another user's) is a 404, as for files
		// and rules; it used to be a 204, as if something had been deleted.
		if deleted == 0 {
			http.Error(w, "memory not found", http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)

	default:
		slog.WarnContext(r.Context(), "method not allowed", slog.String("method", r.Method), slog.String("path", r.URL.Path))
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}
