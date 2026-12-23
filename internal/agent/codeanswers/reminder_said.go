package codeanswers

import (
	"context"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/claims"
	"go-monolith/internal/reminders"
)

// Requests about reminders in other words than "напомни", "махни напомнянето" and "промени напомнянето"
// (P179, 2026-12-22). The model answered them and said it had done them, 3 times of 3 each: "Събуди ме
// утре в 7" - "ще те събудя точно в 7:00", "След два часа ми кажи да извадя месото" - "ще ти напомня точно
// след два часа", "Премести хляба за 11" - "Готово, преместих го", "Няма нужда вече от напомнянето за
// хляба" - "изтривам го веднага". It has no tool for any of it.
//
// A word here may mean something else ("премести хляба на масата"), so a request that does not say
// "напомняне" is taken only when it names a kept reminder with all of its words, or when the reader of
// the reminders says that it is one.

// sayOpening is what may stand before a request.
const sayOpening = `^\s*(?:(?:лили|моля(?:\s+те)?|добре|ок|окей|хайде|а|и|ами|не|да|please)[\s,.!]+){0,3}`

var (
	// notNeeded: "няма нужда вече от напомнянето за хляба", "не ми трябва вече напомнянето за хляба"; the
	// group is what names it. Only the reminder he has: "няма нужда от напомняне" declines an offer.
	notNeeded = regexp.MustCompile(`(?i)` + sayOpening + `(?:(?:вече|повече)\s+)?(?:(?:няма|нямам)\s+(?:(?:вече|повече)\s+)?нужда\s+(?:(?:вече|повече)\s+)?от|` +
		`не\s+ми\s+(?:(?:вече|повече)\s+)?(?:трябва|е\s+нужно|е\s+необходимо)|не\s+(?:искам|желая)|(?:i\s+)?(?:don['’]?t|no\s+longer)\s+need)\s+(?:(?:вече|повече)\s+)?(?:the\s+)?` +
		`(?:напомнянето|reminder)((?:[^\p{L}].*)?)$`)
	// notNeededLast: "напомнянето за хляба вече не ми трябва".
	notNeededLast = regexp.MustCompile(`(?i)` + sayOpening + `напомнянето(\s+.+?)?\s+(?:(?:вече|повече)\s+)?(?:не\s+ми\s+(?:(?:вече|повече)\s+)?(?:трябва|е\s+нужно)|не\s+е\s+(?:(?:вече|повече)\s+)?нужно|е\s+(?:вече\s+)?излишно)[\s.!]*$`)
	// remindNoMore: "не ми напомняй повече за хляба". "Не ми напомняй за нея" is no such request.
	remindNoMore = regexp.MustCompile(`(?i)(?:^|[^\p{L}])не\s+ми\s+напомняй(?:те)?(?:[^\p{L}]|$)`)

	// hourLast: "премести хляба за 11", "сложи будилник за 7:30" - an hour after "за" at the end.
	hourLast = regexp.MustCompile(`(?i)(^|[^\p{L}])за(\s+\d{1,2}(?::\d{2})?(?:\s*(?:ч\.?|часа|часът))?(?:\s+(?:сутринта|вечерта|следобед))?[\s.!?]*)$`)

	// wakeAsk: "събуди ме утре в 7", "нагласи ми будилник за 7".
	wakeAsk = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:събуд(?:и|ете)\s+ме|ме\s+събуди(?:ш|те)|буди\s+ме|вдигни\s+ме|` +
		`(?:сложи|нагласи|навий|пусни|настрой)\s+(?:ми\s+)?(?:един\s+|една\s+)?(?:будилник|аларма)\p{L}*|wake\s+me|set\s+(?:an?\s+|the\s+)?alarm)(?:[^\p{L}]|$)`)
	wakeNot = regexp.MustCompile(`(?i)(?:^|[^\p{L}])не\s+(?:ме|ми)(?:[^\p{L}]|$)`)
	// tellAsk: "след два часа ми кажи да извадя месото", "пиши ми утре в 9 да платя тока".
	// Between the word and "да" only a time may stand (toldAtATime): "напиши ми едно писмо, че утре в 9
	// искам да изляза" and "кажи ми нещо мило, преди да заспя в 11" are for the model.
	tellAsk = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:ми\s+(?:кажи|кажеш|пиши|пишеш|напиши|напишеш)|(?:кажи|пиши|напиши)\s+ми|(?:tell|text)\s+me)((?:[^\p{L}][^.!?\n]*?)?)[^\p{L}.!?\n](?:да|to)\s+\p{L}`)
	tellNot = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:как|какво|каква|какъв|какви|кой|коя|кое|кои|защо|къде|кога|колко|дали|ли|what|how|why|who|where|when|which|whether)(?:[^\p{L}]|$)`)
	// hintAsk: "подсети ме в петък за тока". With no time it asks what was said ("подсети ме за филма").
	hintAsk = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:подсети\s+ме|ме\s+подсетиш|подсещай\s+ме)(?:[^\p{L}]|$)`)

	// moveAsk: a request that opens with a word for another time.
	moveAsk = regexp.MustCompile(`(?i)` + sayOpening + `(?:(?:можеш\s+ли|може\s+ли|искам|нека|трябва|ще)\s+(?:да\s+)?)?` +
		`(?:премест(?:и|ете|я|иш|им)|отлож(?:и|ете|а|иш|им)|пренасроч(?:и|ете|а|иш|им)|промен(?:и|ете|я|иш|им)|смен(?:и|ете|я|иш|им)|move|postpone|reschedule)\s+(\S.*)$`)
	// itFirst: "премести го за 11".
	itFirst = regexp.MustCompile(`(?i)^(?:го|я|it)(?:[^\p{L}]|$)`)
	// removeIt: "махни го", "изтрий го", "махни напомнянето".
	removeIt = regexp.MustCompile(`(?i)` + sayOpening + `(?:махни|махнете|изтрий|изтрийте|премахни|отмени|откажи|спри|cancel|remove|delete)\s+(?:го|я|това|напомнянето|it)(?:\s+моля)?[\s.!]*$`)
	// keptInAnswer: the answer of the code that kept a reminder, by its text.
	keptInAnswer = regexp.MustCompile(`^(?:Записах ✅ Ще ти напомня|Промених напомнянето ✅|Това вече ти е записано:|Върнах напомнянето ✅) „(.+?)“ — `)
)

// whenWords are the words of a request to move a reminder that say when, not which.
var whenWords = map[string]bool{"днес": true, "утре": true, "вдругиден": true, "довечера": true, "сутринта": true, "сутрин": true, "вечерта": true, "вечер": true,
	"следобед": true, "обед": true, "обяд": true, "нощта": true, "понеделник": true, "вторник": true, "сряда": true, "четвъртък": true, "петък": true,
	"събота": true, "неделя": true, "януари": true, "февруари": true, "март": true, "април": true, "май": true, "юни": true, "юли": true, "август": true,
	"септември": true, "октомври": true, "ноември": true, "декември": true, "час": true, "часа": true, "часът": true, "часове": true, "минути": true,
	"минута": true, "половин": true, "половина": true, "четвърт": true, "ден": true, "дни": true, "дена": true, "седмица": true, "седмици": true,
	"след": true, "преди": true, "рано": true, "късно": true, "другата": true, "другия": true, "следващата": true, "следващия": true, "тази": true,
	"този": true, "към": true, "около": true, "един": true, "една": true, "два": true, "две": true, "три": true, "tomorrow": true, "today": true, "for": true, "the": true,
	"hour": true, "hours": true, "minutes": true, "half": true, "tonight": true}

// wakeNote goes under the proposal of a reminder that is to wake him.
const wakeNote = "\n\n(Идва като съобщение, не като аларма: ако звукът на телефона е спрян, няма да те събуди.)"

// saidTaken goes before such a message for the reader, whose prompt knows "напомни". It leaves the reader
// to say that the message is no reminder: with "Напомни ми: " before it every message was one, a letter
// to the boss too (measured with Gemma, 2026-12-22).
const saidTaken = "[The person did not say \"напомни\". is_reminder is true when they ask to be woken, told or written to later, at the time they name; " +
	"it is false when they want an answer, a text or kind words now. To be woken is the text \"да стана\".]\n"

// wakeText is the text of a reminder that is to wake him.
const wakeText = "да стана"

// asReminderRequest is the message in the words the code reads: "няма нужда вече от напомнянето за хляба"
// is "махни напомнянето за хляба", and the hour in "премести хляба за 11" is "в 11".
func asReminderRequest(message string) string {
	for _, words := range []*regexp.Regexp{notNeeded, notNeededLast} {
		if m := words.FindStringSubmatch(message); m != nil {
			return strings.TrimSpace("махни напомнянето " + strings.TrimSpace(m[1]))
		}
	}
	return hourLast.ReplaceAllString(message, "${1}в${2}")
}

// asksToBeTold tells whether a message asks, in other words than "напомни", to be told or woken at a time.
func asksToBeTold(message string, now time.Time, loc *time.Location) bool {
	wake := wakeAsk.MatchString(message) && !wakeNot.MatchString(message)
	tell := toldAtATime(message) && !tellNot.MatchString(message)
	hint := hintAsk.MatchString(message) && !tellNot.MatchString(message)
	if !wake && !tell && !hint || claims.MentionsFile(message) {
		return false
	}
	r := reminders.Read(message, now, loc)
	return r.FromNow > 0 || r.Minute != nil || hint && r.DateSaid
}

// toldAtATime tells whether a message says "кажи ми да …" with nothing but a time before the "да".
func toldAtATime(message string) bool {
	m := tellAsk.FindStringSubmatch(message)
	return m != nil && !slices.ContainsFunc(strings.FieldsFunc(strings.ToLower(m[1]), func(r rune) bool { return !unicode.IsLetter(r) }), func(w string) bool {
		return utf8.RuneCountInString(w) > 2 && !whenWords[w]
	})
}

// keptJustNow is the text of the reminder the last answer kept, "" for any other answer.
func keptJustNow(history []openai.ChatCompletionMessage) string {
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Role == openai.ChatMessageRoleAssistant {
			if m := keptInAnswer.FindStringSubmatch(strings.TrimSpace(history[i].Content)); m != nil {
				return m[1]
			}
			return ""
		}
	}
	return ""
}

// sentLookBack is how many of her last messages are looked at for the reminder that came: "ок" and her
// word to it may stand between it and "напомни ми пак след час".
const sentLookBack = 2

// sentJustNow is the text of the reminder that came last, "" when none of her last messages brought one.
func sentJustNow(history []openai.ChatCompletionMessage) string {
	for i, seen := len(history)-1, 0; i >= 0 && seen < sentLookBack; i-- {
		if history[i].Role != openai.ChatMessageRoleAssistant {
			continue
		}
		seen++
		if text, ok := reminders.SentOf(history[i].Content); ok {
			return text
		}
	}
	return ""
}

// movesKept is the kept reminder a message gives another time without the word "напомняне": "премести
// хляба за 11" when every other word of it is in the text of one reminder, "премести го за 11" right
// after it was kept.
func (d *ReminderDesk) movesKept(ctx context.Context, userID uuid.UUID, message, justKept string, now time.Time) *reminders.Reminder {
	m := moveAsk.FindStringSubmatch(message)
	if m == nil || utf8.RuneCountInString(message) > correctionMaxRunes || claims.MentionsFile(message) {
		return nil
	}
	if r := reminders.Read(message, now, d.Loc); !r.DateSaid && r.Minute == nil && r.EarlyDays == 0 {
		return nil
	}
	names := slices.DeleteFunc(reminderNames(m[1]), func(w string) bool { return whenWords[w] })
	it := itFirst.MatchString(m[1]) && len(names) == 0
	if len(names) == 0 && (!it || justKept == "") {
		return nil
	}
	active, err := d.Store.Active(ctx, userID)
	if err != nil {
		slog.WarnContext(ctx, "could not look for the reminder to move; the model answers", "err", err)
		return nil
	}
	if it {
		return withText(active, justKept)
	}
	if pick, whole := remindersNamed(active, names); whole && len(pick) == 1 {
		return &pick[0]
	}
	return nil
}

// withText is the one active reminder with this text, nil for none.
func withText(active []reminders.Reminder, text string) *reminders.Reminder {
	for i := range active {
		if text != "" && active[i].Text == text {
			return &active[i]
		}
	}
	return nil
}
