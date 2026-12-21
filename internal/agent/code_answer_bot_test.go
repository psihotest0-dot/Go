package agent

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
)

type fakeBotReporter struct{ calls int }

func (f *fakeBotReporter) Answer(context.Context) string {
	f.calls++
	return "ботът се обажда"
}

func TestTheHelpNamesTheBotOnlyWhenItIsThere(t *testing.T) {
	assert.NotContains(t, helpOf(&Orchestrator{}), "Какво прави ботът?")
	assert.Contains(t, helpOf((&Orchestrator{}).WithBot(&fakeBotReporter{})), "„Какво прави ботът?“")
}
