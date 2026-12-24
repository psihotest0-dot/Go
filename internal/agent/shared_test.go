package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"go-monolith/internal/llm"
)

// What the tests of several files use.

// mockVector is the vector llm.MockEmbedder gives to text: a memory stored with it is found by a
// message with the same words.
func mockVector(t *testing.T, text string) []float32 {
	t.Helper()
	v, err := (&llm.MockEmbedder{}).EmbedTexts(context.Background(), []string{text}, true)
	require.NoError(t, err)
	return v[0]
}

// streamedText is the text the person was sent in an SSE body: the "content" of its data frames.
func streamedText(t *testing.T, body string) string {
	t.Helper()
	var b strings.Builder
	for _, line := range strings.Split(body, "\n") {
		data, ok := strings.CutPrefix(line, "data: ")
		if !ok || data == "[DONE]" {
			continue
		}
		var frame map[string]any
		if json.Unmarshal([]byte(data), &frame) != nil {
			continue
		}
		if s, ok := frame["content"].(string); ok {
			b.WriteString(s)
		}
	}
	return b.String()
}
