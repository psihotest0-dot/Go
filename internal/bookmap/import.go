package bookmap

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/google/uuid"

	"go-monolith/internal/db"
)

// answerLine is one JSON line of a map made outside the server.
type answerLine struct {
	Book       string `json:"book"`
	Part       int    `json:"part"`
	Of         int    `json:"of"`
	RulesAsked bool   `json:"rules_asked"`
	Answer     string `json:"answer"`
}

// maxAnswerLine bounds a JSON line (an answer of up to 900 tokens is a few KB).
const maxAnswerLine = 1 << 20

// ReadAnswers reads the JSON lines of a map made outside the server: the answers by book and part,
// and the books in the order of their first line. A part written twice keeps its last answer (the
// script appends). A line that is not one of a part is an error with its number.
func ReadAnswers(r io.Reader) (map[uuid.UUID]map[int]Answer, []uuid.UUID, error) {
	books := map[uuid.UUID]map[int]Answer{}
	var order []uuid.UUID
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), maxAnswerLine)
	for n := 1; sc.Scan(); n++ {
		if len(sc.Bytes()) == 0 {
			continue
		}
		var l answerLine
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
			return nil, nil, fmt.Errorf("line %d: %w", n, err)
		}
		id, err := uuid.Parse(l.Book)
		if err != nil {
			return nil, nil, fmt.Errorf("line %d: the book: %w", n, err)
		}
		if l.Part < 1 || l.Of < l.Part {
			return nil, nil, fmt.Errorf("line %d: part %d of %d", n, l.Part, l.Of)
		}
		if books[id] == nil {
			books[id] = map[int]Answer{}
			order = append(order, id)
		}
		books[id][l.Part] = Answer{Part: l.Part, Of: l.Of, RulesAsked: l.RulesAsked, Text: l.Answer}
	}
	if err := sc.Err(); err != nil {
		return nil, nil, err
	}
	return books, order, nil
}

// Answer is the model's answer for one part of a book, made outside the server: the first map of
// the whole library was made by a script in the night of 2026-12-11 (~4 450 parts, ~8 hours of the
// local model, go-monolith-backups\measurements\p146_map_full_2026-12-11\map_B.jsonl), with the
// prompts and the parts of this package.
type Answer struct {
	Part, Of   int
	RulesAsked bool
	Text       string
}

// ErrNotImported marks a book whose answers do not fit it any more; the others are imported.
var ErrNotImported = errors.New("not imported")

// Imported is what ImportBook did with one book.
type Imported struct {
	Parts int // the parts of the book now
	Saved int // parts saved now
	Done  int // parts of the map done after the import
	Gap   int // the first part that had no answer (0: none), where the import of the book stopped
}

// ImportBook saves the answers of a book as its map, from the first part not yet done, in order,
// up to the first part without an answer (parts_done counts the parts from the first). The answers
// must have been made for the book as it is now: the same number of parts (a book distilled again
// is cut otherwise) and the prompt of its category (a book of fiction with rules asked of it) - else
// nothing is saved and the error wraps ErrNotImported. The code, not the answer, decides the lines
// (Parse with RulesFor of the category).
func ImportBook(ctx context.Context, d *db.Database, e Embedder, file db.IngestedFile, answers map[int]Answer) (Imported, error) {
	var out Imported
	if file.DeletedAt.Valid {
		return out, fmt.Errorf("%w: the book is deleted", ErrNotImported)
	}
	summaries, err := d.Queries.GetConceptSummariesByFile(ctx, db.GetConceptSummariesByFileParams{FileID: file.ID, UserID: file.UserID})
	if err != nil {
		return out, fmt.Errorf("read the summaries: %w", err)
	}
	out.Parts = len(Parts(summaries))
	if out.Parts == 0 {
		return out, fmt.Errorf("%w: the book has no summaries", ErrNotImported)
	}
	rules := RulesFor(file.Category)
	for _, a := range answers {
		if a.Of != out.Parts {
			return out, fmt.Errorf("%w: the answers are for %d parts, the book has %d now", ErrNotImported, a.Of, out.Parts)
		}
		if a.RulesAsked != rules {
			return out, fmt.Errorf("%w: the answers were asked with the prompt of another category (now %q)", ErrNotImported, file.Category)
		}
	}
	out.Done, err = Resume(ctx, d, file.ID, file.UserID, out.Parts)
	if err != nil {
		return out, err
	}
	for k := out.Done + 1; k <= out.Parts; k++ {
		a, ok := answers[k]
		if !ok {
			out.Gap = k
			break
		}
		if err := SavePart(ctx, d, e, file.ID, file.UserID, k, Parse(a.Text, rules)); err != nil {
			return out, fmt.Errorf("part %d: %w", k, err)
		}
		out.Saved++
		out.Done = k
	}
	return out, nil
}
