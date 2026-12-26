package codeanswers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/taskplan"
	"go-monolith/internal/taskrun"
	"go-monolith/internal/textutil"
	"go-monolith/internal/webfetch"
	"go-monolith/metrics"
)

// A research on the internet into one file is walked by the server (plan П55, phase 3, recipe Р2;
// 2026-11-28). In Telegram on 2026-11-24 the owner asked "Опитай да направиш справочник … който би
// послужил за изграждане на успешен OCR проект", then "От интернет имах предвид да,започни": the
// model answered "ще изготвя този справочник", and nothing was made. Replayed on the live backend of
// 2026-11-28 three times: no page read, no file; twice the guide was written in the chat from the
// snippets of the search, once with "Създадох справочник" and no file.
//
// Now such a message is answered by the code: the local model only reads the subject and the search
// from the request (a short call of its own, as for the reminders), the code searches, keeps the
// first pages that can be read as text (a video or a social network cannot), and proposes them;
// the person's yes starts the walk (taskrun/research.go): each page is read from this machine, its
// notes on the subject are a section of ONE file with its address. The addresses come from the
// search, not from the person: they are shown in the proposal and none is opened before the yes
// (the rule the owner approved for Р3 on 2026-11-28).
//
// The words below only tell when to ask: whether it is such a request the same call of the model says
// (P190, 2026-12-23). The words alone missed 5 requests of 14 said in another way ("изрови от интернет
// материали за стоицизма и ми сглоби справочник") and took 7 other messages of 7 ("колега прочете в
// интернет ръководство и направи беля"); with the model 32 of 32 were right, 0.8 s each.

var (
	// researchPlace: the internet, or what is found there.
	researchPlace = regexp.MustCompile(`(?i)(?:^|\P{L})(?:стати[яи]\p{L}*|сайт\p{L}*|материал\p{L}*|articles?|websites?)(?:\P{L}|$)`)
	// researchProduct: what is to be made of the pages - a guide, notes, a review, a file.
	researchProduct = regexp.MustCompile(`(?i)(?:^|\P{L})(?:справочни\p{L}*|наръчни\p{L}*|ръководств\p{L}*|обзор\p{L}*|бележк\p{L}*|доклад\p{L}*|` +
		`файл\p{L}*|документ\p{L}*|резюме\p{L}*|обобщени\p{L}*|конспект\p{L}*|reference|handbook|guide|notes|report|file|document|summary)(?:\P{L}|$)`)
	// researchVerb: it is to be made, not read: "направи", "състави", "запиши".
	researchVerb = regexp.MustCompile(`(?i)(?:^|\P{L})(?:направ|създа|състав|изготв|подготв|запиш|напиш|събер|оформ|сглоб|искам|трябва\s+ми|` +
		`make|create|write|compile|prepare|want|need|put\s+together)\p{L}*`)
	// researchLibrary: the library or the books are named - a question to them (books_web.go) or an add.
	researchLibrary = regexp.MustCompile(`(?i)библиотек|книгите|документите|\blibrary\b|\bbooks\b`)
)

const (
	// maxResearchFollowUpRunes: "от интернет имах предвид, започни" says only where to look; the
	// request is the message before it.
	maxResearchFollowUpRunes = 80
	// researchReadTimeout bounds the call of the model that reads the request.
	researchReadTimeout = 60 * time.Second
	// maxResearchQueryRunes and maxResearchTopicRunes bound what the model reads from the request.
	maxResearchQueryRunes = 100
	maxResearchTopicRunes = 60
)

// mayAskForResearch tells whether a message has the words of a request for a file made from pages of the
// internet: "намери в интернет статии за OCR и направи справочник във файл". previous is the person's
// message before it: "от интернет имах предвид, започни" after "направи справочник за OCR проект" is one too.
func mayAskForResearch(message, previous string) bool {
	m := strings.TrimSpace(message)
	if m == "" || asks.URLPattern.MatchString(m) || utf8.RuneCountInString(m) > asks.MaxQuestionRunes || researchLibrary.MatchString(m) {
		return false
	}
	web := asks.WebPlace.MatchString(m)
	if (web || researchPlace.MatchString(m)) && researchProduct.MatchString(m) && researchVerb.MatchString(m) {
		return true
	}
	if !web {
		return false
	}
	p := strings.TrimSpace(previous)
	return utf8.RuneCountInString(m) <= maxResearchFollowUpRunes && p != "" && !asks.URLPattern.MatchString(p) &&
		utf8.RuneCountInString(p) <= asks.MaxQuestionRunes && !researchLibrary.MatchString(p) &&
		researchProduct.MatchString(p) && researchVerb.MatchString(p)
}

// previousUserMessage is the person's message before the newest one in the history (the newest is the
// message of the turn), "" when there is none.
func previousUserMessage(history []openai.ChatCompletionMessage) string {
	seen := false
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Role != openai.ChatMessageRoleUser {
			continue
		}
		if seen {
			return history[i].Content
		}
		seen = true
	}
	return ""
}

// researchFields are what the model reads in a message with the words of a research.
type researchFields struct {
	// Wanted is wantedGuide when the person asks for it.
	Wanted string `json:"wanted"`
	Topic  string `json:"topic"`
	// Pages is inBulgarian when the pages to look for are in Bulgarian.
	Pages string `json:"pages"`
	Query string `json:"query"`
}

const (
	wantedGuide = "guide"
	inBulgarian = "bulgarian"
)

// searchText is what the search gets. For a query in Bulgarian it gives pages in the languages it likes:
// seven such queries gave 36 % Bulgarian pages (tomatoes on a balcony: nine German of ten, an air
// conditioner: none but Russian and the like), and with "на български" at the end 86 % (2026-12-23).
func (f researchFields) searchText() string {
	if f.Pages != inBulgarian || strings.Contains(strings.ToLower(f.Query), "българ") {
		return f.Query
	}
	return f.Query + " на български"
}

const researchReadPrompt = `You read a person's message to an assistant and decide whether they ask it to go through pages of the internet on a subject and make a guide (a file of notes) from them. Fill in four fields. Answer with the JSON only.
- wanted: "guide" when the person asks the assistant to do this now: pages, articles or information from the internet on a subject, put into a file, a guide, notes or a document. "other" for everything else: one fact to look up and write down (a price, the weather, an hour, a result), a question whether something exists or is true, a summary to be told in the chat, a story of what somebody did or read, a file the person made, only a link to something that exists.
- topic: the subject of the guide in Bulgarian, 2 to 6 words, the way a title of a file names it: "изграждане на OCR система", "стоицизъм и тревожност", "грижа за орхидеи". No verbs of the request ("намери", "направи", "опитай"). Empty for "other".
- pages: the language of the pages to look for. "bulgarian" for everyday life (home, garden, plants, cooking, pets, car, shopping) and for everything that differs by country (documents, law, taxes, receipts, guarantees, rent, prices, services). "english" for programming, technology, science, health, sport, philosophy and history.
- query: what to type into a web search engine to find good free articles, tutorials and examples on the subject, at most 100 characters, in the language of "pages". Empty for "other".
The earlier messages may hold the subject when the last one only says where to look ("от интернет имах предвид").`

// researchSchema has the fields in the order the model fills them in: first what is wanted. (A map
// would put them in the order of the alphabet, the decision last.)
//
// The language of the pages is a field only so that it is decided before the query is written. Told in
// the line of the query, for a receipt, tomatoes on a balcony or how to clean an air conditioner the
// search was in English 22 times of 22, and the notes had the mistakes of the model's translation; as a
// field before it, in Bulgarian 26 of 26 (2026-12-23).
func researchSchema() json.RawMessage {
	return json.RawMessage(fmt.Sprintf(`{"type": "object", "properties": {"wanted": {"type": "string", "enum": [%q, "other"]}, `+
		`"topic": {"type": "string", "maxLength": %d}, "pages": {"type": "string", "enum": [%q, "english"]}, "query": {"type": "string", "maxLength": %d}}, `+
		`"required": ["wanted", "topic", "pages", "query"], "additionalProperties": false}`, wantedGuide, maxResearchTopicRunes, inBulgarian, maxResearchQueryRunes))
}

// readResearch asks the local model whether a message is a request for a research, and for its subject
// and its search; earlier are the person's messages before it (the oldest first).
func (a *Answers) readResearch(ctx context.Context, message string, earlier []string) (researchFields, error) {
	messages := []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleSystem, Content: researchReadPrompt}}
	for _, e := range earlier {
		messages = append(messages, openai.ChatCompletionMessage{Role: openai.ChatMessageRoleUser, Content: textutil.Fit(e, asks.MaxQuestionRunes)})
	}
	messages = append(messages, openai.ChatCompletionMessage{Role: openai.ChatMessageRoleUser, Content: message})
	reqCtx, cancel := context.WithTimeout(ctx, researchReadTimeout)
	defer cancel()
	resp, err := a.LLM.ChatWithJSONSchema(reqCtx, openai.ChatCompletionRequest{
		Messages: messages,
		//lint:ignore SA1019 llama-server reads max_tokens; max_completion_tokens is OpenAI's own name.
		MaxTokens:   200,
		Temperature: 0.1,
	}, researchSchema())
	if err != nil {
		return researchFields{}, err
	}
	if len(resp.Choices) == 0 {
		return researchFields{}, errors.New("the model gave no answer")
	}
	content := textutil.StripCodeFence(resp.Choices[0].Message.Content)
	var f researchFields
	if err := json.Unmarshal([]byte(content), &f); err != nil {
		return researchFields{}, fmt.Errorf("the answer is not the JSON asked for (%d characters): %w", len(content), err)
	}
	f.Topic = strings.Trim(strings.Join(strings.Fields(f.Topic), " "), " .,;:!?\"„“")
	f.Query = strings.Join(strings.Fields(f.Query), " ")
	return f, nil
}

// WebHit is one result of a search; Text is its summary or snippet.
type WebHit = taskrun.WebHit

// webSearcher searches the internet for the code (DefaultToolRegistry) and reads a page.
type webSearcher interface {
	CanResearch() bool
	SearchWeb(ctx context.Context, query string) ([]WebHit, error)
}

// noTextHosts are sites whose pages give no text to a program: videos, social networks, a login.
var noTextHosts = []string{"youtube.com", "youtu.be", "vimeo.com", "tiktok.com", "facebook.com", "instagram.com",
	"x.com", "twitter.com", "linkedin.com", "pinterest.com", "reddit.com", "quora.com"}

// maxSparePages is how many pages wait in case one of the chosen gives nothing.
const maxSparePages = 3

// enoughPages in Bulgarian and English make a guide by themselves: a page in another language is taken only
// when there are fewer. The local model translates, and its translation is where the mistakes are.
const enoughPages = 3

// researchPages are the results of a search a research reads, at most taskrun.MaxResearchPages, and the
// ones it tries when one of them gives nothing (spare). Only an address that may be fetched, one a title
// (the same article on two sites), none of a site without text and none whose title is in a script the
// person does not read. First come the pages in Bulgarian and English, then the PDFs, then the other
// languages; when Bulgarian pages were looked for, the English ones are after them (researchRank). In each the order is the one of the search, and a second page of a site
// comes after the first one of every other; a page in another language is taken only when there are fewer
// than enoughPages of the rest. The part of an
// address after "#" is dropped: the search adds "#1" to some, and a page has no such part.
//
// Until 2026-12-23 it was the first five as they came (P190): the guide about gout had a page in Russian
// and the same page in English, the one about PostgreSQL took a manual of 2003, and a page that did not
// open left the guide shorter while five other results were not looked at.
//
// On 2026-11-28 the search for "OCR project examples architecture tutorials best practices" gave,
// among its first five, the same article in Chinese on two sites, and a page with an Arabic title.
func researchPages(hits []WebHit, bulgarian bool) (pages, spare []WebHit) {
	var usable []WebHit
	titles, links := map[string]bool{}, map[string]bool{}
	for _, h := range hits {
		if _, err := webfetch.ValidateURL(h.Link); err != nil {
			continue
		}
		u, err := url.Parse(h.Link)
		if err != nil {
			continue
		}
		host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
		title := strings.ToLower(strings.Join(strings.Fields(h.Title), " "))
		// Two passages of one document are two results: only the part after "#" differs.
		u.Fragment, u.RawFragment = "", ""
		h.Link = u.String()
		if noTextHost(host) || (title != "" && titles[title]) || links[h.Link] || foreignScript(h.Title) || foreignScript(h.Text) {
			continue
		}
		if title != "" {
			titles[title] = true
		}
		links[h.Link] = true
		h.Title = siteNoise.ReplaceAllString(h.Title, "")
		usable = append(usable, h)
	}
	slices.SortStableFunc(usable, func(a, b WebHit) int { return researchRank(a, bulgarian) - researchRank(b, bulgarian) })
	var again, other []WebHit
	sites := map[string]int{}
	for _, h := range usable {
		host := strings.TrimPrefix(strings.ToLower(asks.HostOf(h.Link)), "www.")
		switch sites[host]++; {
		case sites[host] == 1 && researchRank(h, bulgarian) == rankOther:
			other = append(other, h)
		case sites[host] == 1:
			pages = append(pages, h)
		case sites[host] == 2 && researchRank(h, bulgarian) != rankOther:
			again = append(again, h)
		}
	}
	if pages = append(pages, again...); len(pages) < enoughPages {
		pages = append(pages, other...)
	}
	n := min(len(pages), taskrun.MaxResearchPages)
	return pages[:n], pages[n:min(len(pages), n+maxSparePages)]
}

// PagesToRead are the results of a search in Bulgarian worth reading, the best first (researchPages).
func PagesToRead(hits []WebHit) []WebHit {
	pages, spare := researchPages(hits, true)
	return append(pages, spare...)
}

// The place of a result by its kind: a page, a PDF - a law, a manual, a scan -, one in English when the
// Bulgarian ones were looked for, and another language than these two.
const (
	rankPage = iota
	rankPDF
	rankEnglish
	rankOther
)

func researchRank(h WebHit, bulgarian bool) int {
	text := h.Title + " " + h.Text
	if otherLanguage(text) {
		return rankOther
	}
	if cyrillic, latin := lettersOf(text); bulgarian && cyrillic < latin {
		return rankEnglish
	}
	if u, err := url.Parse(h.Link); err == nil && strings.HasSuffix(strings.ToLower(u.Path), ".pdf") {
		return rankPDF
	}
	return rankPage
}

// lettersOf counts the letters of a text by alphabet.
func lettersOf(text string) (cyrillic, latin int) {
	for _, r := range text {
		switch {
		case unicode.Is(unicode.Cyrillic, r):
			cyrillic++
		case unicode.Is(unicode.Latin, r):
			latin++
		}
	}
	return cyrillic, latin
}

// englishWords are in every few sentences of English and are no words of its neighbours.
var englishWords = regexp.MustCompile(`(?i)(?:^|\P{L})(?:the|and|of|to|with|your|you|for|is|are|how)(?:\P{L}|$)`)

// otherLanguage tells whether a title and a snippet are in another language than Bulgarian and English:
// by the letters these two do not have - ы, э, ё of Russian, і, ї of Ukrainian, ј, њ of Serbian, ѓ, ќ of
// Macedonian, and the Latin letters with marks (one or two of them are a name: "Müller", "café") -, or, for
// a longer text in Latin letters, by having no more than one of the most common words of English: German
// has few marks.
func otherLanguage(text string) bool {
	cyrillic, marked := 0, 0
	for _, r := range strings.ToLower(text) {
		switch {
		case strings.ContainsRune("ыэёіїєјњљћђѓќѕ", r):
			cyrillic++
		case r >= 'à' && r <= 'ɏ' && unicode.IsLetter(r), r >= 'Ḁ' && r <= 'ỿ':
			marked++
		}
	}
	if cyrillic >= 2 || marked >= 8 {
		return true
	}
	theirs, latin := lettersOf(text)
	return latin > theirs && len(strings.Fields(text)) >= 15 && len(englishWords.FindAllString(text, 2)) < 2
}

// siteNoise is what a site puts around the title the search gives: "… · GitHub - Skip to content",
// "title: Postgres indexes".
var siteNoise = regexp.MustCompile(`(?i)\s*[-–|·]\s*skip\s+to\s+(?:main\s+)?content\s*$|^\s*title:\s*`)

// foreignScript tells whether a title is mostly in a script other than Latin, Cyrillic or Greek:
// Chinese, Japanese, Korean, Arabic, Hebrew, Thai, Devanagari. Its page is no source the person reads.
func foreignScript(title string) bool {
	letters, foreign := 0, 0
	for _, r := range title {
		if !unicode.IsLetter(r) {
			continue
		}
		letters++
		if !unicode.In(r, unicode.Latin, unicode.Cyrillic, unicode.Greek) {
			foreign++
		}
	}
	return letters > 0 && foreign*10 >= letters*3
}

func noTextHost(host string) bool {
	for _, h := range noTextHosts {
		if host == h || strings.HasSuffix(host, "."+h) {
			return true
		}
	}
	return false
}

// researchAnswer is the answer of the code to a request for a research on the internet: the proposal,
// or why there is none; "" when the message is no such request or the server cannot walk it.
func (a *Answers) researchAnswer(ctx context.Context, userID uuid.UUID, session, message string, history []openai.ChatCompletionMessage) string {
	if a.RunPlans == nil {
		return ""
	}
	previous := previousUserMessage(history)
	if !mayAskForResearch(message, previous) {
		return ""
	}
	searcher, ok := a.Tools.(webSearcher)
	if !ok || !searcher.CanResearch() {
		return ""
	}
	var earlier []string
	if previous != "" {
		earlier = append(earlier, previous)
	}
	fields, err := a.readResearch(ctx, message, earlier)
	if err == nil && fields.Wanted != wantedGuide {
		slog.InfoContext(ctx, "the words of a research, but none is asked for; the model answers")
		return ""
	}
	if err != nil || fields.Topic == "" || fields.Query == "" {
		slog.WarnContext(ctx, "the request of a research could not be read; the model answers", "err", err)
		return ""
	}
	hits, err := searcher.SearchWeb(ctx, fields.searchText())
	if err != nil {
		slog.WarnContext(ctx, "the search of a research failed; the model answers", "err", err)
		return ""
	}
	pages, spare := researchPages(hits, fields.Pages == inBulgarian)
	if len(pages) == 0 {
		metrics.TaskRuns.WithLabelValues(taskrun.KindResearch, "no_documents").Inc()
		return fmt.Sprintf("Потърсих в интернет „%s“, но не намерих страници, които мога да прочета като текст (видео и социални мрежи не стават). "+
			"Опиши темата с други думи и пак ще потърся.", fields.Query)
	}
	steps := make([]taskplan.Step, 0, len(pages))
	for _, h := range pages {
		steps = append(steps, taskplan.Step{ID: len(steps) + 1, Text: hitName(h), Link: h.Link, About: fields.Topic, Query: fields.Query, Status: taskplan.StepPending})
	}
	// The spare pages wait at the first step, for whichever step needs one (taskrun/research.go).
	for _, h := range spare {
		steps[0].Also = append(steps[0].Also, h.Link)
	}
	if _, err := a.RunPlans.Propose(ctx, userID, session, taskrun.KindResearch, researchGoal(fields.Topic), steps); err != nil {
		slog.WarnContext(ctx, "could not store the proposed research; the model answers", "err", err)
		return ""
	}
	metrics.TaskRuns.WithLabelValues(taskrun.KindResearch, "proposed").Inc()
	// The "да" that follows is for the research, not for a bill or a reminder that waited.
	a.DropOtherProposals(ctx, userID, session, ProposalTask)
	text := researchProposalText(fields, pages, spare)
	if paid, ok := a.Runner.(interface{ PaidGuides() bool }); ok && paid.PaidGuides() {
		text = strings.Replace(text, "\n\nДа започна ли?", " Пише го DeepSeek (платеният модел): при него отиват само темата и текстът на страниците, около 1-2 цента.\n\nДа започна ли?", 1)
	}
	return text
}

// hitName is how a page found by the search is named in a list: its title, else its host. The search
// gives a piece of the text of a law as its title, "Чл" or "(8) (Доп": that names nothing.
func hitName(h WebHit) string {
	words := titleWords(h.Title)
	if len(words) > 0 && utf8.RuneCountInString(h.Title) > 8 || len(words) == 1 && utf8.RuneCountInString(words[0]) > 3 {
		return textutil.Fit(h.Title, 90)
	}
	return asks.HostOf(h.Link)
}

// researchGoal is the goal of a research, the way the report and the status answer name it.
func researchGoal(topic string) string {
	return fmt.Sprintf("справочник „%s“ от страници в интернет", topic)
}

// researchProposalText is the question before the start of a research.
func researchProposalText(f researchFields, pages, spare []WebHit) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Потърсих в интернет „%s“. Мога да прочета тези %d страници и да направя един файл „%s“ — за всяка страница раздел с бележките ѝ по темата „%s“ и линка ѝ:\n",
		f.Query, len(pages), taskrun.FileName(f.Topic, "справочник", 0), f.Topic)
	list := func(hits []WebHit) {
		for _, h := range hits {
			site := h.Site
			if site == "" {
				site = asks.HostOf(h.Link)
			}
			b.WriteString("• " + hitName(h) + " — " + site + "\n")
		}
	}
	list(pages)
	if len(spare) > 0 {
		b.WriteString("\nАко някоя не се отвори или не каже нищо ново, ще пробвам и:\n")
		list(spare)
	}
	fmt.Fprintf(&b, "\nНай-отгоре във файла ще има кратко обобщение на всички. Страниците ги отварям чак след твоето „да“ (адресите са от търсенето, не от теб). Всеки раздел е писан само от текста на своята страница "+
		"и числата се проверяват срещу него; страница, която няма нищо по темата, пропускам. Ще отнеме около %s и върви на заден план. "+
		"Нищо в папката не се заменя.\n\nДа започна ли?", EstimateSeconds(len(pages)*taskrun.SecondsPerPage))
	return b.String()
}

// MaxWebQueryRunes is the limit the search API documents for a query.
const MaxWebQueryRunes = 128
