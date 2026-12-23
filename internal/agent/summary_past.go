package agent

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The tense of what is over (P190, 2026-12-23). The model answers with the verb it reads: "планира да
// напазарува на 17.12.2026 (преди 26 дни)" was still "планираш… имаш време" a month later. So a point of
// the summary whose days are all over goes into the prompt in the past tense. Only the few verbs of a plan
// or of a passing state are changed: "има две котки" and "е учителка" are as true as they were.

var (
	pastWord = regexp.MustCompile(`\p{L}+`)
	// pastForms are the words that change wherever they stand. Whether his brother came is not known.
	pastForms = map[string]string{
		"планира": "планираше", "смята": "смяташе", "иска": "искаше", "трябва": "трябваше", "предстои": "предстоеше", "предстоят": "предстояха",
		"очаква": "очакваше", "чувства": "чувстваше", "притеснява": "притесняваше", "пътува": "пътуваше", "почива": "почиваше",
		"пристига": "трябваше да пристигне", "идва": "трябваше да дойде", "заминава": "трябваше да замине", "започва": "трябваше да започне",
	}
	// pastBefore are the words that change only before the words of their pattern.
	pastBefore = map[string]struct {
		next *regexp.Regexp
		past string
	}{
		"има":  {regexp.MustCompile(`(?i)^\s+(?:само\s+)?(?:\d+\s+|четири\s+|три\s+|два\s+)?(?:работни|почив|час(?:\P{L}|$)|среща|изпит|интервю|преглед|тренировка|гости|запазен)`), "имаше"},
		"няма": {regexp.MustCompile(`(?i)^\s+(?:да|време|час|среща)(?:\P{L}|$)`), "нямаше"},
		"е":    {regexp.MustCompile(`(?i)^\s+(?:много\s+|доста\s+|малко\s+)?(?:почив|уморен|изморен|изтощен|болен|болна|тъжен|зает|свободен|неразположен|ядосан|притеснен)`), "беше"},
	}
	// clitics stand between "ще" or "да" and its verb.
	clitics = map[string]bool{"се": true, "си": true, "го": true, "я": true, "ги": true, "му": true, "ѝ": true, "им": true, "ми": true, "не": true}
	// sinceDay: "от 01.12.2026 работи другаде" is of now.
	sinceDay = regexp.MustCompile(`(?i)(?:^|\P{L})от\s+\d{2}\.\d{2}\.\d{4}`)
)

// inPast is a point in the past tense.
func inPast(point string) string {
	if sinceDay.MatchString(point) {
		return point
	}
	var b strings.Builder
	last, verbNext := 0, false
	for _, at := range pastWord.FindAllStringIndex(point, -1) {
		word, rest := point[at[0]:at[1]], point[at[1]:]
		lower, out := strings.ToLower(word), ""
		switch {
		case verbNext:
			verbNext = clitics[lower]
		case lower == "ще":
			out, verbNext = "щеше да", true
		case lower == "да":
			verbNext = true
		case pastForms[lower] != "":
			out = pastForms[lower]
		default:
			if f, ok := pastBefore[lower]; ok && f.next.MatchString(rest) {
				out = f.past
			}
		}
		if out == "" {
			continue
		}
		if first, _ := utf8.DecodeRuneInString(word); unicode.IsUpper(first) {
			r, size := utf8.DecodeRuneInString(out)
			out = string(unicode.ToUpper(r)) + out[size:]
		}
		b.WriteString(point[last:at[0]] + out)
		last = at[1]
	}
	return b.String() + point[last:]
}
