package bookmap

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	pgvector "github.com/pgvector/pgvector-go"

	"go-monolith/internal/db"
	"go-monolith/internal/textutil"
)

const (
	// nearRules is how many rules nearest to the subject are read, nearSubject how many of them stay
	// without the same in other words, and nearForHim how many of those that are for him are shown.
	nearRules, nearSubject, nearForHim = 400, 50, 10
	// nearMoments is how many rules nearest by their moment are read.
	nearMoments = 200
	// nearSameWords drops a rule whose words are this much those of one already taken.
	nearSameWords = 0.5
	// momentMessageRunes cuts his message before it is compared with the moments.
	momentMessageRunes = 400
)

// NearMoment are at most n rules of the map that are for him and may fit his message: first the ones
// nearest to the subject, then the ones whose moment is nearest to his message and the subject together.
// subjectBG and subjectEN are the subject the model read in the message; one of them may be empty. Only the
// rules somebody has read (ReadMoments) are there, of the person's books of the categories.
//
// The two together, because each alone missed good ones (books_sift_2026-12-26, v1 and v2).
func NearMoment(ctx context.Context, d *db.Database, e Embedder, userID uuid.UUID, message, subjectBG, subjectEN string, categories []string, n int) ([]Candidate, error) {
	message = textutil.Cut(message, momentMessageRunes, "")
	first, second, subject := subjectBG, subjectEN, subjectBG
	switch {
	case subjectBG == "" && subjectEN == "":
		return nil, errors.New("no subject")
	case subjectBG == "":
		first, subject = subjectEN, message
	case subjectEN == "":
		second = subjectBG
	}
	vectors, err := e.EmbedTexts(ctx, []string{first, second, message, subject}, true)
	if err != nil {
		return nil, fmt.Errorf("embed the message and its subject: %w", err)
	}
	if len(vectors) != 4 {
		return nil, fmt.Errorf("embed the message and its subject: %d vectors for 4 texts", len(vectors))
	}
	rules, err := d.Queries.NearestRulesOfTwo(ctx, db.NearestRulesOfTwoParams{
		First: pgvector.NewVector(vectors[0]), Second: pgvector.NewVector(vectors[1]),
		UserID: userID, Categories: categories, MatchCount: nearRules,
	})
	if err != nil {
		return nil, fmt.Errorf("the rules nearest to the subject: %w", err)
	}
	moments, err := d.Queries.NearestMoments(ctx, db.NearestMomentsParams{
		Message: pgvector.NewVector(vectors[2]), Subject: pgvector.NewVector(vectors[3]),
		UserID: userID, Categories: categories, MatchCount: nearMoments,
	})
	if err != nil {
		return nil, fmt.Errorf("the rules nearest by their moment: %w", err)
	}
	near := make([]Candidate, len(rules))
	forHim := map[string]bool{}
	for i, r := range rules {
		near[i] = Candidate{FileID: r.FileID, FileName: r.FileName, Category: r.Category,
			Part: r.Part, Kind: r.Kind, Text: r.Text, Distance: r.Distance}
		if r.HasMoment {
			forHim[lineKey(near[i])] = true
		}
	}
	var all []Candidate
	for _, c := range distinct(near, nearSubject, nearSameWords) {
		if len(all) < nearForHim && forHim[lineKey(c)] {
			all = append(all, c)
		}
	}
	for _, r := range moments {
		all = append(all, Candidate{FileID: r.FileID, FileName: r.FileName, Category: r.Category,
			Part: r.Part, Kind: r.Kind, Text: r.Text, Distance: r.Distance})
	}
	return distinct(all, n, nearSameWords), nil
}
