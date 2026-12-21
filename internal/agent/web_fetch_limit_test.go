package agent

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/webfetch"
)

// The model is told the limit of a URL the code checks (P139: the description said 8192 while
// the code refused anything over 2048).
func TestWebFetchDescriptionNamesTheLimitOfTheCode(t *testing.T) {
	for _, tool := range toolDefinitions() {
		if tool.Function == nil || tool.Function.Name != "web_fetch" {
			continue
		}
		props, ok := tool.Function.Parameters.(map[string]interface{})["properties"].(map[string]interface{})
		require.True(t, ok)
		desc := props["url"].(map[string]interface{})["description"].(string)
		assert.Contains(t, desc, fmt.Sprintf("at most %d characters", webfetch.MaxURLChars))
		return
	}
	t.Fatal("no web_fetch tool")
}
