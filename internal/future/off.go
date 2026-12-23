package future

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/llm"
	"go-monolith/internal/reminders"
	"go-monolith/internal/textutil"
)

// An event that will not be, or not on its day ("Отмениха интервюто", "Преместиха интервюто за
// вторник в 10"). Before (P176, 2026-12-23) the event stayed as it was told first: after its day
// Lili asked how the interview went that never was, and one moved to another day was kept twice.
//
// The words of the code pick the message, the name of the event ties it to one that waits, and the
// local model says yes or no ("заради интервюто отмениха почивката" is not about the interview). The
// new day and hour are read by the code alone.

// Change is what a message does to an event that waits.
type Change int

// The changes: none, the event is called off, the event is moved.
const (
	NoChange Change = iota
	CalledOff
	Moved
)

var (
	// offWords: it will not be.
	offWords = regexp.MustCompile(`(?i)` + word + `(?:отмен(?:иха|или|их|ихме|яват|ят|ила|ил|ен|ена|ено|ени)|отпад(?:на|нал|нала|нало|а)|пропад(?:на|нал|нала|нало|а)|отказ(?:аха|ах|ахме|али|ала|ал|вам\s+се)|` +
		`(?:няма\s+да|нема\s+да)\s+(?:го\s+|я\s+|се\s+|ми\s+|ме\s+)?(?:ходя|ида|отида|отивам|пътувам|летя|замина|заминавам|явя|явявам|има|правя|правим|пътуваме|летим|ходим|оперират|състои)|` +
		`cancel(?:l?ed|s)?|called\s+off|(?:am|'m|are|is)\s+not\s+going)` + wordEnd)
	// movedWords: it will be on another day or at another hour.
	movedWords = regexp.MustCompile(`(?i)` + word + `(?:премест(?:иха|или|их|ихме|ен|ена|ено|ени)|измест(?:иха|или|их|ен|ена|ено)|отлож(?:иха|или|их|ихме|ен|ена|ено|ени)|пренасроч(?:иха|или|их|ен|ена|ено)|смениха\s+(?:датата|деня|часа)|moved|postponed|rescheduled)` + wordEnd)
	// offIt: the event is only pointed at ("Отмениха го").
	offIt = regexp.MustCompile(`(?i)` + word + `(?:го|я|it)` + wordEnd)
	// movedClock: "за 14 часа", "за 14:30".
	movedClock = regexp.MustCompile(`(?i)` + word + `(?:за|на)\s+(\d{1,2})(?:[:.](\d{2}))?\s*(?:ч\.?|часа)` + wordEnd)
	// weekdaySaid: the new day by its name. The group says that it is of another week.
	weekdaySaid = regexp.MustCompile(`(?i)` + word + `(?:((?:следващ|друг)\p{L}*)\s+)?(?:понеделник|вторник|сряда|четвъртък|петък|събота|неделя)` + wordEnd)
	// otherWeek says the same after the day: "за вторник другата седмица".
	otherWeek = regexp.MustCompile(`(?i)` + word + `(?:следващата|другата)\s+седмица` + wordEnd)
	// nearDay: a day named by how far it is.
	nearDay = regexp.MustCompile(`(?i)` + word + `(?:днес|довечера|утре|вдругиден|след\s+\S+\s+(?:дни|дена|ден|седмиц\p{L}*)|след\s+седмица|today|tomorrow)` + wordEnd)
	// putOffWords: later than it was, never earlier.
	putOffWords = regexp.MustCompile(`(?i)` + word + `(?:отлож\p{L}+|postponed)` + wordEnd)
	// leavingDay: the day being left, in "от петък за вторник".
	leavingDay = regexp.MustCompile(`(?i)(^|[^\p{L}])от\s+(?:понеделник|вторник|сряда|четвъртък|петък|събота|неделя|днес|утре|вдругиден|\d{1,2}(?:[.:]\d{2}|\s*(?:-?\s*ти|-?\s*ви|-?\s*ри|-?\s*ми)?\s+\p{L}+)?)\s+(за|на)([^\p{L}]|$)`)
)

// offMaxRunes: a longer message tells a story, and which event it is about is a guess.
const offMaxRunes = 240

// SaysOff tells what the words of a message may do to an event of his; a question does nothing.
func SaysOff(message string) Change {
	if utf8.RuneCountInString(message) > offMaxRunes || strings.Contains(message, "?") || remindWords.MatchString(message) {
		return NoChange
	}
	switch {
	case movedWords.MatchString(message):
		return Moved
	case offWords.MatchString(message):
		return CalledOff
	}
	return NoChange
}

// offItMaxRunes and offItWords: a message that points at an event is short.
const (
	offItMaxRunes = 60
	offItWords    = 2
)

// OnlyPoints tells whether a message may call an event off or move it without its name ("Отмениха
// го.", "Отпадна", "Преместиха го за вторник в 10"): it is short, and "го" or no other word is there.
func OnlyPoints(message string) bool {
	return utf8.RuneCountInString(message) <= offItMaxRunes && (offIt.MatchString(message) || len(strings.Fields(message)) <= offItWords)
}

// MovedTo is e on the day and at the hour the message gives; ok false when it gives neither. With a
// new day and no hour the old hour does not stay: nobody said it does.
func MovedTo(e Event, message string, now time.Time, loc *time.Location) (Event, bool) {
	message = leavingDay.ReplaceAllString(message, "$1$2$3")
	r := reminders.Read(message, now, loc)
	if m := movedClock.FindStringSubmatch(message); r.Minute == nil && m != nil {
		h, _ := strconv.Atoi(m[1])
		mm, _ := strconv.Atoi(m[2]) // "" is 0
		if h <= 23 && mm <= 59 {
			minute := h*60 + mm
			r.Minute = &minute
		}
	}
	to := e
	switch {
	case r.Day != nil:
		to.Day, to.Minute = weekOf(*r.Day, e, message, reminders.DayOf(now, loc)), r.Minute
	case r.Minute != nil:
		to.Minute = r.Minute
	default:
		return Event{}, false
	}
	today := reminders.DayOf(now, loc)
	if to.Day.Before(today) || today.AddDays(AheadDays).Before(to.Day) || !to.OverAt(loc).After(now) || (to.Day == e.Day && sameMinute(to.Minute, e.Minute)) {
		return Event{}, false
	}
	return to, true
}

// weekOf is the day the message means by the name of a weekday, of which day is the nearest: "преместиха
// интервюто за вторник", said on Monday of an interview on Friday, is no tomorrow - that has a word of its
// own (P176, group 3, 2026-12-23: it was put on the next day and was over before he went). A day by its
// date, by "утре" or by a count stays.
func weekOf(day reminders.Day, e Event, message string, today reminders.Day) reminders.Day {
	m := weekdaySaid.FindStringSubmatch(message)
	if _, written := reminders.WrittenDate(message, today.Time(0, time.UTC), time.UTC); m == nil || written || nearDay.MatchString(message) {
		return day
	}
	another := m[1] != "" || otherWeek.MatchString(message)
	sunday := today.AddDays((7 - int(today.Weekday())) % 7)
	switch {
	case another && !sunday.Before(day),
		putOffWords.MatchString(message) && !e.Day.Before(day),
		!another && day == today.AddDays(1) && day.Before(e.Day):
		return day.AddDays(7)
	}
	return day
}

func sameMinute(a, b *int) bool { return a == b || a != nil && b != nil && *a == *b }

// RemovedLine is the line under the answer that let an event go.
func RemovedLine(e Event) string {
	return "📅 Махнах „" + e.What + "“ (" + e.When() + ") — няма да питам как е минало."
}

const offPrompt = `You read one message a person wrote in a chat. This is noted for the person: „%s“, %s. Decide whether the message says that THIS event will not take place, that the person will not go to it, or that it is moved to another day or hour. Answer with the JSON only.

- off: true when the event itself is cancelled, falls through, is put off or moved, or the person will not go to it: "отмениха го", "няма да ходя", "преместиха го за вторник". false when something ELSE is cancelled or moved, even because of the event ("отмених почивката заради интервюто"); for "if", a worry, a wish or a joke; and when the event still stands.`

func offSchema() json.RawMessage {
	raw, _ := json.Marshal(map[string]any{
		"type":                 "object",
		"properties":           map[string]any{"off": map[string]any{"type": "boolean"}},
		"required":             []string{"off"},
		"additionalProperties": false,
	})
	return raw
}

// Off asks the model whether message calls the event off or moves it. what and when are the event as
// the person knows it.
func (r *Reader) Off(ctx context.Context, message, what, when string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	resp, err := r.llm.ChatWithJSONSchema(llm.WithBackground(ctx), openai.ChatCompletionRequest{
		Messages: []openai.ChatCompletionMessage{
			{Role: openai.ChatMessageRoleSystem, Content: fmt.Sprintf(offPrompt, what, when)},
			{Role: openai.ChatMessageRoleUser, Content: message},
		},
		//lint:ignore SA1019 llama-server reads max_tokens; max_completion_tokens is OpenAI's own name.
		MaxTokens:   20,
		Temperature: 0,
	}, offSchema())
	if err != nil {
		return false, err
	}
	if len(resp.Choices) == 0 {
		return false, fmt.Errorf("the model gave no answer")
	}
	var f struct {
		Off *bool `json:"off"`
	}
	if err := json.Unmarshal([]byte(textutil.StripCodeFence(resp.Choices[0].Message.Content)), &f); err != nil {
		return false, fmt.Errorf("the answer is not the JSON asked for: %w", err)
	}
	if f.Off == nil {
		return false, fmt.Errorf("the answer has no field off")
	}
	return *f.Off, nil
}
