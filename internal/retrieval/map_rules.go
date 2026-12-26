package retrieval

import (
	"context"

	"github.com/google/uuid"

	"go-monolith/internal/bookmap"
)

// The rules of the library map (P146: a short idea each part of a book gives, written once by the
// local model) for the books of the conversation (P159b, 2026-12-14). For his feelings and his life
// they lifted the answer more than the raw passages: "приеми загубата на старата, наивна версия на
// себе си" for twenty lost years, where a passage was a table of contents or an exam question
// (measurements\p159_2026-12-14, section 4); for facts the passages did better.

const (
	// mapRulesNearest is how many lines of the map each query reads before the rules are chosen.
	mapRulesNearest = 40
	// mapRulesSameWords drops a rule whose words are this much those of a rule already chosen.
	mapRulesSameWords = 0.5
	// mapRulesPerBook is how many rules one book may give.
	mapRulesPerBook = 2
)

// MapRules are the n rules of the map of the person's books of the categories nearest to any of
// the queries, nearest first, at most mapRulesPerBook of a book, without near repeats.
func (s *RetrievalService) MapRules(ctx context.Context, userID uuid.UUID, queries, categories []string, n int) ([]bookmap.Candidate, error) {
	near, err := bookmap.Nearest(ctx, s.db, s.embedder, userID, queries, categories, mapRulesNearest)
	if err != nil {
		return nil, err
	}
	// The lines of both queries together: Select keeps the nearest of a rule found twice (or of
	// another part of the book in other words) and drops the rest.
	var rules []bookmap.Candidate
	for _, list := range near {
		for _, c := range list {
			if c.Kind == "rule" {
				rules = append(rules, c)
			}
		}
	}
	var out []bookmap.Candidate
	perBook := map[uuid.UUID]int{}
	for _, c := range bookmap.Select([][]bookmap.Candidate{rules}, bookmap.Filter{SameWords: mapRulesSameWords})[0] {
		if len(out) == n {
			break
		}
		if perBook[c.FileID] == mapRulesPerBook {
			continue
		}
		perBook[c.FileID]++
		out = append(out, c)
	}
	return out, nil
}

// MomentRules are at most n rules of the map that somebody read as said to him and that may fit his
// message, by its subject and by their moment (bookmap.NearMoment, P198).
func (s *RetrievalService) MomentRules(ctx context.Context, userID uuid.UUID, message, subjectBG, subjectEN string, categories []string, n int) ([]bookmap.Candidate, error) {
	return bookmap.NearMoment(ctx, s.db, s.embedder, userID, message, subjectBG, subjectEN, categories, n)
}
