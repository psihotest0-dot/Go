package codeanswers

import (
	"os"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The daily curve (migration 00058) tells the messages of the server from those of the model by the
// start of the record: a new kind of notice must be in its list, and no tool may look like one.
func TestTheDailyCurveKnowsTheMessagesOfTheServer(t *testing.T) {
	views, err := os.ReadFile("../../../migrations/00058_answer_days.sql")
	require.NoError(t, err)
	found := regexp.MustCompile(`m\.tool_log ~ '([^']+)'`).FindSubmatch(views)
	require.NotNil(t, found)
	byServer := regexp.MustCompile(string(found[1]))
	for _, log := range append([]string{CodeAnswerLog, "bills: read an uploaded bill"}, serverNoticeLogs...) {
		assert.True(t, byServer.MatchString(log+" "), log)
	}
}
