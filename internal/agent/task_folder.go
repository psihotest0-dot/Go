package agent

import (
	"github.com/google/uuid"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/userfiles"
)

func (r *DefaultToolRegistry) FolderFiles(userID uuid.UUID) ([]userfiles.Info, error) {
	if r.files == nil {
		return nil, codeanswers.ErrNoFolder
	}
	return r.files.List(userID)
}
