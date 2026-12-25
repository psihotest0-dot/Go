package agent

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"go-monolith/internal/db"
	"go-monolith/internal/pastday"
	"go-monolith/metrics"
)

// A question for a fact about himself (P179, package G, 2026-12-22). "Как се казва братовчед ми?" was
// answered with what a cousin is, 3 times of 3, and "Ти помниш ли с какво си изкарвам прехраната?" with
// something else he likes, with „Ивайло работи като готвач“ among the facts of the
// prompt: they stand far above the message, among everything else, and nothing says that he asks for one
// of them. Now the code puts what is known of him next to such a question - the memories, and his own
// messages that hold its words - and the model answers from them, or says that he has not told her.

const (
	// aboutHimMaxRunes: such a question is a sentence.
	aboutHimMaxRunes = 160
	// aboutHimMemories is the most memories the note lists: those that share a word with the question
	// first, then the newest.
	aboutHimMemories = 40
	// aboutHimMemoryRunes cuts one of them.
	aboutHimMemoryRunes = 160
	// aboutHimNoteStart opens the note; withoutClosingNote finds it by it, archiveSearchDone ends it.
	aboutHimNoteStart = "[Note for the answer, not from the user: he asks you for a fact about himself. "
)

const (
	// hisThing: "братовчед ми", "рожденият ден на сестра ми", "моят телефон".
	hisThing = `(?:\p{L}{3,}\s+ми|(?:мой|моя|моят|моята|моето|моите|мои)\s+\p{L}{3,}(?:\s+\p{L}{3,})?)`
	// hisVerbs: what he does, has or likes, asked of her.
	hisVerbs = `(?:се\s+казвам|обичам|харесвам|предпочитам|мразя|карам|работя|живея|пия|ям|пуша|играя|слушам|тренирам|подкрепям|се\s+занимавам|се\s+интересувам|(?:си\s+)?изкарвам|колекционирам|уча|говоря|съм\s+(?:роден|женен|алергичен))`
	hisHas   = `(?:имам|нямам)\s+(?:ли\s+)?(?:\p{L}+\s+)?(?:деца|дете|син|дъщеря|братя|брат|сестри|сестра|куче|котка|кола|домаш\p{L}+|алерги\p{L}*|хоби\p{L}*)|(?:деца|братя|сестри|кучета|котки|коли|хобита|алергии)\s+имам`
	askWord  = `(?:как|какво|какъв|каква|какви|кой|коя|кое|кои|къде|кога|колко|кого|чий|чия|чие)`
)

var (
	// aboutHim: a question word that asks for a fact, then his thing or his doing in the same clause:
	// "Как се казва братовчед ми?", "Каква марка е телефонът ми?", "Къде живея?", "На колко години е
	// майка ми?", "Помниш ли с какво си изкарвам прехраната?".
	aboutHim = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:` +
		`(?:как\s+се\s+(?:казва|казваше|казват)|(?:кога|къде|колко|кой|коя|кое|кои|какъв|каква|какво|какви)(?:\s+\p{L}+){0,2}?\s+(?:е|са|беше|бяха|живее|живеят|работи|работят)|на\s+колко\s+(?:години\s+)?(?:е|са))\s+(?:\p{L}+\s+){0,3}?` + hisThing +
		`|` + askWord + `\s+(?:\p{L}+\s+){0,3}?` + hisVerbs +
		`|` + hisHas +
		`|(?:what|who|where|when|which|how\s+old)(?:['’]s|\s+is|\s+are|\s+was)\s+my\s+\p{L}+|(?:what|where|which|how\s+many)\s+(?:\p{L}+\s+){0,2}?do\s+i\s+(?:do|have|like|love|hate|drive|live|work|eat|drink|play|prefer|own)|what\s+do\s+you\s+remember\s+about\s+my` +
		`)(?:[^\p{L}]|$)`)
	// notAboutHim: advice and work, not a fact of his: "Как да оправя отношенията с колегите ми?", "Какво
	// му е на кода ми", a word that only stands before "ми" ("кажи ми", "обясни ми", "какво ми препоръчваш"),
	// his files, books, bills and reminders, which the code answers.
	notAboutHim = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:(?:как|какво|къде|кога|кой|коя|кое|колко)\s+да|(?:мога|може|можем|трябва|бива|следва)\s+(?:ли\s+)?да|ако|защо|според|препоръч\p{L}*|посъветв\p{L}*|мислиш|смяташ|` +
		`(?:кажи|кажете|обясни|разкажи|дай|покажи|напиши|помогни|намери|прочети|провери|потърси|виж|напомни|запиши|запомни|забрави|изтрий|промени|преведи|препрати)|` +
		`как\s+(?:ми\s+)?се\s+(?:прави|пише|ползва|използва)|код\p{L}*|скрипт\p{L}*|файл\p{L}*|книг\p{L}*|библиотек\p{L}*|сметк\p{L}*|напомнян\p{L}*|задач\p{L}*|функци\p{L}*|грешк\p{L}*|бот\p{L}*|сделк\p{L}*|` +
		`should|code|file|files|book|books|bill|bills|reminder|reminders|script)(?:[^\p{L}]|$)`)
	// notHisThing: "какво е времето ми", "кое е по-добре за ми" do not come up; these stand before "ми" in
	// the real history and are no thing of his.
	notHisThing = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:какво|това|май|нещо|сега|днес|утре|вече|още|само|ето|даже|ако|или|като|той|тя|ти|не|да|ще|би|ли)\s+ми(?:[^\p{L}]|$)`)
)

// asksOfHimself tells whether a message asks for a fact about him or his.
func asksOfHimself(message string) bool {
	message = strings.TrimSpace(message)
	if message == "" || utf8.RuneCountInString(message) > aboutHimMaxRunes || notAboutHim.MatchString(message) {
		return false
	}
	return aboutHim.MatchString(notHisThing.ReplaceAllString(message, " ⋅ "))
}

// A question for something he did, without a day (P196, 2026-12-25): "Колко дадох за мехлема?", "Къде си оставих
// чадъра?". With a day in it past_day.go answers; without one there was no note, and she had the price "от обучението си",
// or told him where the umbrella "може би" is, in places of his that she knows. He asks so seldom (never in 463 messages),
// so the words are strict: what they miss is answered as before, and a wrong "Не си ми казвал" to "Кой е най-високият
// връх?" would be worse. On the composed talk of P195: 16 of 16 for what he had told, 10 of 10 for what he had not.

const (
	// pastVerb is a verb of the first person in the past, or a word that ends as one (notHisDoing).
	pastVerb = `(\p{L}+[аяеио]х|чух)`
	// smallWord may stand between the question word and the verb.
	smallWord = `(?:аз|си|се|го|я|ги|му|ѝ|й|им|пък|точно|последно|накрая|тогава|после|вече|още|общо|всъщност)`
	pastSmall = `(?:\s+` + smallWord + `)*`
)

var (
	// hisDoing: "къде си оставих", "с кого играх", "колко пари дадох", "на коя съседка оставих". It begins the message, after
	// a word or two at most, or the message has a question mark.
	hisDoing = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:` + askWord + `|(?:колко|какъв|каква|какво|какви|кой|коя|кое|кои)\s+\p{L}+)` + pastSmall + `\s+` + pastVerb + `(?:[^\p{L}]|$)`)
	// hisDoingEnglish has its verbs named: "did I say", "did I miss" are about the talk.
	hisDoingEnglish = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:what|where|when|which|who|whom|how)\s+(?:\p{L}+\s+){0,2}?did\s+i\s+(?:\p{L}+ly\s+|last\s+)?(?:pay|spend|buy|sell|give|get|leave|put|park|lose|find|eat|drink|cook|sleep|go|travel|stay|meet|see|watch|play|work|study|live|start|quit)(?:[^\p{L}]|$)`)
	// asksFirst: the question stands at the beginning of a message without a question mark.
	asksFirst = regexp.MustCompile(`(?i)^[^\p{L}]*(?:(?:а|и|ей|хей|лили|лиличе|мила|скъпа|помниш|спомняш|знаеш|ли|си|пък|с|със|на|за|от|в|във|до|при|по)[^\p{L}]+){0,4}` + askWord + `(?:[^\p{L}]|$)`)
	// askOrSmall are the words of such a question that name nothing.
	askOrSmall = regexp.MustCompile(`^(?:` + askWord + `|` + smallWord + `)$`)
	// notHisDoing are the words that end as such a verb and are none, and the verbs about the talk itself: what he said,
	// asked, meant, sent or got wrong in it.
	notHisDoing = map[string]bool{
		"страх": true, "прах": true, "смях": true, "грях": true, "успех": true, "мях": true, "тях": true, "стих": true, "грах": true, "шах": true,
		"монах": true, "сиромах": true, "цех": true, "мех": true, "орех": true, "чех": true, "тих": true, "лих": true, "плах": true, "бах": true, "кох": true,
		"цюрих": true, "фридрих": true, "хайнрих": true, "алманах": true, "аллах": true, "алах": true,
		"казах": true, "казвах": true, "споменах": true, "споменавах": true, "споделих": true, "разказах": true, "питах": true, "попитах": true, "писах": true, "написах": true,
		"пратих": true, "изпратих": true, "качих": true, "прикачих": true, "поисках": true, "исках": true, "помолих": true, "обясних": true,
		"сгреших": true, "сбърках": true, "обърках": true, "пропуснах": true, "разбрах": true, "стигнах": true, "постигнах": true, "отговорих": true,
	}
	// saidOrMeant: "какво имах предвид", "докъде бях стигнал", "какво бях казал".
	saidOrMeant = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:предвид|казал\p{L}*|писал\p{L}*|питал\p{L}*|споменал\p{L}*|стигнал\p{L}*|грешно|погрешно|правилно|wrong|mean)(?:[^\p{L}]|$)`)
)

// asksOfHisDoing tells whether a message asks for something he did, bought, gave or left somewhere.
func asksOfHisDoing(message string) bool {
	message = strings.TrimSpace(message)
	if message == "" || utf8.RuneCountInString(message) > aboutHimMaxRunes || notAboutHim.MatchString(message) || saidOrMeant.MatchString(message) {
		return false
	}
	if !strings.Contains(message, "?") && !asksFirst.MatchString(message) {
		return false
	}
	return hisDoingEnglish.MatchString(message) || doingVerb(message) != ""
}

// doingVerb is the verb of such a question, "" when it has none.
func doingVerb(message string) string {
	for _, m := range hisDoing.FindAllStringSubmatch(message, -1) {
		if verb := strings.ToLower(m[1]); !notHisDoing[verb] {
			return verb
		}
	}
	return ""
}

// aboutHimWords are the words his messages and the memories are searched for. Of something he did they are the things and
// not the verb: he told it in other words ("взех го за 35" for "колко дадох за шала?"), and a message has to hold half of
// them. Only when nothing is left it is the verb ("колко спах?").
func aboutHimWords(message string) []string {
	words := pastTalkWords(message)
	verb := ""
	if asksOfHisDoing(message) {
		verb = doingVerb(message)
	}
	if verb == "" {
		return words
	}
	things := slices.DeleteFunc(slices.Clone(words), func(w string) bool { return w == verb || askOrSmall.MatchString(w) })
	if len(things) == 0 {
		return []string{verb}
	}
	return things
}

// asksAboutHim tells whether a message asks for a fact about him or for something he did.
func asksAboutHim(message string) bool { return asksOfHimself(message) || asksOfHisDoing(message) }

// aboutHimNote is what is known of him, next to such a question.
func (o *Orchestrator) aboutHimNote(ctx context.Context, ask pastAsk) string {
	memories, err := o.db.Queries.ListMemoriesSaidAt(ctx, ask.userID)
	if err != nil {
		slog.WarnContext(ctx, "could not read what is known of him", "err", err)
		return ""
	}
	// A fact that waits because an active one contradicts it is not known yet.
	memories = slices.DeleteFunc(memories, func(m db.ListMemoriesSaidAtRow) bool { return m.Status != "active" })
	words := aboutHimWords(ask.message)
	work := workOf(ask.message, memories)
	var said []db.SearchSpokenMessagesRow
	if len(words) > 0 && work == "" {
		rows, err := o.searchSpoken(ctx, ask, words, true)
		if err != nil {
			return ""
		}
		for _, r := range rows {
			if !asksAboutHim(r.Content) { // the same question asked before says nothing
				said = append(said, r)
			}
		}
		said = bestSaid(said, words)
	}
	var b strings.Builder
	b.WriteString(aboutHimNoteStart)
	with, without := byWords(memories, words)
	if len(memories) == 0 {
		b.WriteString("You remember nothing of him yet.\n")
	}
	if len(with) > 0 {
		b.WriteString("What you remember of him, the closest to the question:\n")
		writeMemories(&b, with)
	}
	if len(without) > 0 {
		b.WriteString("The other things you remember of him:\n")
		writeMemories(&b, without)
	}
	if len(said) > 0 {
		metrics.ArchiveRecall.WithLabelValues("fact_said").Inc()
		fmt.Fprintf(&b, "His own messages that hold a word of the question (%s):\n", quotedWords(words))
		for _, r := range said {
			fmt.Fprintf(&b, "- %s: %s\n", pastday.Date(r.CreatedAt, ask.now, ask.loc), aroundWords(r.Content, words, whenSaidRunes))
		}
	} else {
		metrics.ArchiveRecall.WithLabelValues("fact").Inc()
	}
	if work != "" {
		fmt.Fprintf(&b, "What he asks is his work, and you know it: „%s“. Answer with it in one or two sentences.%s]", archiveLine(work, aboutHimMemoryRunes), archiveSearchDone)
		return b.String()
	}
	b.WriteString("Find the line that answers what he asks, also in other words, and answer with it in one or two sentences. " + hisDoingToHim(ask.message) +
		"When no line does, you do not know it: say plainly that he has not told you that yet" + notToldWords(ask.message) + ", and nothing else about it - no explanation of the word, no guess, " +
		"nothing about records, access or cameras; you may ask him to tell you." + archiveSearchDone + "]")
	return b.String()
}

// hisDoingToHim is how his own past tense is said back to him. The local model took his „дадох“ into its answer:
// „Дадохте 35 лева“ for "колко дадох накрая за шала?", as if to a stranger, and „Дадох я на Дидо“, as if she had. On a
// composed talk 5 and 1 of 28 answers, with this sentence none, and as many right (2026-12-25); no such answer in his real talk.
func hisDoingToHim(question string) string {
	if doingVerb(question) == "" {
		return ""
	}
	return "What he did, say to him with „ти“: his „дадох“ is „даде“ in your answer. "
}

// livesBy: a question about his work in words a memory does not use ("Ивайло работи като готвач").
// The model did not connect "с какво си изкарвам прехраната" with it, not even with the memory first and
// told that he asks for his work (2026-12-22, cases dk5): the code names the memory.
var livesBy = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:прехран\p{L}*|препит\p{L}*|поминък\p{L}*|професи\p{L}*|занаят\p{L}*|(?:си\s+)?вадя\s+хляб\p{L}*|for\s+a\s+living|my\s+job|my\s+profession)`)

var (
	bulgarianLetters = regexp.MustCompile(`\p{Cyrillic}`)
	// ofHis and his: "сестра ми", "моят телефон" - said back to him they are "сестра ти", "твоят телефон".
	ofHis = regexp.MustCompile(`(^|[^\p{L}])ми([^\p{L}]|$)`)
	his   = regexp.MustCompile(`(^|[^\p{L}])мо(ят|ята|ето|ите|я|й|е)([^\p{L}]|$)`)
	// firstPerson: the question has a verb of his ("къде живея"), which has no such simple turn.
	firstPerson = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:аз|съм|имам|нямам|` + hisVerbs + `)(?:[^\p{L}]|$)`)
)

// notToldWords are the words of "he has not told you": the question turned to him when it is about a
// thing of his ("Как се казва братовчед ми?" - „Не си ми казвал как се казва братовчед ти.“). Left to
// itself the local model wrote "Не си ми казваш" and "как се казваш", and with an example about a brother
// it made the cousin a brother (2026-12-22, dk1).
func notToldWords(question string) string {
	question = strings.TrimSpace(question)
	if !bulgarianLetters.MatchString(question) {
		return ""
	}
	bare := strings.TrimRight(question, "?!. ")
	if firstPerson.MatchString(bare) || strings.ContainsAny(bare, "?!.,;:\n") || !ofHis.MatchString(bare) && !his.MatchString(bare) {
		return " (in Bulgarian it begins with „Не си ми казвал“)"
	}
	bare = his.ReplaceAllString(ofHis.ReplaceAllString(bare, "${1}ти${2}"), "${1}тво${2}${3}")
	first, size := utf8.DecodeRuneInString(bare)
	return " („Не си ми казвал " + string(unicode.ToLower(first)) + bare[size:] + ".“)"
}

// worksAs is a memory that says what he works as.
var worksAs = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:работи\s+(?:като|в|във|за)|по\s+професия|works\s+(?:as|at|for|in))(?:[^\p{L}]|$)`)

// workOf is the newest memory of his work, when the question is about it; "" otherwise.
func workOf(message string, memories []db.ListMemoriesSaidAtRow) string {
	if !livesBy.MatchString(message) {
		return ""
	}
	for i := len(memories) - 1; i >= 0; i-- { // the oldest first, as the database gives them
		if worksAs.MatchString(memories[i].Content) {
			return memories[i].Content
		}
	}
	return ""
}

// writeMemories lists memories, one a line.
func writeMemories(b *strings.Builder, memories []db.ListMemoriesSaidAtRow) {
	for _, m := range memories {
		fmt.Fprintf(b, "- %s\n", archiveLine(m.Content, aboutHimMemoryRunes))
	}
}

// byWords are the memories that share a word with the question and the others, each the newest
// first, at most aboutHimMemories of both.
func byWords(memories []db.ListMemoriesSaidAtRow, words []string) (with, without []db.ListMemoriesSaidAtRow) {
	for i := len(memories) - 1; i >= 0; i-- { // the oldest first, as the database gives them
		if sharedWords(memories[i].Content, words) > 0 {
			with = append(with, memories[i])
		} else {
			without = append(without, memories[i])
		}
	}
	with = with[:min(len(with), aboutHimMemories)]
	return with, without[:min(len(without), aboutHimMemories-len(with))]
}

// withoutAboutHimNote is content without the note.
func withoutAboutHimNote(content string) string {
	return withoutNoteBetween(content, "\n\n"+aboutHimNoteStart, archiveSearchDone+"]")
}

// withoutNoteBetween is content without the last note that begins with start and ends with end.
func withoutNoteBetween(content, start, end string) string {
	i := strings.LastIndex(content, start)
	if i < 0 {
		return content
	}
	j := strings.Index(content[i:], end)
	if j < 0 {
		return content[:i]
	}
	return content[:i] + content[i+j+len(end):]
}
