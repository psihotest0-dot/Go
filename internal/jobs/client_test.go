package jobs

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// The jobs behind a flag are inserted only while it is on; their workers are always there.
func TestTheJobsBehindAFlagRunOnlyWithIt(t *testing.T) {
	base := len(periodicJobs(Options{}))
	assert.Equal(t, 4, base, "the memory analysis, the cleanup of the embedding cache, the themes of the memories and the cards of the books")
	assert.Len(t, periodicJobs(Options{Diary: true}), base+1)
	assert.Len(t, periodicJobs(Options{BookMoments: true}), base+1)
}
