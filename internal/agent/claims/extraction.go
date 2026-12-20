package claims

import (
	"regexp"
	"unicode/utf8"
)

// The model writes "extractions" of a study it never opened.
//
// On 2026-11-21 (10:20-10:36, a Flet chat about the sources of a review) one web_search, one
// web_fetch (a 404) and four searches of the library were all the reading of the hour. Yet the
// answers carried "Ключови точки", "Раздел: Methodology", "Основно откритие…" under the name of a
// paper, one after the other, and saved them to files: text the model wrote from memory and from
// a cut-off search snippet, handed over as what the paper says. The history keeps the words of a
// turn and not its tool results, so a "продължи" is answered from the model's own earlier words
// too.
//
// A word-for-word filter cannot tell this from talk about extraction ("искаш да извлечем…"): on
// the 30 long answers of the last nine days it flagged 23. What the false alarms lack is a body:
// the answers that deliver an extraction are long, set out in lines, and carry the marks of a
// summary of a source (a heading with the source's number, "Ключови точки", "Раздел:"), or say
// "извлекох". With those three together the 8 answers of that hour that delivered one are
// found, and none of the 20 others of 500 characters or more (measurements\extraction_guard_
// 2026-11-21). Nothing is asked again: the correction says what the text is.

const (
	// ExtractionNotice goes under an answer that delivers an extraction of a source in a turn
	// in which nothing was opened.
	ExtractionNotice = "⚠️ Забележка: в този отговор не е отворен нито документ, нито страница — написаното е от паметта ми и от откъси при търсене, " +
		"не е извлечено от самия източник. Не го смятай за препис."

	// minExtractionRunes and minExtractionLines: an answer shorter or with less body than this
	// is talk about the work, however often it says "извличане".
	minExtractionRunes = 1000
	minExtractionLines = 4
)

var (
	// extractionKey: the marks of a summary of a source, in the words the model uses for it.
	extractionKey = regexp.MustCompile(`(?i)(?:ключови\s+точки|key\s+points|раздел\s*:|section\s*:|основно\s+откритие|основна\s+хипотеза)`)
	// extractionHeading: a heading that names a numbered source ("### Source 1: …", "### Източник 2: …").
	extractionHeading = regexp.MustCompile(`(?im)^#{1,4}\s*(?:source|източник)\s*\d`)
	// extractionDone: the assistant says it extracted something.
	extractionDone = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:извлекох|извлякох|extracted)(?:[^\p{L}]|$)`)
	// bodyLine: a line of a list or a heading, the shape of a delivered summary.
	bodyLine = regexp.MustCompile(`(?m)^\s*(?:[*\-•]\s+|\d+[.)]\s+|#{1,4}\s)`)
)

// DeliversExtraction tells whether an answer hands over what it says is taken out of a source:
// long, set out in lines, and marked as such (see the comment at the top of the file). A plain
// filter: a false alarm is a line under the answer. Meant for a turn that opened no source.
func DeliversExtraction(answer string) bool {
	if utf8.RuneCountInString(answer) < minExtractionRunes {
		return false
	}
	if len(bodyLine.FindAllStringIndex(answer, minExtractionLines)) < minExtractionLines {
		return false
	}
	return extractionKey.MatchString(answer) || extractionHeading.MatchString(answer) || extractionDone.MatchString(answer)
}
