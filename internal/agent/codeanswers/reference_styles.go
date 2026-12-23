package codeanswers

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The styles a list of references is written in (П190, 2026-12-23). Until then the title was known only in
// quotes or as the text of a link, as in the list of 2026-11-21; of 24 references in APA, Vancouver, IEEE,
// MLA, Chicago and the Bulgarian style 2 were read right, and the rest were looked for by a surname and a
// year. Here is where the title stands in each, and the numbers that name a work by themselves.

const (
	surname = `(?:(?:van|von|der|den|de|di|da|la|le|du|ван|фон|де)\s+)*\p{Lu}[\p{L}'’-]+`
	// etAl ends a list of authors that is cut.
	etAl = `(?:,?\s*(?:&\s*|and\s+)?(?:et\s+al\.?|и\s+др\.?|и\s+кол\.?|…|\.\.\.))?`
	year = `(?:19|20)\d\d`
	// withInitials is an author of APA and of the Bulgarian style: "Walker, M. P.", "Канеман, Д.".
	withInitials = surname + `,\s*\p{Lu}\.(?:[\s-]*\p{Lu}\.)*`
	// withLetters is an author of the Vancouver style: "Croft JB".
	withLetters = surname + `\s\p{Lu}{1,3}`
)

var (
	authorsBefore = []*regexp.Regexp{
		regexp.MustCompile(`^` + withInitials + `(?:\s*,?\s*(?:&\s*|and\s+|и\s+)?` + withInitials + `)*` + etAl),
		regexp.MustCompile(`^` + withLetters + `(?:,\s*` + withLetters + `)*` + etAl + `\.`),
		// MLA: "Kahneman, Daniel.", "Tversky, Amos, and Daniel Kahneman."
		regexp.MustCompile(`^` + surname + `,\s+\p{Lu}\p{Ll}+(?:\s+\p{Lu}\.)?(?:,\s+(?:and|&|и)\s+\p{Lu}[^.\d]{3,60})?` + etAl + `\.`),
	}
	// yearFirst is the year right after the authors: "(2009). ", "(2017, June). ", "1973. ".
	yearFirst = regexp.MustCompile(`^[\s.,:]*(?:\((` + year + `)[a-z]?(?:,[^)]{0,30})?\)|(` + year + `)[a-z]?[.:])[.,:]?\s*`)
	// yearOfIssue is the year of the Vancouver style: "Sleep. 2015;38(5)", "Lancet. 2016 Oct 22;388".
	yearOfIssue = regexp.MustCompile(`(` + year + `)(?:\s\p{L}{3}(?:\s\d{1,2})?)?;\s*\d`)
	// nameDashTitle is "Matthew Walker - Why We Sleep (2017)"; titleThenNames "Attention Is All You Need,
	// Vaswani et al., 2017" and "Momentum Crashes (Daniel & Moskowitz, 2016)".
	nameDashTitle  = regexp.MustCompile(`^(?:\p{Lu}[\p{L}.'’-]*\s+){1,3}\p{Lu}[\p{L}'’-]+\s+[-–—]\s+(.{4,200}?)\s*\((` + year + `)\)$`)
	titleThenNames = regexp.MustCompile(`^(.{8,200}?)(?:,\s+` + surname + `(?:\s+et\s+al\.?|\s+и\s+др\.?),?\s*\(?(` + year + `)\)?|\s*\(` + surname + `[^()\d]{0,80},\s*(` + year + `)\))$`)
	// numbersAfter are a volume and pages: the journal, not the title.
	numbersAfter = regexp.MustCompile(`,\s*\d`)

	// midSentence is a line cut before its sentence ends; the last word has no slash (a DOI, an address).
	midSentence = regexp.MustCompile(`(?:^|\s)[^\s/]*[\p{L},\-–&]$`)

	doiPattern   = regexp.MustCompile(`(?i)(?:^|[\s:/(])(10\.\d{4,9}/[^\s"“”<>|]+)`)
	arxivPattern = regexp.MustCompile(`(?i)\barxiv(?:\.org/(?:abs|pdf)/|\s*:\s*)(\d{4}\.\d{4,5})`)
)

// doiOf is the DOI a reference gives, in its text or its link, "".
func doiOf(text string) string {
	m := doiPattern.FindStringSubmatch(text)
	if m == nil {
		return ""
	}
	return strings.ToLower(strings.TrimRight(m[1], ".,;)]"))
}

// arxivLink is the address of the preprint whose number a reference gives, "".
func arxivLink(text string) string {
	if m := arxivPattern.FindStringSubmatch(text); m != nil {
		return "https://arxiv.org/abs/" + m[1]
	}
	return ""
}

// styledTitle is the title of a reference that has it neither in quotes nor in a link, and the year beside
// it; "" when the text is in none of the styles. A line needs a year: "Иванов, И. Купи хляб" has none.
func styledTitle(item string) (title, itsYear string) {
	if m := nameDashTitle.FindStringSubmatch(item); m != nil {
		return m[1], m[2]
	}
	if m := titleThenNames.FindStringSubmatch(item); m != nil && len(strings.Fields(m[1])) >= 2 && !surnameList.MatchString(m[1]) {
		return m[1], m[2] + m[3]
	}
	for _, authors := range authorsBefore {
		at := authors.FindStringIndex(item)
		if at == nil {
			continue
		}
		rest := item[at[1]:]
		if m := yearFirst.FindStringSubmatch(rest); m != nil {
			itsYear = m[1] + m[2]
			rest = rest[len(m[0]):]
		} else if m := yearOfIssue.FindStringSubmatch(rest); m != nil {
			itsYear = m[1]
		} else if !entryYear.MatchString(rest) {
			return "", ""
		}
		return firstSentence(strings.TrimLeft(rest, " .,:")), itsYear
	}
	return "", ""
}

// firstSentence is the text up to its first full stop, which ends the title in every style; a question mark
// ends it only when the journal follows ("Overnight therapy? The role of sleep in emotional brain
// processing. Psychological Bulletin, 135(5)").
func firstSentence(rest string) string {
	end := len(rest)
	for i := 0; i+1 < len(rest); i++ {
		if strings.HasPrefix(rest[i:], " //") || strings.HasPrefix(rest[i:], " [") {
			end = i
			break
		}
		if rest[i] != '.' || rest[i+1] != ' ' {
			continue
		}
		before, _ := utf8.DecodeLastRuneInString(rest[:i])
		if words := strings.Fields(rest[:i]); unicode.IsUpper(before) && len(words) > 0 && utf8.RuneCountInString(words[len(words)-1]) <= 3 && strings.Contains(words[len(words)-1], ".") {
			continue // "in the U.S. population"
		}
		end = i
		break
	}
	title := rest[:end]
	if at := numbersAfter.FindStringIndex(title); at != nil {
		if q := strings.LastIndexAny(title[:at[0]], "?!"); q > 0 {
			title = title[:q+1]
		}
	}
	return strings.TrimSpace(title)
}

// joinWrapped joins the lines of a numbered list that a PDF or an e-mail has cut: an entry is over 40
// letters long and ends in the middle of a sentence - in a letter, a comma or a dash, not in a number or in a
// DOI, which end an entry -, and the next line has no number of its own.
func joinWrapped(lines []string) []string {
	var out []string
	numbered := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if n := len(out); n > 0 && numbered && trimmed != "" && !listBullet.MatchString(line) {
			last := strings.TrimSpace(out[n-1])
			if utf8.RuneCountInString(last) > 40 && midSentence.MatchString(last) && utf8.RuneCountInString(last+trimmed) <= maxReferenceRunes {
				if strings.HasSuffix(last, "-") {
					last = strings.TrimSuffix(last, "-")
				} else {
					last += " "
				}
				out[n-1] = last + trimmed
				continue
			}
		}
		numbered = listBullet.MatchString(line)
		out = append(out, line)
	}
	return out
}
