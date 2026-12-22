package asks

import "regexp"

// The end of a text he asks about: "какво пише в края на файла", "последния раздел на страницата", "как
// завършва" (P176, package E, 2026-12-22). A long page or file is then read from its end. "До края" is
// all of it, "накрая ми кажи" is about the answer, "последния път" about him.
var (
	theEnd = regexp.MustCompile(`(?i)(?:^|\P{L})(?:` +
		`(?:в|във|към|на|от)\s+(?:самия\s+)?кра(?:я|ят|й)(?:\s+(?:на|му|ѝ|й|им)(?:\P{L}|$)|\s*[?.!,]|\s*$)|` +
		`(?:какво|как|с\s+какво)\s+(?:(?:пише|има|казва|става|гласи|е|се\s+казва|съм\s+писал\p{L}*|сме\s+писали|съм\s+записал\p{L}*)\s+)?(?:най-)?(?:накрая|отдолу)|` +
		`(?:пише|има|казва|стои|записано)\s+(?:чак\s+)?най-(?:накрая|отдолу)|` +
		`последн(?:ия|ият|ата|ото|ите|о|а|и|ия\s+му|ата\s+му)\s+(?:\p{L}+\s+|\d+\s+)?(?:ден|дни|дена|ред|реда|редове|раздел\p{L}*|абзац\p{L}*|част|части|глав[аи]|запис|записа|записи|записан\p{L}*|точк[аи]|параграф\p{L}*|изречени[ея]|страниц[аи]|бележк[аи]|секци[яи]|неща|думи|the)(?:\P{L}|$)|` +
		`(?:как|с\s+какво)\s+(?:завършва|свършва|приключва)|` +
		`(?:at|near|in)\s+the\s+(?:very\s+)?end(?:\s+of)?(?:\P{L}|$)|` +
		`the\s+end\s+of\s+(?:the|this|that)|` +
		`(?:the|its)\s+last\s+(?:\w+\s+)?(?:days?|lines?|sections?|paragraphs?|parts?|chapters?|entry|entries|pages?|sentences?|points?|words)(?:\P{L}|$)|` +
		`how\s+does\s+(?:\w+\s+){1,3}end(?:\P{L}|$)` +
		`)`)
	notTheEnd = regexp.MustCompile(`(?i)(?:^|\P{L})(?:края\s+на\s+краищата|(?:от|от\s+самото)\s+начало\p{L}*\s+до\s+кра|до\s+кра(?:я|й)|from\s+(?:the\s+)?(?:beginning|start)\s+to)`)
)

// ForTheEnd tells whether a message asks what stands at the end of a text.
func ForTheEnd(message string) bool {
	return theEnd.MatchString(message) && !notTheEnd.MatchString(message)
}
