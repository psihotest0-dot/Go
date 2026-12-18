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

// readTimeout bounds the call of the model that reads a candidate.
const readTimeout = 60 * time.Second

// MaxWhatRunes bounds what an event is called (the column allows 80).
const MaxWhatRunes = 60

// AheadDays: an event further ahead than this is not kept.
const AheadDays = 183

// Reader asks the model what event a candidate tells. It is a call of its own with a short prompt,
// the clock and the days written out, like the reading of a reminder.
type Reader struct {
	llm llm.LLMClient
}

// NewReader returns a reader that asks client (the local model).
func NewReader(client llm.LLMClient) *Reader { return &Reader{llm: client} }

// readPrompt: measured 2026-12-18 with "someone else's event" left out (18 of 20, 0 of 20 false);
// the owner then counted the events of others he takes part in.
const readPrompt = `You read one message a person wrote in a chat. Decide whether it tells of an important event of the person's future that has a day: a doctor's appointment, a scan or a medical test, an operation, a stay in hospital, an exam, a job interview, a trip or a flight, a wedding or a funeral, a court or notary appointment. Answer with the JSON only.

Now: %s (the person's clock).
The days:
%s
Fields:
- is_event: true when the person tells that THEY will have or take part in such an event on a day still to come. Someone else's event the person goes to or takes part in counts: "сватбата на брат ми", "водя котката на ветеринар", "карам мама на лекар". false for the past ("вчера бях на лекар", "на 14-ти бях на скенер"), for "if" ("ако не ми мине, ще ида на лекар"), for a question, for news about someone else the person does not take part in, for everyday plans (work, shopping, cleaning, a film, a visit to the family), and for a request to be reminded.
- what: the event in Bulgarian, 2 to 6 words, without the day or the hour: "скенер за синузит", "час при зъболекаря", "сватбата на брат ми".
- date: YYYY-MM-DD. Take "днес", "утре", "в петък" from the list of the days. A date without a year that has passed this year is next year.
- time: HH:MM on a 24-hour clock when the hour is said ("в 3 следобед" = 15:00, "от 16:00" = 16:00), otherwise "".
- heavy: true for something that may bring bad news or pain: a hospital, an operation, a scan, a medical test, a funeral, a court case. false otherwise.`

func readSchema() json.RawMessage {
	raw, _ := json.Marshal(map[string]any{
		"type": "object",
		"properties": map[string]any{
			"is_event": map[string]any{"type": "boolean"},
			"what":     map[string]any{"type": "string", "maxLength": 80},
			"date":     map[string]any{"type": "string", "maxLength": 10},
			"time":     map[string]any{"type": "string", "maxLength": 5},
			"heavy":    map[string]any{"type": "boolean"},
		},
		"required":             []string{"is_event", "what", "date", "time", "heavy"},
		"additionalProperties": false,
	})
	return raw
}

// Fields are what the model reads in a candidate.
type Fields struct {
	IsEvent bool   `json:"is_event"`
	What    string `json:"what"`
	Date    string `json:"date"`
	Time    string `json:"time"`
	Heavy   bool   `json:"heavy"`
}

// Read asks the model about message, written at now.
func (r *Reader) Read(ctx context.Context, message string, now time.Time, loc *time.Location) (Fields, error) {
	local := now.In(loc)
	clock := fmt.Sprintf("%s, %s, %s", reminders.WeekdayName(local.Weekday()), reminders.DayOf(now, loc), local.Format("15:04"))
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	resp, err := r.llm.ChatWithJSONSchema(llm.WithBackground(ctx), openai.ChatCompletionRequest{
		Messages: []openai.ChatCompletionMessage{
			{Role: openai.ChatMessageRoleSystem, Content: fmt.Sprintf(readPrompt, clock, reminders.DaysTable(now, loc))},
			{Role: openai.ChatMessageRoleUser, Content: message},
		},
		//lint:ignore SA1019 llama-server reads max_tokens; max_completion_tokens is OpenAI's own name.
		MaxTokens:   200,
		Temperature: 0.1,
	}, readSchema())
	if err != nil {
		return Fields{}, err
	}
	if len(resp.Choices) == 0 {
		return Fields{}, fmt.Errorf("the model gave no answer")
	}
	content := textutil.StripCodeFence(resp.Choices[0].Message.Content)
	var f Fields
	if err := json.Unmarshal([]byte(content), &f); err != nil {
		return Fields{}, fmt.Errorf("the answer is not the JSON asked for (finish reason %q, %d characters): %w",
			resp.Choices[0].FinishReason, len(content), err)
	}
	return f, nil
}

// Check makes the event of the model's fields, with the day and the hour the code read (day,
// minute: Candidate) winning over the model's; why tells why there is none. The day must be from
// today to AheadDays ahead, and an event of today must not be over. The model's hour is kept only
// when its number is in the message: for "в понеделник сутринта водя котката на ветеринар" it
// gave 09:00 (run 3 of the measurement).
func Check(f Fields, message string, day *reminders.Day, minute *int, now time.Time, loc *time.Location) (e Event, why string) {
	if !f.IsEvent {
		return Event{}, "not_event"
	}
	what := strings.Join(strings.Fields(strings.Trim(f.What, `"„“ .`)), " ")
	if what == "" || utf8.RuneCountInString(what) > MaxWhatRunes {
		return Event{}, "what"
	}
	e = Event{What: what, Heavy: f.Heavy}
	switch d, ok := reminders.ParseDay(f.Date); {
	case day != nil:
		e.Day = *day
	case ok:
		e.Day = d
	default:
		return Event{}, "no_day"
	}
	today := reminders.DayOf(now, loc)
	if e.Day.Before(today) || today.AddDays(AheadDays).Before(e.Day) {
		return Event{}, "day_out_of_range"
	}
	if minute != nil {
		m := *minute
		e.Minute = &m
	} else if m, ok := clockMinute(f.Time); ok && hourInWords(message, m/60) {
		e.Minute = &m
	}
	if e.Day == today && e.Minute != nil && !e.Day.Time(*e.Minute, loc).After(now) {
		return Event{}, "over"
	}
	return e, ""
}

// numbers are the numbers written in a message.
var numbers = regexp.MustCompile(`\d+`)

// hourInWords tells whether the message writes the hour h: as it is, or on a 12-hour clock
// ("в 3 следобед" is 15).
func hourInWords(message string, h int) bool {
	for _, s := range numbers.FindAllString(message, -1) {
		n, err := strconv.Atoi(s)
		if err != nil {
			continue
		}
		if n == h || (h > 12 && n == h-12) || (h == 0 && n == 12) {
			return true
		}
	}
	return false
}

// clockMinute reads "16:00"; ok false for "" and anything else.
func clockMinute(s string) (int, bool) {
	h, m, found := strings.Cut(strings.TrimSpace(s), ":")
	if !found {
		return 0, false
	}
	hh, err1 := strconv.Atoi(h)
	mm, err2 := strconv.Atoi(m)
	if err1 != nil || err2 != nil || hh < 0 || hh > 23 || mm < 0 || mm > 59 {
		return 0, false
	}
	return hh*60 + mm, true
}
