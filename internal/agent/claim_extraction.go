package agent

import (
	"slices"

	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/claims"
)

// The model writes "extractions" of a study it never opened: the words that tell such an answer
// are in claims/extraction.go, with the story of 2026-11-21. Here is what the turn opened.

// openedASource tells whether the turn called a tool that puts the text of a document or of a
// page in front of the model: the page (web_fetch), an attached file (read_attachment), a file
// of the user (read_file) or passages of the library (search_documents). A web_search gives
// snippets and does not count: the paper is not in them.
func openedASource(calls []openai.ToolCall) bool {
	return slices.ContainsFunc(calls, func(c openai.ToolCall) bool {
		switch c.Function.Name {
		case sourceWebFetch, readAttachmentTool, readFileTool, searchDocumentsTool:
			return true
		}
		return false
	})
}

// unbackedExtraction returns the note to put under an answer that delivers an extraction of a
// source when the turn opened none, or "" when there is nothing to note. alreadyCorrected is
// true when another check has put a correction under the answer: two lines about one answer
// would only be noise.
func unbackedExtraction(answer string, calls []openai.ToolCall, alreadyCorrected bool) string {
	if alreadyCorrected || !claims.DeliversExtraction(answer) || openedASource(calls) {
		return ""
	}
	return claims.ExtractionNotice
}
