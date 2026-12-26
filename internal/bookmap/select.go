package bookmap

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"github.com/google/uuid"
	pgvector "github.com/pgvector/pgvector-go"

	"go-monolith/internal/db"
)

// Choosing the lines of the map for the parts of a file of code (the functions), before an analysis
// uses them (P146.1). The nearest lines alone were judged on 2026-12-11 for 22 functions of a real
// file (go-monolith-backups\measurements\p146_map_2026-12-11\assessment.md): about 15 % of the
// nearest rules were of use; rules of books on trading, cooking and psychology were among them for
// 9 functions, rules of Rust and C++ books came for Python code, a few rules came for almost every
// function ("OSError при os.fork" for 7, python-dotenv for 6) and the same rule twice for one. So the
// code filters what the vectors found; the model only ever writes the map. The numbers of the
// filter (MaxDistance, LanguagePenalty, StickyItems) are measured on the whole map, not guessed.

// Candidate is a line of the map near the query of an item.
type Candidate struct {
	FileID   uuid.UUID
	FileName string
	Category string
	Part     int32
	Kind     string
	Text     string
	Distance float64
}

// Filter says which lines an item keeps.
type Filter struct {
	// Language matches the titles of the books of the language of the code (nil: no language).
	Language *regexp.Regexp
	// OtherLanguages match the titles of the books of the other languages: their lines are dropped,
	// a book of no language (design, databases, systems) is kept.
	OtherLanguages []*regexp.Regexp
	// LanguagePenalty is added to the distance of a line of a book of no language, so the books of
	// the language come first at an equal distance (0: none).
	LanguagePenalty float64
	// MaxDistance: a line farther is dropped (0: no limit). An item left with no line has nothing
	// in the books - the analysis says so instead of taking what is nearest.
	MaxDistance float64
	// StickyItems: a line among the candidates of more than this many items is dropped - it is near
	// everything, so it says nothing of any one (0: no limit).
	StickyItems int
	// PerItem is how many lines an item keeps (0: all).
	PerItem int
	// SameWords: a line whose words are this much the same as those of a line already kept for the
	// item is dropped (0: only the same text).
	SameWords float64
}

// Select chooses the lines of each item from its candidates (candidates[i] are those of item i).
func Select(candidates [][]Candidate, f Filter) [][]Candidate {
	kept := make([][]Candidate, len(candidates))
	for i, cs := range candidates {
		for _, c := range cs {
			if f.otherLanguage(c.FileName) {
				continue
			}
			if f.Language != nil && !f.Language.MatchString(c.FileName) {
				c.Distance += f.LanguagePenalty
			}
			if f.MaxDistance > 0 && c.Distance > f.MaxDistance {
				continue
			}
			kept[i] = append(kept[i], c)
		}
	}
	if f.StickyItems > 0 {
		items := map[string]int{}
		for _, cs := range kept {
			seen := map[string]bool{}
			for _, c := range cs {
				if k := lineKey(c); !seen[k] {
					seen[k] = true
					items[k]++
				}
			}
		}
		for i, cs := range kept {
			kept[i] = filterCandidates(cs, func(c Candidate) bool { return items[lineKey(c)] <= f.StickyItems })
		}
	}
	for i, cs := range kept {
		sort.SliceStable(cs, func(a, b int) bool { return cs[a].Distance < cs[b].Distance })
		kept[i] = distinct(cs, f.PerItem, f.SameWords)
	}
	return kept
}

// distinct is the first n lines of cs (0: all) in their order, without one whose words are sameWords
// those of a line before it (Filter.SameWords).
func distinct(cs []Candidate, n int, sameWords float64) []Candidate {
	var out []Candidate
	var words []map[string]bool
	for _, c := range cs {
		if n > 0 && len(out) >= n {
			break
		}
		w := wordSet(c.Text)
		if sameAsKept(w, words, sameWords) {
			continue
		}
		out = append(out, c)
		words = append(words, w)
	}
	return out
}

func (f Filter) otherLanguage(title string) bool {
	if f.Language != nil && f.Language.MatchString(title) {
		return false
	}
	for _, re := range f.OtherLanguages {
		if re.MatchString(title) {
			return true
		}
	}
	return false
}

// lineKey is a line of a book as the same line, whichever item found it.
func lineKey(c Candidate) string {
	return c.FileID.String() + "\x00" + fmt.Sprint(c.Part) + "\x00" + c.Kind + "\x00" + c.Text
}

func filterCandidates(cs []Candidate, keep func(Candidate) bool) []Candidate {
	var out []Candidate
	for _, c := range cs {
		if keep(c) {
			out = append(out, c)
		}
	}
	return out
}

// wordSet is the words of a line that say something: lower case, letters and digits, longer than
// two characters ("за", "на", "и" say nothing).
func wordSet(text string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if len([]rune(w)) > 2 {
			out[w] = true
		}
	}
	return out
}

// sameAsKept tells whether words are the same as those of a kept line: all of them (limit 0), or
// at least limit of the words of both (Jaccard).
func sameAsKept(words map[string]bool, kept []map[string]bool, limit float64) bool {
	for _, k := range kept {
		common := 0
		for w := range words {
			if k[w] {
				common++
			}
		}
		union := len(words) + len(k) - common
		if union == 0 {
			return true
		}
		if common == union || (limit > 0 && float64(common)/float64(union) >= limit) {
			return true
		}
	}
	return false
}

// Nearest is the nearest lines of the map of the person's books of the categories for each query,
// at most perQuery each, nearest first: the candidates of Select.
func Nearest(ctx context.Context, d *db.Database, e Embedder, userID uuid.UUID, queries, categories []string, perQuery int) ([][]Candidate, error) {
	if len(queries) == 0 {
		return nil, nil
	}
	vectors, err := e.EmbedTexts(ctx, queries, true)
	if err != nil {
		return nil, fmt.Errorf("embed the queries: %w", err)
	}
	if len(vectors) != len(queries) {
		return nil, fmt.Errorf("embed the queries: %d vectors for %d queries", len(vectors), len(queries))
	}
	out := make([][]Candidate, len(queries))
	err = d.WithSearchSettings(ctx, func(q *db.Queries) error {
		for i, v := range vectors {
			rows, err := q.NearestBookMapLinesIn(ctx, db.NearestBookMapLinesInParams{
				Embedding: pgvector.NewVector(v), UserID: userID, Categories: categories, MatchCount: int32(perQuery),
			})
			if err != nil {
				return err
			}
			for _, r := range rows {
				out[i] = append(out[i], Candidate{FileID: r.FileID, FileName: r.FileName, Category: r.Category,
					Part: r.Part, Kind: r.Kind, Text: r.Text, Distance: r.Distance})
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("the nearest lines of the map: %w", err)
	}
	return out, nil
}
