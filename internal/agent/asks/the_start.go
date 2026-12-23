package asks

import "regexp"

// The start of a text he asks about: "Цитирай ми първото изречение", "как започва?", "какво пише в
// началото" (P190, 2026-12-23). Of an attached novel the parts nearest to the words were read, and the
// answer made up a first sentence. "От началото до края" is all of it, "в началото на годината" a time.
var (
	theStart = regexp.MustCompile(`(?i)(?:^|\P{L})(?:` +
		`(?:в|във|на|от)\s+(?:самото\s+)?начало(?:то)?(?:\s+(?:на\s+(?:книга|разказ|роман|текст|файл|документ|договор|писмо|стати|истори|него|нея)\p{L}*|му|ѝ|й|им)(?:\P{L}|$)|\s*[?.!,]|\s*$)|` +
		`(?:как|с\s+какво)\s+(?:се\s+)?(?:започва|почва)(?:\P{L}|$)|` +
		`първ(?:ото|ите|ия|ият|ата|о|и)\s+(?:\d+\s+|две\s+|два\s+|три\s+|няколко\s+)?(?:изречени[ея]|ред(?:а|ове)?|абзац\p{L}*|параграф\p{L}*|страниц[аи]|думи)(?:\P{L}|$)|` +
		`(?:at|in)\s+the\s+(?:very\s+)?beginning(?:\P{L}|$)|(?:the|its)\s+(?:opening|first)\s+(?:\w+\s+)?(?:lines?|sentences?|paragraphs?|pages?|words)(?:\P{L}|$)|` +
		`how\s+does\s+(?:\w+\s+){1,3}(?:begin|start)(?:\P{L}|$)` +
		`)`)
	notTheStart = regexp.MustCompile(`(?i)(?:^|\P{L})(?:от\s+(?:самото\s+)?начало\p{L}*\s+(?:\S+\s+){0,3}?до\s+кра|from\s+(?:the\s+)?(?:beginning|start)\s+to)`)
)

// ForTheStart tells whether a message asks what stands at the start of a text.
func ForTheStart(message string) bool {
	return theStart.MatchString(message) && !notTheStart.MatchString(message)
}
