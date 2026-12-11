package jobs

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// The jobs behind a flag are inserted only while it is on; their workers are always there.
func TestTheJobsBehindAFlagRunOnlyWithIt(t *testing.T) {
	base := len(periodicJobs(Options{}))
	assert.Equal(t, 3, base, "the memory analysis, the cleanup of the embedding cache and the themes of the memories")
	assert.Len(t, periodicJobs(Options{Diary: true}), base+1)
}
