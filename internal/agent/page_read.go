package agent

import (
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/webfetch"
)

// A message with a link reads the page before anything is said about it. It began on 2026-11-28 with a
// link and a word or two ("ето статия: <линк>"): in the live check of that day the answer was an opinion
// of the article with no tool called, on a subject the article is not about. The review of the tools
// (P176, 2026-12-22, go-monolith-backups\measurements\p176_tools_2026-12-22) found the same for every
// other wording: "вярно ли е това, което твърдят тук: <линк>" 0 of 3 read and "Прочетох статията…" as the
// answer, "сравни тези две страници" 1 of 3, and twice a made-up summary of an unread article saved into a
// file. So the words are no longer what decides, the link is: the code opens the page itself
// (given_calls.go), with the address as the person wrote it - twice the model changed a letter in it.
//
// Not opened: a link for the library or for a file (they have their tools), a question about the links
// themselves, a task over many items, a link to be remembered or kept - and one that may do something
// when it is opened, or that he asks whether to open (riskyPath, linkSafetyWords).

const (
	// maxPageAskRunes: a longer text around the link is a pasted text or a request of its own.
	maxPageAskRunes = 400
	// maxGivenPages: more links than these are a task over many items (task_run.go).
	maxGivenPages = 3
	// maxPageAgainRunes: "а какво пише в края на страницата?" is short.
	maxPageAgainRunes = 200
	// pageAgainMessages is how many messages of the person back a page is still the one spoken of.
	pageAgainMessages = 3
)

var (
	// bareAddress is an address without its http: "виж plato.stanford.edu/entries/stoicism". It has a
	// path, or begins with www: "go.dev" and "main.go" alone are words.
	bareAddress = regexp.MustCompile(`(?i)(?:^|[\s(„"«])((?:www\.(?:[a-z0-9-]+\.)+[a-z]{2,}|(?:[a-z0-9-]+\.)+(?:bg|com|org|net|eu|edu|gov|info|io|dev|uk|de|fr|it|es|ru|tv|app|ai|me))/[^\s<>"'` + "`" + `\]]*|www\.(?:[a-z0-9-]+\.)+[a-z]{2,})`)
	// linkSafetyWords: he asks whether the link is safe or should be opened at all.
	linkSafetyWords = regexp.MustCompile(`(?i)(?:безопас|измам|фишинг|вирус|опасн|съмнител|подозрител|да\s+(?:го\s+|я\s+)?(?:отворя|натисна|цъкна|кликна)|не\s+(?:го\s+|я\s+)?(?:отваряй|чети)|\bsafe\b|\bscam\b|phishing|\bvirus|should\s+i\s+(?:open|click))`)
	// linkFromOthers: the link came in a message of somebody else, and linkTrustWords: whether the site is to be
	// believed. "Дойде ми SMS с https://… какво да правя?" was opened by the code (P190, 2026-12-23). linkToRead:
	// he wants what is written there all the same.
	linkFromOthers = regexp.MustCompile(`(?i)(?:^|\P{L})(?:пратиха|изпратиха|прати(?:л|ли)\s+(?:са\s+)?ми|получих|дойде|дойдоха|sms|смс|есемес\p{L}*|имейл\p{L}*|мейл\p{L}*|e-?mail|непознат\p{L}*|(?:пише|писа|пишат)\s+ми|ми\s+(?:пише|писа|прати)\s+(?:някой|непозн\p{L}*)|(?:да|ако)\s+(?:вляза|влизам|влеза)|(?:they|someone|somebody)\s+sent|i\s+(?:got|received))(?:\P{L}|$)`)
	linkTrustWords = regexp.MustCompile(`(?i)(?:^|\P{L})(?:(?:вярва|довер|разчита)\p{L}*\s+(?:на\s+)?(?:\p{L}+\s+)?(?:сайт|линк|магазин|страница)\p{L}*|(?:сайт|линк|магазин|страница)\p{L}*\s+(?:\p{L}+\s+)?(?:истинск|фалшив|легитим|надежд|сигур)\p{L}*|` +
		`(?:истинск|фалшив|легитим|надежд|сигур)\p{L}*\s+(?:\p{L}+\s+)?ли\s+е|legit(?:imate)?|trustworthy|fake|trust\s+(?:this|that|the))(?:\P{L}|$)`)
	linkToRead = regexp.MustCompile(`(?i)(?:^|\P{L})(?:прочет\p{L}*|чета|обобщ\p{L}*|резюм\p{L}*|преведи|разкажи|какво\s+(?:пише|казва|твърди)|за\s+какво\s+(?:е|става|се)|стати\p{L}*|новина\p{L}*|рецепт\p{L}*|видео\p{L}*|книга\p{L}*|read|summari[sz]e|translate|article|news|recipe|what\s+does\s+it\s+say)(?:\P{L}|$)`)
	// riskyPath and riskyQuery: an address that may do something by being opened, or that holds a key: a
	// confirmation, a reset of a password, an unsubscription, a sign-in. A part of the path counts whole
	// ("/docs/git-reset" is a page to read).
	riskyPath  = regexp.MustCompile(`(?i)/(?:unsubscribe|opt-?out|confirm(?:ation)?|verify|verification|activate|activation|reset|reset-password|password-reset|logout|signout|log-out|sign-out|login|signin|magic|magic-link|invite|delete|cancel)(?:/|$)`)
	riskyQuery = regexp.MustCompile(`(?i)(?:^|[&;])(?:[a-z_-]*token|[a-z_-]*key|sig|signature|otp|code|auth|password|pwd|secret|confirm|verify|invite|unsubscribe|action)=`)

	// severalPagesAsk: two or three links are read when he asks something of them. A bare list ("ето
	// източниците: …") is the material of a task.
	severalPagesAsk = regexp.MustCompile(`(?i)(?:\?|(?:^|\P{L})(?:сравни|сравнение|разлик\p{L}*|прилик\p{L}*|прочети|виж|погледни|разгледай|обобщи|какво\s+(?:мислиш|пише|казват)|compare|difference|read|look|summari[sz]e)(?:\P{L}|$))`)

	// pageAgainWords: the page of the messages before is spoken of again.
	pageAgainWords = regexp.MustCompile(`(?i)(?:^|\P{L})(?:страницата|статията|линка|линкът|сайта|сайтът|(?:the|that|this)\s+(?:page|article|link|site))(?:\P{L}|$)`)
	// pageAgainAsk: a request to read it.
	pageAgainAsk = regexp.MustCompile(`(?i)(?:^|\P{L})(?:прочети|прочетеш|отвори|виж|погледни|разгледай|обобщи|резюмирай|преведи|разкажи|кажи|read|open|look|check|summari[sz]e|translate|tell)(?:\P{L}|$)`)
	// pageAgainIt: "прочети я ти сега", "обобщи я", "какво пише там".
	pageAgainIt = regexp.MustCompile(`(?i)(?:^|\P{L})(?:(?:прочети|прочетеш|отвори|разгледай|обобщи|резюмирай|преведи)\s+(?:ми\s+)?(?:я|го|ги)|какво\s+(?:още\s+)?(?:пише|пишат|казва|казват|твърдят)\s+(?:там|вътре|в\s+нея|в\s+него|в\s+тях)|(?:read|open|summari[sz]e|translate)\s+(?:it|them))(?:\P{L}|$)`)
)

// asksAboutPage tells whether the first step of a message is to read the pages it links to.
func asksAboutPage(message string) bool { return len(pagesToRead(message)) > 0 }

// linksOf are the addresses in a message, the ones without http too, each once.
func linksOf(message string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(u string) {
		if k := asks.URLKey(u); k != "" && !seen[k] {
			seen[k] = true
			out = append(out, u)
		}
	}
	for _, u := range asks.URLs(message) {
		add(u)
	}
	for _, m := range bareAddress.FindAllStringSubmatch(asks.URLPattern.ReplaceAllString(message, " "), -1) {
		if u := asks.TrimURLEnd(m[1]); u != "" {
			add("https://" + u)
		}
	}
	return out
}

// withoutLinks is a message without the addresses in it.
func withoutLinks(message string) string {
	message = asks.URLPattern.ReplaceAllString(message, " ")
	return strings.TrimSpace(bareAddress.ReplaceAllString(message, " "))
}

// pagesToRead are the links of a message that are read before the answer, nil for none.
func pagesToRead(message string) []string {
	message = strings.TrimSpace(withoutClosingNote(message))
	links := linksOf(message)
	if len(links) == 0 || len(links) > maxGivenPages {
		return nil
	}
	bare := withoutLinks(message)
	if utf8.RuneCountInString(bare) > maxPageAskRunes || (len(links) > 1 && !severalPagesAsk.MatchString(bare)) {
		return nil
	}
	if asksToAddToLibrary(message) || asksToSavePage(message) || asks.AboutLinks(message) || asks.ForManySteps(bare) ||
		asksToRemember(bare) || linkInDoubt(bare) {
		return nil
	}
	// "Запази ми този линк": the link itself. A text about the page ("направи резюме и го запиши") and a
	// question whether to add it need the page.
	if asks.HasAddWord(bare) && !pageOwnText.MatchString(bare) && !asks.WhetherToAdd(bare) {
		return nil
	}
	return readable(links)
}

// readable are the links that may be opened without asking: public addresses that only show something.
func readable(links []string) []string {
	var out []string
	for _, link := range links {
		if riskyLink(link) {
			continue
		}
		if _, err := webfetch.ValidateURL(link); err != nil {
			continue
		}
		out = append(out, link)
	}
	return out
}

// linkInDoubt tells whether the words around a link ask if it is safe, or say that it came from somebody
// else and not to read what is there. words is the message without its links.
func linkInDoubt(words string) bool {
	return linkSafetyWords.MatchString(words) ||
		(linkFromOthers.MatchString(words) || linkTrustWords.MatchString(words)) && !linkToRead.MatchString(words)
}

// riskyLink tells whether opening an address may do something, or whether it holds a key.
func riskyLink(link string) bool {
	u, err := url.Parse(link)
	return err != nil || u.User != nil || riskyPath.MatchString(u.EscapedPath()) || riskyQuery.MatchString(u.RawQuery)
}

// earlierLinks are the links of the last message of the person that had any, among the
// pageAgainMessages before the last one; nil for none. history ends with the message of the turn.
func earlierLinks(history []openai.ChatCompletionMessage) []string {
	seen := -1 // the message of the turn
	for i := len(history) - 1; i >= 0 && seen < pageAgainMessages; i-- {
		if history[i].Role != openai.ChatMessageRoleUser {
			continue
		}
		if seen++; seen == 0 {
			continue
		}
		if links := linksOf(withoutClosingNote(history[i].Content)); len(links) > 0 {
			return links
		}
	}
	return nil
}

// pagesToReadAgain are the pages of a message before, when this one asks about them and has no link of
// its own: "прочети я ти сега и ми кажи най-важното", "а какво пише в последния раздел на страницата?".
// The history keeps what she said of a page, not its text, so the second question was answered from
// thin air 5 times of 6. named: the page is named in words; without it, "я" may be a file of the
// conversation, so attached files leave it to them.
func pagesToReadAgain(message string, history []openai.ChatCompletionMessage, hasFiles bool) []string {
	message = strings.TrimSpace(withoutClosingNote(message))
	if message == "" || utf8.RuneCountInString(message) > maxPageAgainRunes || len(linksOf(message)) > 0 {
		return nil
	}
	named := pageAgainWords.MatchString(message) && (strings.Contains(message, "?") || pageAgainAsk.MatchString(message))
	if !named && (hasFiles || !pageAgainIt.MatchString(message)) {
		return nil
	}
	if asks.ForManySteps(message) || asks.ToRemoveFile(message) || asks.MentionsFileName(message) ||
		asksToAddEarlier(message) || asksToSaveEarlier(message) || linkSafetyWords.MatchString(message) {
		return nil
	}
	links := earlierLinks(history)
	if len(links) > maxGivenPages {
		return nil
	}
	return readable(links)
}
