package codeanswers

import (
	"encoding/json"

	"github.com/google/uuid"

	"go-monolith/internal/api"
	"go-monolith/internal/db"
)

// EarlierAnswer is the last answer of the conversation that rested on passages of the library:
// the question it answered and its sources (chunk ids; a memory among them matches no chunk).
type EarlierAnswer struct {
	Question string
	ChunkIDs []uuid.UUID
	// newest: it is the last answer before the message; searched: its record of tools has a
	// search_documents (books_more.go).
	Newest, Searched bool
	// olderIDs are the sources of the answers before it, up to moreSeenAnswers answers back.
	OlderIDs []uuid.UUID
}

// ChunkIDsOf are the sources of a stored answer, in their order, each once.
func ChunkIDsOf(m db.Message) []uuid.UUID {
	if !m.SourceChunkIds.Valid {
		return nil
	}
	var stored []api.DBChunkInfo
	if json.Unmarshal(m.SourceChunkIds.RawMessage, &stored) != nil {
		return nil
	}
	ids := make([]uuid.UUID, 0, len(stored))
	seen := map[uuid.UUID]bool{}
	for _, s := range stored {
		if s.ChunkID != uuid.Nil && !seen[s.ChunkID] {
			seen[s.ChunkID] = true
			ids = append(ids, s.ChunkID)
		}
	}
	return ids
}
