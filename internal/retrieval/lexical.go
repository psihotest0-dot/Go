package retrieval

import "strings"

// maxThemes is how many themes of the concept summaries join the words of the question.
const maxThemes = 5

// searchWords is the text the word side of the search looks for (word_query, migration 00061): the
// question and, of the themes - phrases the model recorded for the concept summaries that matched -
// those written in the other script than the question. They are a bridge between the scripts: they let
// a Bulgarian question find an English book. A theme in the question's own script adds nothing the
// question's words do not already find, but pulls in passages that match only it, often off the subject
// (P146, 2026-12-12: 62 of the first five passages of 23 questions, against 25).
//
// Nothing is left out of the question: BM25 weighs a word by how rare it is, so "какво" and "което"
// decide nothing by themselves (measured, P200: the same with and without them).
func searchWords(question string, themes []string) string {
	words := []string{question}
	cyrillic := queryIsCyrillic(question)
	for _, theme := range themes {
		if len(words) > maxThemes {
			break
		}
		if queryIsCyrillic(theme) != cyrillic {
			words = append(words, theme)
		}
	}
	return strings.Join(words, "\n")
}
