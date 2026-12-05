package jobs

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// The jobs behind a flag are inserted only while it is on; their workers are always there.
func TestTheJobsBehindAFlagRunOnlyWithIt(t *testing.T) {
	base := len(periodicJobs(Options{}))
	assert.Equal(t, 2, base, "the memory analysis and the cleanup of the embedding cache")
	assert.Len(t, periodicJobs(Options{MemoryThemes: true}), base+1)
	assert.Len(t, periodicJobs(Options{Diary: true}), base+1)
	assert.Len(t, periodicJobs(Options{MemoryThemes: true, Diary: true}), base+2)
}
