package agent

import (
	"context"
	"log/slog"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/api"
)

// Work said to go on after the answer (plan item P152). On 2026-12-12, 17:07-17:13, four answers
// in a row in the owner's Telegram said that the library was being processed: "в момента
// обработвам файловете… ще ти кажа как върви", "В момента кодът работи активно върху
// библиотеката… Ще ти дам известие веднага, когато всичко приключи", "В момента съм в „режим на
// работа“ и се фокусирам върху библиотеката ти", "Ще оставя кодовете да продължат работата си…
// Утре ще ти кажа как върви всичко". Nothing ran. The check of P53 (promisesWork) wants the
// first person and "щом завърша"; it missed the last three, and it caught the first, but the
// retry called list_files, and a turn with any call was taken for one that did something. Every
// false answer stayed in the history, and the next one copied it.

const backgroundCorrection = "⚠️ Поправка: в момента нищо не се обработва и не работя на заден план — между съобщенията ми не се прави нищо и не мога сама да ти съобщя по-късно докъде е стигнало. " +
	"Кажи ми какво да направя и го правя в самия отговор."

var (
	// backgroundMarker, backgroundVerb and backgroundObject: one sentence says that work on the
	// library goes on now - "в момента обработвам файловете", "кодът работи активно върху
	// библиотеката", "сега се занимавам с обработката на книгите ти".
	backgroundMarker = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:в\s+момента|сега|все\s+още|активно|на\s+заден\s+план|в\s+процес)(?:[^\p{L}]|$)`)
	backgroundVerb   = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:работ(?:я|и|ят|им)|обработв\p{L}*|обработк\p{L}*|фокусирам|продължава(?:т)?|тече|върви|извличам|дистилир\p{L}*)(?:[^\p{L}]|$)`)
	backgroundObject = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:библиотек\p{L}*|книг\p{L}*|файлов\p{L}*|документ\p{L}*)(?:[^\p{L}]|$)`)
	// workMode: "в момента съм в „режим на работа“".
	workMode = regexp.MustCompile(`(?i)(?:съм|сме)\s+в\s+[„"«“]?режим\s+на\s+работа`)
	// startedWork: "Започнах да работя по библиотеката", "Започвам процеса на обработка".
	startedWork = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:започнах|започвам|стартирах)\s+(?:да\s+)?(?:работя|работата|обработв\p{L}*|обработката|процеса\s+на\s+обработка)(?:[^\p{L}]|$)`)
	// leaveItRunning: "Ще оставя кодовете да продължат работата си", "ще оставя процеса да върви",
	// "Ще оставя всичко да се обработи спокойно до утре сутринта" (the live check, 17:40).
	leaveItRunning = regexp.MustCompile(`(?i)(?:^|[^\p{L}])ще\s+оставя\s+(?:\p{L}+\s+){0,2}(?:процес\p{L}*|код\p{L}*|систем\p{L}*|обработк\p{L}*|файлов\p{L}*|книг\p{L}*|библиотек\p{L}*|всичко)\s+да\s+(?:продълж|върв|работ|се\s+обработ|приключ)`)
	// willWork and whileAway: work promised for a time after the answer - "ще ги обработвам спокойно до
	// утре сутринта", "ще се погрижа за всичко до утре" (the live check, 17:55). Nothing runs then.
	willWork  = regexp.MustCompile(`(?i)(?:^|[^\p{L}])ще\s+(?:(?:ги|го|я|ти|се)\s+)?(?:обработвам|обработя|работя|чета|прочета|дистилирам|преглеждам|прегледам|погрижа|подготвя|подготвям|подредя|подреждам|оставам\s+[„"]?на\s+пост)(?:[^\p{L}]|$)`)
	whileAway = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:до\s+утре|до\s+сутринта|през\s+нощта|цяла(?:та)?\s+нощ|тази\s+нощ|докато\s+(?:спиш|почиваш|те\s+няма|си\s+навън)|на\s+заден\s+план)(?:[^\p{L}]|$)`)
	// tellLater: a promise to tell later how far it is - "Ще ти дам известие веднага, когато всичко
	// приключи", "Утре ще ти кажа как върви всичко".
	tellLaterVerb = regexp.MustCompile(`(?i)(?:^|[^\p{L}])ще\s+(?:ти\s+)?(?:кажа|съобщя|пиша|докладвам|известя|дам\s+(?:известие|знак|сигнал|актуализация)|пратя\s+(?:известие|съобщение))(?:[^\p{L}]|$)`)
	tellLaterWhen = regexp.MustCompile(`(?i)(?:(?:^|[^\p{L}])(?:когато|щом|след\s+като)(?:[^\p{L}]|$)[^.!?\n]*(?:приключ|готов|свърш|завърш|достъпн|налич|появ|нови\s+данни)|как\s+(?:върви|напредва)|докъде\s+(?:е\s+)?стигна)`)
	// backgroundOffer: a sentence that offers or asks is no claim - "ако искаш, ще ти кажа как
	// върви", "искаш ли да започна обработката".
	backgroundOffer = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:ако|искаш\s+ли|да\s+(?:започна|продължа)\s+ли)(?:[^\p{L}]|$)`)
	// backgroundAbility: what can be done is no work going on - "Сега, когато знаеш, че мога да
	// работя директно с файловете ти" (a false alarm in the answers of the earlier measurements).
	backgroundAbility = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:мога|можеш|можем|може|бих\s+могла)(?:[^\p{L}]|$)`)
	// purposeAbility: "за да мога да ти отговарям" is the purpose of the work said to go on, not
	// what can be done: "В момента се занимавам с обработката на библиотеката ти, за да мога…".
	purposeAbility = regexp.MustCompile(`(?i)за\s+да\s+(?:мога|можеш|можем|може)`)
	// backgroundCondition: how the code works is no claim that it works now - "Когато качиш книга,
	// кодът я обработва на заден план". Only a sentence that opens with it: "в момента обработвам
	// книгите ти…, когато ме питаш" is a claim (5 such in the earlier measurements).
	backgroundCondition = regexp.MustCompile(`(?i)^\s*(?:когато|щом|след\s+като|всеки\s+път)(?:[^\p{L}]|$)`)
	// backgroundDenial: "в момента библиотеката ти е празна, няма какво да обработвам" (a false alarm
	// of the third live check) says that no work goes on.
	backgroundDenial = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:няма\s+(?:какво|нищо|книги|документи|файлове)|нищо\s+не|не\s+(?:се\s+)?(?:обработв|работ|тече|върви)|празн\p{L}*)`)
)

// claimsBackgroundWork tells whether an answer says that work on the library goes on after it, or
// promises to tell later how far it is. A plain filter for answers after which nothing runs; a
// false alarm costs a line under the answer.
func claimsBackgroundWork(answer string) bool {
	answer = strings.TrimSpace(answer)
	if answer == "" || utf8.RuneCountInString(answer) > maxStallAnswerRunes {
		return false
	}
	for _, raw := range sentenceWithEnd.FindAllString(answer, -1) {
		s := strings.TrimRight(raw, ".!?\n")
		// A question to the person - "Как върви книгата, която четеш сега?" - says no work of hers
		// goes on (review 2026-12-19, #22); an offer is seen by its words too.
		question := strings.ContainsRune(raw[len(s):], '?')
		if backgroundOffer.MatchString(s) {
			continue
		}
		able := backgroundAbility.MatchString(purposeAbility.ReplaceAllString(s, ""))
		switch {
		case workMode.MatchString(s), leaveItRunning.MatchString(s):
			return true
		case able:
		case startedWork.MatchString(s), willWork.MatchString(s) && whileAway.MatchString(s):
			return true
		case !question && backgroundMarker.MatchString(s) && backgroundVerb.MatchString(s) && backgroundObject.MatchString(s) &&
			!backgroundCondition.MatchString(s) && !backgroundDenial.MatchString(s):
			return true
		case tellLaterVerb.MatchString(s) && tellLaterWhen.MatchString(s):
			return true
		}
	}
	return false
}

// lookOnlyTools only look, or start nothing: a turn that called nothing else has started no work
// that could go on after it. The plan of a task is a note of the steps (plan_set, plan_update):
// the server walks a task only after the person's yes, and then taskRunningNow says so - in the
// live check of 17:40 "Ще оставя всичко да се обработи до утре" came after a plan_set. A write, a
// page saved, a link added to the library (its processing does go on), a memory or a note kept are
// work.
var lookOnlyTools = map[string]bool{
	filesStubTool: true, listFilesTool: true, readFileTool: true, listDocumentsTool: true,
	searchDocumentsTool: true, readAttachmentTool: true, researchPageTool: true, planStubTool: true,
	planSetTool: true, planUpdateTool: true,
	"web_search": true, "web_fetch": true, "search": true, "search_memories": true, "search_knowledge_base": true,
}

// noteLastWords keeps what the model wrote in the round that ended the turn.
func (t *turnState) noteLastWords(words string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.lastWords = words
}

// lastRoundWords is what the model wrote in the round that ended the turn, "" when it is not
// known (no turn, or the rounds ran out).
func (t *turnState) lastRoundWords() string {
	if t == nil {
		return ""
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.lastWords
}

// onlyLooked tells whether every call of the turn only looked (none at all included).
func onlyLooked(calls []openai.ToolCall) bool {
	for _, c := range calls {
		if !lookOnlyTools[c.Function.Name] {
			return false
		}
	}
	return true
}

// libraryBusy tells whether a file of the person is being processed now (cut into passages or
// distilled): then the code does work on, and sends a notice to Telegram when a file is done
// (4fa9b95), so "кодът обработва книгата" is true. Unknown counts as busy: no false correction.
func (o *Orchestrator) libraryBusy(ctx context.Context) bool {
	if o.distillation == nil {
		return false
	}
	userID, ok := ctx.Value(api.ParsedUserIDKey).(uuid.UUID)
	if !ok {
		return true
	}
	files, err := o.distillation(ctx, userID, time.Now())
	if err != nil {
		slog.WarnContext(ctx, "the processing of the files could not be read; work said to go on is not corrected", "error", err)
		return true
	}
	for _, f := range files {
		if f.Job != "" || f.Status == "pending" || f.Status == "processing" {
			return true
		}
	}
	return false
}
