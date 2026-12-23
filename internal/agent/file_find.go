package agent

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"go-monolith/internal/agent/places"
	"go-monolith/internal/textutil"
	"go-monolith/internal/userfiles"
)

// read_file with find: the parts of a long file that are about something (P176, package E, 2026-12-22).
// "Във файла дневник.md пише кога съм купил телескоп и за колко пари. Намери го." was read from the first
// line on, 200 lines at a time, and given up before line 350. The code asks for it (given_calls.go), and
// the model can.

const (
	// maxFileParts and maxFilePartsBytes bound the parts given back; maxFoundLines and foundLineRunes the
	// lines with the words of the question.
	maxFileParts, maxFilePartsBytes = 10, 10000
	maxFoundLines, foundLineRunes   = 12, 160
	// fewLines: so many lines with the words name the place by themselves, whatever the ranking says.
	fewLines = 3
)

// WithPlaceRank lets a reranker find the place of a question in a long file (Orchestrator.WithPlaceRank).
func (r *DefaultToolRegistry) WithPlaceRank(ranker places.Ranker) *DefaultToolRegistry {
	r.placeRank = ranker
	return r
}

// findInFile is the result of read_file with find, nil when the file is short enough to be read whole.
func (r *DefaultToolRegistry) findInFile(ctx context.Context, userID uuid.UUID, name, question string) (map[string]interface{}, error) {
	lines, _, err := r.files.Lines(userID, name)
	if err != nil {
		return nil, err
	}
	if len(lines) <= userfiles.DefaultReadLines && len(strings.Join(lines, "\n")) <= r.files.Limits().MaxReadBytes {
		return nil, nil
	}
	return r.partsByQuestion(ctx, "file", name, lines, question, false), nil
}

// partsByQuestion are the parts of a long text nearest to a question; what is its kind for the passport of
// the answer ("file", "attachment"). With head its beginning is there too: what the document is, and whose.
func (r *DefaultToolRegistry) partsByQuestion(ctx context.Context, what, name string, lines []string, question string, head bool) map[string]interface{} {
	matching := places.Lines(lines, question)
	blocks := places.Blocks(lines)
	order := nearestPlaces(ctx, r.placeRank, what, question, blocks)
	if len(matching) > 0 && len(matching) <= fewLines {
		first := make([]int, 0, len(matching)+len(order))
		for _, l := range matching {
			first = append(first, slices.IndexFunc(blocks, func(b places.Block) bool { return b.From <= l+1 && l+1 <= b.To }))
		}
		order = append(first, order...)
	}
	var shown []int
	used := 0
	for _, i := range order {
		if i < 0 || slices.Contains(shown, i) {
			continue
		}
		if len(shown) == maxFileParts || used+len(blocks[i].Text) > maxFilePartsBytes && used > 0 {
			break
		}
		shown, used = append(shown, i), used+len(blocks[i].Text)
	}
	if head && len(shown) > 0 && !slices.Contains(shown, 0) {
		shown = append(shown, 0)
	}
	slices.Sort(shown)

	parts := make([]map[string]interface{}, 0, len(shown))
	for n, i := range shown {
		if n > 0 && shown[n-1] == i-1 {
			last := parts[len(parts)-1]
			last["end_line"], last["content"] = blocks[i].To, last["content"].(string)+"\n"+blocks[i].Text
			continue
		}
		parts = append(parts, map[string]interface{}{"start_line": blocks[i].From, "end_line": blocks[i].To, "content": blocks[i].Text})
	}
	found := make([]map[string]interface{}, 0, min(len(matching), maxFoundLines))
	for _, l := range matching[:min(len(matching), maxFoundLines)] {
		found = append(found, map[string]interface{}{"line": l + 1, "text": textutil.Cut(strings.TrimSpace(lines[l]), foundLineRunes, "…")})
	}
	result := map[string]interface{}{
		"status":               "success",
		"name":                 name,
		"total_lines":          len(lines),
		"lines_with_the_words": found,
		"total_lines_found":    len(matching),
		"parts":                parts,
	}
	if len(parts) == 0 {
		result["message"] = fmt.Sprintf("No line of the file has these words. Try other words, or read it in parts with start_line (it has %d lines).", len(lines))
		return result
	}
	result["message"] = "The file is long: these are the parts nearest to what was asked, NOT the whole file. To read elsewhere, call again with start_line. " +
		"If the answer is not here, say that you did not find it in the parts you read, not that the file does not have it."
	return result
}

// fileNotThere is the result of a reading of a file that is not in the folder.
func (r *DefaultToolRegistry) fileNotThere(ctx context.Context, userID uuid.UUID, name string) map[string]interface{} {
	return map[string]interface{}{
		"status":  statusNotFound,
		"message": "No file with this name. Files: " + r.fileNames(userID) + r.libraryElsewhere(ctx, userID, name),
	}
}

func isNotFound(err error) bool { return errors.Is(err, userfiles.ErrNotFound) }
