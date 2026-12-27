package api

import (
	"encoding/json"
	"math"
	"time"

	"go-monolith/internal/db"
	"go-monolith/internal/ingest"

	"github.com/google/uuid"
)

// MemoryDTO is a memory as the clients get it.
type MemoryDTO struct {
	ID              uuid.UUID        `json:"id"`
	UserID          uuid.UUID        `json:"user_id"`
	Content         string           `json:"content"`
	Status          string           `json:"status"`
	SourceMessageID *uuid.UUID       `json:"source_message_id"`
	Importance      int32            `json:"importance"`
	Metadata        *json.RawMessage `json:"metadata"`
	CreatedAt       *time.Time       `json:"created_at"`
	UpdatedAt       *time.Time       `json:"updated_at"`
	LastUsedAt      *time.Time       `json:"last_used_at"`
}

// toMemoryDTO turns a row into a memory for the clients; an empty column is null.
func toMemoryDTO(m db.Memory) MemoryDTO {
	dto := MemoryDTO{
		ID:         m.ID,
		UserID:     m.UserID,
		Content:    m.Content,
		Status:     m.Status,
		Importance: m.Importance,
	}
	if m.SourceMessageID.Valid {
		dto.SourceMessageID = &m.SourceMessageID.UUID
	}
	if m.Metadata.Valid {
		rm := m.Metadata.RawMessage
		dto.Metadata = &rm
	}
	if m.CreatedAt.Valid {
		dto.CreatedAt = &m.CreatedAt.Time
	}
	if m.UpdatedAt.Valid {
		dto.UpdatedAt = &m.UpdatedAt.Time
	}
	if m.LastUsedAt.Valid {
		dto.LastUsedAt = &m.LastUsedAt.Time
	}
	return dto
}

// The ways a source's Score is measured.
const (
	// ScoreTypeDistance: the cosine distance between the question and the source,
	// the unit the search limits are measured in (smaller is closer; the summaries
	// that pass the limit are at 0.10-0.14). It is not a percentage: with the
	// embedding model in use even unrelated texts are at 0.15-0.30, so
	// (1 - distance) * 100 gave 82-85 % for noise.
	ScoreTypeDistance = "distance"
	// ScoreTypeRRF: the reciprocal-rank-fusion score of a passage found by the
	// hybrid search, scaled to 0-100. Only old messages carry it.
	ScoreTypeRRF = "rrf"
)

// OCRMarker is what ingest writes after a page it read with OCR. A passage that
// contains it is shown as "ocr" (without the marker), any other as "text".
const OCRMarker = "[source: \"ocr\"]"

// RoundDistance keeps three decimals, the precision the limits are given in.
func RoundDistance(d float64) float64 {
	return math.Round(d*1000) / 1000
}

// SourceInfo is one source under an answer: a passage of a book, a summary or a memory.
type SourceInfo struct {
	ChunkID        uuid.UUID `json:"chunk_id"`
	FileName       string    `json:"file_name"`
	PageNumber     *int      `json:"page_number,omitempty"` // the printed number, when the book has one
	Chapter        string    `json:"chapter,omitempty"`
	ContentSnippet string    `json:"content_snippet"`
	// Score is measured as ScoreType says; a source with no ScoreType (a memory)
	// has no measure and Score is 0.
	Score      float64 `json:"score"`
	ScoreType  string  `json:"score_type,omitempty"`
	SourceType string  `json:"source_type"` // "ocr" | "text" | "concept" | "memory"
}

// At is the source with the place of its passage in the book.
func (s SourceInfo) At(p ingest.Place) SourceInfo {
	s.Chapter = p.Chapter
	if p.Page > 0 {
		s.PageNumber = &p.Page
	}
	return s
}

// historicSourceScore is the Score and ScoreType the history shows for a stored
// source. A record without a type is from before the distance: a summary's score was
// stored as (1 - distance) * 100 - and this code multiplied it by 100 once more, so
// the history showed 8 200 % - and a passage's as a raw RRF score.
func historicSourceScore(c DBChunkInfo, sourceType string) (float64, string) {
	switch {
	case c.ScoreType != "":
		return c.Score, c.ScoreType
	case c.Score == 0:
		// Stored with no measure at all, like a passage the search_documents tool
		// found. No older record can be here: a summary at distance 1 or a passage
		// with an RRF score of 0 would not have been used.
		return 0, ""
	case sourceType == "text" || sourceType == "ocr":
		return (c.Score / 0.033) * 100, ScoreTypeRRF
	default:
		return RoundDistance(1 - c.Score/100), ScoreTypeDistance
	}
}

// DBChunkInfo is a source as it is stored with the answer. A record without a
// ScoreType is from before the distance: its Score is (1 - distance) * 100 for a
// summary and a raw RRF score for a passage.
type DBChunkInfo struct {
	ChunkID   uuid.UUID `json:"chunk_id"`
	Score     float64   `json:"score"`
	ScoreType string    `json:"score_type,omitempty"`
}

// MessageDTO is a message as the clients get it.
type MessageDTO struct {
	ID        uuid.UUID    `json:"id"`
	UserID    uuid.UUID    `json:"user_id"`
	SessionID string       `json:"session_id"`
	Role      string       `json:"role"`
	Content   string       `json:"content"`
	CreatedAt *time.Time   `json:"created_at"`
	Sources   []SourceInfo `json:"sources,omitempty"`
	// Rating is the 👍 (1) or 👎 (-1) the answer was given (P167); absent for none.
	Rating int `json:"rating,omitempty"`
	// Noted is the line "📅 Запомних …" under the answer to a message that told an event of the
	// future the code kept (P154) and the person did not take back; absent for every other message.
	Noted string `json:"noted,omitempty"`
}

func toMessageDTO(m db.Message) MessageDTO {
	dto := MessageDTO{
		ID:        m.ID,
		UserID:    m.UserID,
		SessionID: m.SessionID,
		Role:      m.Role,
		Content:   m.Content,
	}
	if m.CreatedAt.Valid {
		dto.CreatedAt = &m.CreatedAt.Time
	}
	return dto
}

// IngestedFileDTO is a file of the library as the clients get it.
type IngestedFileDTO struct {
	ID             uuid.UUID  `json:"id"`
	UserID         uuid.UUID  `json:"user_id"`
	FileName       string     `json:"file_name"`
	MimeType       string     `json:"mime_type"`
	FileSize       int64      `json:"file_size"`
	Status         string     `json:"status"`
	CreatedAt      *time.Time `json:"created_at"`
	UpdatedAt      *time.Time `json:"updated_at"`
	Category       string     `json:"category"`
	ManualOverride bool       `json:"manual_override"`
	// ChunkCount is the number of embedded chunks stored for the file and
	// HasEmbeddings tells the client whether the file can be used for search.
	ChunkCount      int64  `json:"chunk_count"`
	HasEmbeddings   bool   `json:"has_embeddings"`
	EmbeddingStatus string `json:"embedding_status"`
	// UnreadParts names what of the file could not be read ("страници 12, 45-47"); "" when all of it was.
	UnreadParts string `json:"unread_parts"`
}

// Embedding statuses reported per file. They extend the ingest status with the
// state the UI cares about most: whether vectors actually exist.
const (
	EmbeddingStatusPending    = "pending"
	EmbeddingStatusProcessing = "processing"
	EmbeddingStatusFailed     = "failed"
	EmbeddingStatusReady      = "completed"
	EmbeddingStatusEmpty      = "empty"
)

// fileEmbeddingStatus derives the embedding status from the ingest status and
// the stored chunk count. A file can finish ingestion with no chunks at all
// (for example a scanned PDF without extractable text), which is reported as
// "empty" instead of "completed" so the client can tell the two apart.
func fileEmbeddingStatus(status string, chunkCount int64) string {
	if status == EmbeddingStatusReady && chunkCount == 0 {
		return EmbeddingStatusEmpty
	}
	return status
}

// toIngestedFileDTO turns a row and the number of its passages into a file for the clients.
func toIngestedFileDTO(f db.IngestedFile, chunkCount int64) IngestedFileDTO {
	dto := IngestedFileDTO{
		ID:              f.ID,
		UserID:          f.UserID,
		FileName:        f.FileName,
		MimeType:        f.MimeType,
		FileSize:        f.FileSize,
		Status:          f.Status,
		Category:        f.Category,
		ManualOverride:  f.ManualOverride,
		ChunkCount:      chunkCount,
		HasEmbeddings:   chunkCount > 0,
		EmbeddingStatus: fileEmbeddingStatus(f.Status, chunkCount),
		UnreadParts:     f.UnreadParts,
	}
	if f.CreatedAt.Valid {
		dto.CreatedAt = &f.CreatedAt.Time
	}
	if f.UpdatedAt.Valid {
		dto.UpdatedAt = &f.UpdatedAt.Time
	}
	return dto
}
