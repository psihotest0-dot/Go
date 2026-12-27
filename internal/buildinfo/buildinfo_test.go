package buildinfo

import (
	"runtime/debug"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestTheCommitIsReadFromWhatGoBuildStamps(t *testing.T) {
	got := fromSettings([]debug.BuildSetting{
		{Key: "GOOS", Value: "windows"},
		{Key: "vcs", Value: "git"},
		{Key: "vcs.revision", Value: "0095ae1f943105c62fb3a25035e69e759ec31389"},
		{Key: "vcs.time", Value: "2026-12-27T17:41:56Z"},
		{Key: "vcs.modified", Value: "true"},
	})
	assert.Equal(t, Info{
		Commit:      "0095ae1f943105c62fb3a25035e69e759ec31389",
		CommittedAt: time.Date(2026, 12, 27, 17, 41, 56, 0, time.UTC),
		Uncommitted: true,
	}, got)
}

func TestAProgramWithoutAStampHasNoCommit(t *testing.T) {
	assert.Equal(t, Info{}, fromSettings(nil))
	assert.True(t, fromSettings([]debug.BuildSetting{{Key: "vcs.time", Value: "yesterday"}}).CommittedAt.IsZero())
}
