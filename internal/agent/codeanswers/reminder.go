package codeanswers

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/agent/claims"
	"go-monolith/internal/api"
	"go-monolith/internal/reminders"
	"go-monolith/internal/textutil"
	"go-monolith/metrics"
)

// Reminders (plan item И8, 2026-11-24): "напомни ми утре в 9 да платя тока", "всяка сутрин в 8…",
// "рожденият ден на мама е на 12 март", "какви напомняния имам?", "махни напомнянето за тока".
//
// The code answers all of it. Only the reading of a request is the model's, in a call of its own
// (reminders.Extractor): the code checks the day and the hour against what it reads in the words,
// says them back with the day of the week and the year, and keeps the reminder after "да". The
// sender (reminders.Runner) writes it into this conversation and sends it to Telegram in its hour.
//
// Before this, asked to remind, the chat model said "Ще ти напомням за тях, когато времето стане
// подходящо" (2026-11-24, 18:41) - an ability it did not have. Always on since P129 (2026-12-11).

const (
	// reminderMaxRunes: a request for a reminder is a sentence or two, not a story.
	reminderMaxRunes = 400
	// correctionMaxRunes: "не, в 10", "по-добре в петък в 18:00".
	correctionMaxRunes = 120
	// reminderListed is the most reminders the list shows.
	reminderListed = 30
)

var (
	// reminderWords: "напомни", "напомняй", "напомняне", "remind".
	reminderWords = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:напомн\p{L}*|remind\p{L}*)`)
	// reminderVerbs: a request to be reminded ("напомни ми", "напомняй ми", "ще ми напомниш ли", "remind me").
	reminderVerbs = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:напомни|напомниш|напомните|напомнете|напомняй|напомняйте|напомняш|remind)(?:[^\p{L}]|$)`)
	// recallWords: "напомни ми какво говорихме" asks for the conversation, not for a reminder.
	recallWords = regexp.MustCompile(`(?i)напомн\p{L}*\s+ми\s+(?:отново\s+)?(?:какво|кой|коя|кое|кои|как|къде|защо|колко|за\s+какво\s+(?:говорихме|си\s+говорихме|ставаше))(?:[^\p{L}]|$)`)
	// eventWords: a date of every year ("рожденият ден на мама е на 12 март").
	eventWords = regexp.MustCompile(`(?i)(?:рожден\p{L}*\s+ден|имен\p{L}*\s+ден|годишнин\p{L}*|birthday|anniversary)`)
	// reminderListWords: "какви напомняния имам?", "покажи напомнянията", "кога ще ми напомниш", "/reminders".
	reminderListWords = regexp.MustCompile(`(?i)(?:(?:какви|кои|колко|покажи|изреди|списък|списъка|имам\s+ли)\p{L}*\s+(?:\p{L}+\s+){0,2}напомнян\p{L}*|(?:^|[^\p{L}])кога\s+(?:точно\s+)?(?:ще\s+)?(?:ми\s+)?напомн(?:иш|яш|ите)(?:[^\p{L}]|$)|напомнян\p{L}*\s+(?:\p{L}+\s+){0,1}(?:имам|са\s+записани|си\s+записала)|^\s*/?reminders\s*$)`)
	// reminderRemoveWords: "махни напомнянето за тока", "изтрий 2".
	reminderRemoveWords = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:махни|махнете|изтрий|изтрийте|премахни|отмени|откажи|спри|изчисти|delete|remove|cancel)(?:[^\p{L}]|$)`)
	// reminderChangeWords: "промени напомнянето …", "премести напомнянето за …", "искам да променя
	// напомняне", "можеш ли да смениш напомнянето" (the live check of 2026-12-20: "Искам да променя
	// напомняне" went to the model, which said "Промених" with nothing changed).
	reminderChangeWords = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:промени|променете|променя|промениш|смени|сменете|сменя|смениш|премести|преместете|преместя|преместиш|измени|поправи|промяна|отложи|отложете|отложа|отложиш|пренасрочи|пренасрочиш|change|move|postpone|reschedule)(?:[^\p{L}]|$)`)
	// vaguelyEarlier: "малко по-рано" with no number - after a proposal the code asks how much,
	// and the proposal waits (P119.0: on 2026-11-25 "Малко по рано" after a bill went to the model,
	// which promised "ще те предупредя малко преди" and kept nothing). "3 дни по-рано" is read.
	vaguelyEarlier = regexp.MustCompile(`(?i)^\s*(?:(?:а|и|ами|добре|не|да)[,\s]+)?(?:(?:малко|мъничко|една\s+идея|още|някак)\s+)?по[-\s]?рано(?:\s+(?:малко|моля))?[\s.!?]*$|` +
		`^\s*(?:a\s+(?:bit|little)\s+)?earlier(?:\s+please)?[\s.!?]*$`)
	// correctionOpening: "не, …", "по-добре …", "всъщност …", "а в 10?".
	correctionOpening = regexp.MustCompile(`(?i)^\s*(?:не|по-добре|всъщност|поправи|смени|промени|а|нека|направи\s+го|no|actually|make\s+it)(?:[^\p{L}]|$)`)
	// removeNumber: "махни 2", "изтрий №2", "махни напомнянето 2" - the number of the list is the
	// whole of what follows the verb. A number elsewhere is no number of the list: "махни
	// напомнянето за 3 март" removed the 3rd reminder of the list, without asking (P138).
	removeNumber = regexp.MustCompile(`(?i)^\s*(?:махни|махнете|изтрий|изтрийте|премахни|отмени|откажи|спри|delete|remove|cancel)\s+(?:напомнянето\s+)?(?:номер\s+|№\s*)?(\d{1,2})[\s.!]*$`)
)

// ReminderDesk is what the chat needs of the reminders.
type ReminderDesk struct {
	Store     *reminders.Store
	Extractor *reminders.Extractor
	Wake      func()
	Now       func() time.Time
	Loc       *time.Location
}

// asksForReminder tells whether a message asks to be reminded of something: a word for it (and
// not "напомни ми какво говорихме"), or the date of an event of every year.
func asksForReminder(message string) bool {
	return asksForReminderAt(message, time.Now(), reminders.Location())
}

// asksForReminderAt is asksForReminder at the time now in loc (the clock of the desk, P145).
func asksForReminderAt(message string, now time.Time, loc *time.Location) bool {
	message = strings.TrimSpace(message)
	if message == "" || utf8.RuneCountInString(message) > reminderMaxRunes || asks.PageLink.MatchString(message) {
		return false
	}
	if recallWords.MatchString(message) || remindNoMore.MatchString(message) || asksForReminderList(message) || asksToRemoveReminder(message) || asksToChangeReminder(message) {
		return false
	}
	if reminderVerbs.MatchString(message) || asksToBeTold(message, now, loc) {
		return true
	}
	// "напомняне" or a birthday asks for a reminder only with a day or an hour, and not in a
	// request about a file ("запиши в бележки.md: напомняне за тока").
	if (reminderWords.MatchString(message) || eventWords.MatchString(message)) && !claims.MentionsFile(message) {
		r := reminders.Read(message, now, loc)
		return r.Day != nil || r.FromNow > 0 || (r.Minute != nil && reminderWords.MatchString(message))
	}
	return false
}

func asksForReminderList(message string) bool {
	m := strings.TrimSpace(message)
	return utf8.RuneCountInString(m) <= correctionMaxRunes && reminderListWords.MatchString(m) && !reminderRemoveWords.MatchString(m)
}

// asksToChangeReminder: "промени напомнянето за ветеринаря че е от 10:30 часът" (P118: there was
// no way to change a reminder, and the model said "Промених напомнянето" with nothing done).
func asksToChangeReminder(message string) bool {
	m := strings.TrimSpace(message)
	return utf8.RuneCountInString(m) <= correctionMaxRunes && reminderChangeWords.MatchString(m) && reminderWords.MatchString(m) &&
		!reminderRemoveWords.MatchString(m)
}

func asksToRemoveReminder(message string) bool {
	m := strings.TrimSpace(message)
	return utf8.RuneCountInString(m) <= correctionMaxRunes && reminderRemoveWords.MatchString(m) && reminderWords.MatchString(m)
}

// ReminderAnswer is the answer of the code to a message about reminders, "" when the model is to
// answer it. forced: the message came with the button of the reminders.
func (a *Answers) ReminderAnswer(ctx context.Context, userID uuid.UUID, session, message string, history []openai.ChatCompletionMessage, forced bool) string {
	desk := a.Reminders
	if desk == nil {
		return ""
	}
	message = asReminderRequest(strings.TrimSpace(message))
	now := desk.Now()

	proposal, err := desk.Store.Proposed(ctx, userID, session)
	if err != nil {
		slog.WarnContext(ctx, "could not read the proposed reminder; the model answers", "err", err)
		return ""
	}
	button := forced
	var earlier []reminders.Turn
	// base is the reminder the message corrects or changes: its early sending stays, and a change
	// stays a change.
	var base *reminders.Reminder
	if proposal != nil {
		reading := reminders.Read(message, now, desk.Loc)
		readSomething := reading.Day != nil || reading.Minute != nil || reading.FromNow > 0 || reading.EarlyDays > 0 || reading.Before > 0
		earlyDays, earlyOnly := reminders.OnlyEarly(message)
		before, beforeOnly := reminders.OnlyBefore(message)
		switch {
		case asks.IsYes(message) && !readSomething:
			return desk.keep(ctx, userID, session, *proposal, now)
		case vaguelyEarlier.MatchString(message):
			return howMuchEarlier
		case earlyOnly:
			// "Един ден по-рано": only the early sending changes, by the code (reminders/early.go).
			return desk.proposeEarly(ctx, userID, session, *proposal, now, func(d reminders.Draft) reminders.Draft {
				d.Rule.EarlyDays = earlyDays
				return d
			})
		case beforeOnly:
			// "Два часа по-рано" (reminders/before.go).
			return desk.proposeEarly(ctx, userID, session, *proposal, now, func(d reminders.Draft) reminders.Draft {
				d, _ = reminders.WithBefore(d, before)
				return d
			})
		case asks.IsNo(message) && !readSomething && utf8.RuneCountInString(message) <= 15,
			removeIt.MatchString(message):
			logDropped(ctx, "reminder", desk.Store.DropProposed(ctx, userID, session))
			metrics.Reminders.WithLabelValues("declined").Inc()
			return "Добре, няма да го записвам."
		case utf8.RuneCountInString(message) <= correctionMaxRunes && (readSomething || correctionOpening.MatchString(message) || forced):
			// A correction of the proposal: the model reads it with the proposal before it.
			d := reminders.Draft{Text: proposal.Text, Rule: proposal.Rule, Next: proposal.Next, Early: proposal.Early}
			earlier = []reminders.Turn{{Role: "assistant", Content: reminders.ProposalText(d, now, desk.Loc, false)}}
			base = proposal
			forced = true
		default:
			// Something else: the proposal is not left to be kept by a later "да".
			logDropped(ctx, "reminder", desk.Store.DropProposed(ctx, userID, session))
			metrics.Reminders.WithLabelValues("declined").Inc()
		}
	}

	if earlier == nil {
		justKept := keptJustNow(history)
		var old *reminders.Reminder
		switch {
		case asksForReminderList(message):
			return desk.list(ctx, userID, now)
		case asksToRemoveReminder(message) || removesFromList(history, message) || justKept != "" && removeIt.MatchString(message):
			return desk.remove(ctx, userID, message, justKept, now)
		case remindNoMore.MatchString(message):
			return desk.removeNamed(ctx, userID, message)
		case asksToChangeReminder(message) || changesFromList(history, message):
			var answer string
			if old, answer = desk.toChange(ctx, userID, message, justKept, now); old == nil {
				return answer
			}
		default:
			old = desk.movesKept(ctx, userID, message, justKept, now)
		}
		if old != nil {
			d := reminders.Draft{Text: old.Text, Rule: old.Rule, Next: old.Next, Early: old.Early}
			earlier = []reminders.Turn{{Role: "assistant", Content: reminders.ProposalText(d, now, desk.Loc, false)}}
			base = &reminders.Reminder{ID: old.ID, Text: old.Text, Rule: old.Rule, Next: old.Next, Early: old.Early, Replaces: old.ID}
			forced, button = true, true
		}
	}
	// "Искам да го запишеш като напомняне" right after a photo the code read: the model reads the
	// reminder from the text of the photo too (P118: it answered that there was no date in it).
	toRead := message
	if earlier == nil {
		if text, ok := a.attachedTextToRemind(ctx, userID, session, message, history, now); ok {
			toRead = message + "\n\n" + text
			forced, button = true, true
		}
	}
	// "Да, за утре в 9:00" after "кажи ми и ще го запиша" (reminder_offer.go).
	offered := false
	if earlier == nil && !forced && !asksForReminderAt(message, now, desk.Loc) {
		if earlier, offered = offeredToNote(history, message, now, desk.Loc); !offered {
			return ""
		}
		toRead = offerTaken + message
	}
	// "Напомни ми за концерта предния ден в 18": its day stands in what was said before (reminder_day.go).
	var saidDays []reminders.Day
	if earlier == nil && !forced && !offered && toRead == message {
		var said string
		if said, saidDays = a.saidDayOf(ctx, userID, session, message, history, now, desk.Loc); said != "" {
			toRead = withSaidDay(message, said)
		}
	}
	wake := earlier == nil && wakeAsk.MatchString(message)
	if earlier == nil && !reminderVerbs.MatchString(message) && asksToBeTold(message, now, desk.Loc) {
		toRead = saidTaken + toRead
	}

	fields, err := desk.Extractor.Extract(ctx, toRead, earlier, now, desk.Loc)
	if err != nil {
		metrics.Reminders.WithLabelValues("extract_failed").Inc()
		slog.WarnContext(ctx, "the request for a reminder could not be read", "err", err)
		return "Не успях да разчета напомнянето — моделът не отговори както трябва. Опитай пак след малко " +
			"(например „напомни ми утре в 9 да платя тока“). Нищо не е записано."
	}
	if wake && wakeAsk.MatchString(fields.Text) {
		fields.Text = wakeText
	}
	if base == nil && fields.IsReminder && reminders.NamesNothing(fields.Text) {
		// "Напомни ми пак след час", under the reminder that just came.
		fields.Text = sentJustNow(history)
	}
	if len(saidDays) > 0 && fields.IsReminder {
		var ok bool
		if fields, ok = dayFrom(message, fields, saidDays, now, desk.Loc); !ok {
			metrics.Reminders.WithLabelValues("problem_no_day").Inc()
			return noDayText
		}
	}
	keepEarly := 0
	if base != nil {
		keepEarly = base.Rule.EarlyDays
		fields = reminders.KeepBefore(reminders.KeepRepeat(fields, message, base.Rule), base.Text, base.Rule)
	}
	draft, problem := reminders.Build(fields, message, now, desk.Loc, keepEarly)
	if base != nil && base.Replaces != 0 {
		// A change, or a correction of the proposal of a change: after the yes the old one goes.
		draft.Replaces = base.Replaces
		draft.Was = desk.whenOf(ctx, userID, base.Replaces, now)
		if problem == "" && draft.Text == base.Text && draft.Rule == base.Rule && proposal == nil {
			return "Напомнянето „" + base.Text + "“ вече е така — " + draft.Was + ". Нищо не променям."
		}
		if problem == reminders.NotReminder || problem == reminders.NoText {
			metrics.Reminders.WithLabelValues("problem_" + problem).Inc()
			return "Не разбрах какво да променя в напомнянето „" + base.Text + "“. Кажи го с новия ден или час, " +
				"например „промени напомнянето за " + base.Text + " — в 10:30“. Нищо не е променено."
		}
	}
	if offered && problem != "" {
		// What she offered to note was no reminder, or its day is over: the model answers.
		metrics.Reminders.WithLabelValues("problem_" + problem).Inc()
		return ""
	}
	if problem == reminders.NotReminder && !button {
		// "напомни ми …" that asks for something else, or a message after a proposal that is no
		// correction of it ("а какво е времето?"): the model answers, and the proposal is dropped.
		if earlier != nil {
			_ = desk.Store.DropProposed(ctx, userID, session)
		}
		metrics.Reminders.WithLabelValues("problem_" + problem).Inc()
		return ""
	}
	if problem != "" {
		metrics.Reminders.WithLabelValues("problem_" + problem).Inc()
		return reminders.ProblemText(problem, draft, desk.Loc)
	}
	if earlier == nil && len(saidDays) == 0 && wantsUnknownDay(message, draft, now, desk.Loc) {
		metrics.Reminders.WithLabelValues("problem_no_day").Inc()
		return noDayText
	}
	for _, c := range draft.Corrected {
		metrics.Reminders.WithLabelValues("corrected_" + c).Inc()
	}
	if len(draft.Corrected) > 0 {
		slog.InfoContext(ctx, "the code corrected the reminder the model read", "corrected", draft.Corrected,
			"model_date", fields.Date, "model_time", fields.Time, "model_minutes_from_now", fields.MinutesFromNow)
	}
	if base == nil {
		if kept, ok := desk.keptAlready(ctx, userID, draft); ok {
			metrics.Reminders.WithLabelValues("kept_already").Inc()
			return fmt.Sprintf("Това вече ти е записано: „%s“ — %s. Ще ти напомня тогава, второ не добавям.", kept.Text, reminders.WhenText(kept.Rule, kept.Next, now, desk.Loc))
		}
	}
	if _, err := desk.Store.Propose(ctx, userID, session, draft); err != nil {
		slog.WarnContext(ctx, "the proposed reminder could not be stored", "err", err)
		return "Не успях да запазя напомнянето (грешка в базата). Опитай пак след малко. Нищо не е записано."
	}
	metrics.Reminders.WithLabelValues("proposed").Inc()
	// The "да" that follows is for the reminder, not for a task or a bill that waited (the button of
	// the reminders skips the answers that would have dropped them).
	a.DropOtherProposals(ctx, userID, session, proposalReminder)
	text := reminders.ProposalText(draft, now, desk.Loc, desk.hasTelegram(ctx, userID, session))
	if wake {
		text += wakeNote
	}
	return text + besidesNote(message)
}

// proposeEarly proposes again the reminder p with nothing but its early sending changed by change, with no
// model (reminders.WithEarly).
func (d *ReminderDesk) proposeEarly(ctx context.Context, userID uuid.UUID, session string, p reminders.Reminder, now time.Time, change func(reminders.Draft) reminders.Draft) string {
	changed := change(reminders.Draft{Text: p.Text, Rule: p.Rule})
	draft, problem := reminders.WithEarly(changed, changed.Rule.EarlyDays, now, d.Loc)
	if p.Replaces != 0 {
		draft.Replaces = p.Replaces
		draft.Was = d.whenOf(ctx, userID, p.Replaces, now)
	}
	if problem != "" {
		metrics.Reminders.WithLabelValues("problem_" + problem).Inc()
		return reminders.ProblemText(problem, draft, d.Loc)
	}
	if _, err := d.Store.Propose(ctx, userID, session, draft); err != nil {
		slog.WarnContext(ctx, "the proposed reminder could not be stored", "err", err)
		return "Не успях да запазя напомнянето (грешка в базата). Опитай пак след малко. Нищо не е записано."
	}
	metrics.Reminders.WithLabelValues("proposed").Inc()
	return reminders.ProposalText(draft, now, d.Loc, d.hasTelegram(ctx, userID, session))
}

// keep makes the proposal a reminder, after the person's yes.
func (d *ReminderDesk) keep(ctx context.Context, userID uuid.UUID, session string, p reminders.Reminder, now time.Time) string {
	kept, ok, err := d.Store.Activate(ctx, userID, p, now, d.Loc)
	if errors.Is(err, reminders.ErrGone) {
		return "Това напомняне вече е записано (или отказано). Кажи „какви напомняния имам?“, за да ги видиш."
	}
	if err != nil {
		slog.WarnContext(ctx, "the reminder could not be kept", "err", err)
		return "Не успях да запиша напомнянето (грешка в базата). Опитай пак след малко."
	}
	if !ok {
		return "Докато чаках „да“, времето на напомнянето мина, затова не го записах. Кажи ми го пак с новото време."
	}
	metrics.Reminders.WithLabelValues("kept").Inc()
	if d.Wake != nil {
		d.Wake()
	}
	where := "тук, в разговора"
	if d.hasTelegram(ctx, userID, session) {
		where = "в Telegram и тук, в разговора"
	}
	if p.Replaces != 0 {
		metrics.Reminders.WithLabelValues("changed").Inc()
		return fmt.Sprintf("Промених напомнянето ✅ „%s“ — %s. Старото време е махнато. Ще дойде %s.",
			kept.Text, reminders.WhenText(kept.Rule, kept.Next, now, d.Loc), where)
	}
	return fmt.Sprintf("Записах ✅ Ще ти напомня „%s“ — %s. Ще дойде %s.\n"+
		"Ако компютърът е изключен в този час, напомнянето идва при следващото пускане, със „закъсняло“. "+
		"„Какви напомняния имам?“ ги показва, „махни …“ маха едно.",
		kept.Text, reminders.WhenText(kept.Rule, kept.Next, now, d.Loc), where)
}

// hasTelegram tells whether a reminder of the conversation reaches the person's Telegram too.
func (d *ReminderDesk) hasTelegram(ctx context.Context, userID uuid.UUID, session string) bool {
	if api.IsTelegramSession(session) {
		return true
	}
	_, ok, err := d.Store.TelegramChat(ctx, userID)
	return err == nil && ok
}

// list is the answer to "какви напомняния имам?".
func (d *ReminderDesk) list(ctx context.Context, userID uuid.UUID, now time.Time) string {
	active, err := d.Store.Active(ctx, userID)
	if err != nil {
		slog.WarnContext(ctx, "could not list the reminders", "err", err)
		return "Не успях да прочета напомнянията (грешка в базата). Опитай пак след малко."
	}
	metrics.Reminders.WithLabelValues("listed").Inc()
	if len(active) == 0 {
		return "Нямаш записани напомняния. Кажи ми например „напомни ми утре в 9 да платя тока“ или „всеки понеделник в 8 да проверя пощата“."
	}
	return listText(active, now, d.Loc)
}

// reminderListHead begins the list, so that "махни 2" right after it is read against it; so do
// reminderPickHead (a choice between reminders) and reminderGuessHead (a reminder that matched in
// part). reminderListEnd ends the list, also where an answer puts it after a sentence of its own
// ("Не намерих такова напомняне. Напомнянията ти …").
const (
	reminderListHead  = "Напомнянията ти"
	reminderPickHead  = "Кое от тези да махна?"
	reminderGuessHead = "Не намерих точно такова напомняне."
	reminderListEnd   = "За да махнеш едно: „махни 2“ или „махни напомнянето за …“."
	// reminderChangeHead begins the choice between reminders a change matched (toChange).
	reminderChangeHead = "Кое от тези да променя?"
)

// changeNumberFirst: "промени 2 — в 10:30", the answer toChange asks for, opens with the verb and the
// number of the list.
var changeNumberFirst = regexp.MustCompile(`(?i)^\s*(?:промени|смени|премести|измени|поправи)\s+(?:напомнянето\s+)?(?:номер\s+|№\s*)?\d{1,2}(?:[^\d:.]|$)`)

// changesFromList tells whether "промени 2 — в 10:30" answers the list of the reminders or the choice
// of toChange that the code gave last. It has no "напомн", so before it went to the model, which said
// "Промених" with nothing changed (review 2026-12-19, #5).
func changesFromList(history []openai.ChatCompletionMessage, message string) bool {
	if !changeNumberFirst.MatchString(message) || utf8.RuneCountInString(message) > correctionMaxRunes {
		return false
	}
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Role == openai.ChatMessageRoleAssistant {
			last := strings.TrimSpace(history[i].Content)
			return strings.HasPrefix(last, reminderChangeHead) || strings.HasPrefix(last, reminderListHead) ||
				strings.Contains(last, reminderListEnd)
		}
	}
	return false
}

// listText is the list of the active reminders, the first reminderListed of them, each with when it comes
// next.
func listText(active []reminders.Reminder, now time.Time, loc *time.Location) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s (%d):\n", reminderListHead, len(active))
	for i, r := range active {
		if i == reminderListed {
			fmt.Fprintf(&b, "… и още %d\n", len(active)-reminderListed)
			break
		}
		when := reminders.NextText(r, now, loc)
		if rep := reminders.RepeatText(r.Rule); rep != "" {
			when = rep + "; следващото — " + when
		}
		fmt.Fprintf(&b, "%d. „%s“ — %s\n", i+1, r.Text, when)
	}
	b.WriteString("\n" + reminderListEnd)
	return b.String()
}

// removesFromList tells whether a short "махни 2" answers the list of the reminders (or the choice
// between some of them) that the code gave last in this conversation.
func removesFromList(history []openai.ChatCompletionMessage, message string) bool {
	if !removeNumber.MatchString(message) {
		return false
	}
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Role == openai.ChatMessageRoleAssistant {
			last := strings.TrimSpace(history[i].Content)
			for _, head := range []string{reminderListHead, reminderPickHead, reminderGuessHead} {
				if strings.HasPrefix(last, head) {
					return true
				}
			}
			return strings.Contains(last, reminderListEnd)
		}
	}
	return false
}

// remove is the answer to "махни напомнянето за тока" and "махни 2". justKept is the text of the reminder
// the last answer kept: "махни го" and "махни напомнянето" right after it are for that one.
func (d *ReminderDesk) remove(ctx context.Context, userID uuid.UUID, message, justKept string, now time.Time) string {
	active, err := d.Store.Active(ctx, userID)
	if err != nil {
		slog.WarnContext(ctx, "could not list the reminders", "err", err)
		return "Не успях да прочета напомнянията (грешка в базата). Опитай пак след малко."
	}
	if len(active) == 0 {
		return "Нямаш записани напомняния, няма какво да махна."
	}
	var pick []reminders.Reminder
	whole := true
	if m := removeNumber.FindStringSubmatch(message); m != nil {
		n, _ := strconv.Atoi(m[1])
		if n < 1 || n > len(active) {
			return fmt.Sprintf("Нямам напомняне с номер %d. ", n) + listText(active, now, d.Loc)
		}
		pick = []reminders.Reminder{active[n-1]}
	} else if it := withText(active, justKept); it != nil && len(reminderNames(message)) == 0 {
		pick = []reminders.Reminder{*it}
	} else {
		pick, whole = matchingReminders(active, message)
	}
	switch {
	case len(pick) == 0:
		return "Не намерих такова напомняне. " + listText(active, now, d.Loc)
	case len(pick) == 1 && !whole:
		// "махни напомнянето за <one insurance>" shared one word of three with the
		// reminder of another insurance, and that one was removed (2026-12-01, 18:31): a guess is
		// asked, not done.
		metrics.Reminders.WithLabelValues("remove_asked").Inc()
		return fmt.Sprintf("%s Най-близкото е:\n%d. „%s“ — %s\n"+
			"Съвпада само част от думите, затова не го махам. Ако е то, кажи „махни %d“.",
			reminderGuessHead, listIndex(active, pick[0]), pick[0].Text, reminders.AtText(pick[0].Next, now, d.Loc), listIndex(active, pick[0]))
	case len(pick) == 1:
		return d.cancel(ctx, userID, pick[0])
	}
	var b strings.Builder
	b.WriteString(reminderPickHead + " Кажи „махни“ и номера му:\n")
	for _, r := range pick {
		fmt.Fprintf(&b, "%d. „%s“ — %s\n", listIndex(active, r), r.Text, reminders.AtText(r.Next, now, d.Loc))
	}
	return strings.TrimRight(b.String(), "\n")
}

func (d *ReminderDesk) cancel(ctx context.Context, userID uuid.UUID, r reminders.Reminder) string {
	ok, err := d.Store.Cancel(ctx, userID, r.ID)
	if err != nil || !ok {
		slog.WarnContext(ctx, "could not cancel the reminder", "err", err, "found", ok)
		return "Не успях да махна напомнянето. Опитай пак след малко."
	}
	metrics.Reminders.WithLabelValues("cancelled").Inc()
	return fmt.Sprintf("Махнах напомнянето „%s“ ✅", r.Text)
}

// removeNamed is the answer to "не ми напомняй повече за хляба": the reminder goes when all the words
// name it and it is the only one. "" for the model, as "не ми напомняй за нея" is.
func (d *ReminderDesk) removeNamed(ctx context.Context, userID uuid.UUID, message string) string {
	names := reminderNames(message)
	if len(names) == 0 || utf8.RuneCountInString(message) > correctionMaxRunes {
		return ""
	}
	active, err := d.Store.Active(ctx, userID)
	if err != nil {
		slog.WarnContext(ctx, "could not list the reminders", "err", err)
		return ""
	}
	if pick, whole := remindersNamed(active, names); whole && len(pick) == 1 {
		return d.cancel(ctx, userID, pick[0])
	}
	return ""
}

var (
	// remindOfItWords: "запиши го като напомняне", "направи от това напомняне", "напомни ми за това".
	remindOfItWords = regexp.MustCompile(`(?i)(?:(?:^|[^\p{L}])(?:запиш|запаз|направ|сложи|добав|създа)\p{L}*\s+(?:\p{L}+\s+){0,3}?напомнян|` +
		`напомн\p{L}*\s+(?:ми\s+)?(?:за\s+)?(?:това|него|нея|тях)(?:[^\p{L}]|$))`)
	// attachedTextName: the name the code gave the text it read from an upload, in its answer
	// ("Прочетения текст прикачих към разговора като „снимка.jpg.txt“", bills/service.go).
	attachedTextName = regexp.MustCompile(`прикачих към разговора като „([^“]+)“`)
)

// attachedTextMaxRunes bounds the text of a photo given to the reader of a reminder.
const attachedTextMaxRunes = 2000

// attachedTextToRemind is the text read from an upload, when the message asks to make a reminder of
// "it" and the last answer is the code's, which attached that text; ok is false otherwise.
func (a *Answers) attachedTextToRemind(ctx context.Context, userID uuid.UUID, session, message string, history []openai.ChatCompletionMessage, now time.Time) (string, bool) {
	if a.Attachments == nil || utf8.RuneCountInString(message) > correctionMaxRunes || !remindOfItWords.MatchString(message) || claims.MentionsFile(message) {
		return "", false
	}
	if r := reminders.Read(message, now, reminders.Location()); r.Day != nil || r.FromNow > 0 {
		return "", false // the message has its own day
	}
	var last string
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Role == openai.ChatMessageRoleAssistant {
			last = history[i].Content
			break
		}
	}
	m := attachedTextName.FindStringSubmatch(last)
	if m == nil {
		return "", false
	}
	f, err := a.Attachments.Find(ctx, userID, session, m[1])
	if err != nil {
		slog.WarnContext(ctx, "the text of the upload to make a reminder of could not be read", "err", err)
		return "", false
	}
	return textutil.Cut(f.Content, attachedTextMaxRunes, "…"), true
}

// changeNumber: "промени 2 …", "премести напомнянето 2 в 10" name a reminder of the list by its number.
var changeNumber = regexp.MustCompile(`(?i)(?:промени|смени|премести|измени|поправи)\s+(?:напомнянето\s+)?(?:№\s*)?(\d{1,2})(?:[^\d:.]|$)`)

// toChange finds the kept reminder a request to change names; when it finds none or more than one,
// old is nil and answer says so.
func (d *ReminderDesk) toChange(ctx context.Context, userID uuid.UUID, message, justKept string, now time.Time) (old *reminders.Reminder, answer string) {
	active, err := d.Store.Active(ctx, userID)
	if err != nil {
		slog.WarnContext(ctx, "could not list the reminders", "err", err)
		return nil, "Не успях да прочета напомнянията (грешка в базата). Опитай пак след малко."
	}
	if len(active) == 0 {
		return nil, "Нямаш записани напомняния, няма какво да променя. Кажи ми например „напомни ми утре в 9 да платя тока“."
	}
	var pick []reminders.Reminder
	if m := changeNumber.FindStringSubmatch(message); m != nil {
		if n, _ := strconv.Atoi(m[1]); n >= 1 && n <= len(active) {
			pick = []reminders.Reminder{active[n-1]}
		}
	}
	switch {
	case pick != nil:
	case len(reminderNames(message)) == 0 && withText(active, justKept) != nil:
		pick = []reminders.Reminder{*withText(active, justKept)}
	case len(reminderNames(message)) == 0:
		// "промени напомнянето", "искам да променя едно напомняне": no reminder named - each is a
		// choice (the live check of 2026-12-20 got "Не намерих такова напомняне").
		pick = active
	default:
		// Not every word has to match: the request has the new time in it too, and the person sees
		// the reminder that is changed, the old time and the new, before the yes.
		pick, _ = matchingReminders(active, message)
	}
	switch len(pick) {
	case 0:
		return nil, "Не намерих такова напомняне. " + listText(active, now, d.Loc)
	case 1:
		return &pick[0], ""
	}
	var b strings.Builder
	b.WriteString(reminderChangeHead + " Кажи го с номера му, например „промени 2 — в 10:30“:\n")
	for _, r := range pick {
		fmt.Fprintf(&b, "%d. „%s“ — %s\n", listIndex(active, r), r.Text, reminders.NextText(r, now, d.Loc))
	}
	return nil, strings.TrimRight(b.String(), "\n")
}

// whenOf says when the kept reminder id comes, "" when it is not kept any more.
func (d *ReminderDesk) whenOf(ctx context.Context, userID uuid.UUID, id int64, now time.Time) string {
	active, err := d.Store.Active(ctx, userID)
	if err != nil {
		return ""
	}
	for _, r := range active {
		if r.ID == id {
			return reminders.WhenText(r.Rule, r.Next, now, d.Loc)
		}
	}
	return ""
}

// listIndex is the number of r in the list of the reminders ("махни 2").
func listIndex(active []reminders.Reminder, r reminders.Reminder) int {
	for i, a := range active {
		if a.ID == r.ID {
			return i + 1
		}
	}
	return 0
}
