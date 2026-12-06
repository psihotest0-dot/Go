package llm

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// The page of the state (P102) asks the server the client talks to: with no LLM_BASE_URL that is
// Lemonade's default, not "no server" (the live check of 2026-12-06 said "off" with Gemma loaded).
func TestTheBaseURLOfTheLocalModel(t *testing.T) {
	assert.Equal(t, "http://localhost:13305/v1", BaseURL(""))
	assert.Equal(t, "http://other:8000/v1", BaseURL("http://other:8000/v1/"))
	assert.Equal(t, BaseURL(""), NewLemonadeClientWithOptions(Options{}).baseURL)
}
