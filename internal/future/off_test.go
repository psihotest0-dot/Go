package future

import (
	"context"
	"testing"
	"time"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/llm"
	"go-monolith/internal/reminders"
)

func TestTheWordsThatCallAnEventOffOrMoveIt(t *testing.T) {
	for _, msg := range []string{
		"Отмениха интервюто", "Интервюто отпадна", "отложи се, отказаха ми часа при зъболекаря", "Няма да ходя на лекар", "няма да летя за Мадрид",
		"Скенерът е отменен", "They cancelled the interview", "отказах се от пътуването, отмених полета",
	} {
		assert.Equal(t, CalledOff, SaysOff(msg), msg)
	}
	for _, msg := range []string{
		"Преместиха интервюто за вторник в 10", "Интервюто е отложено", "отложиха ми операцията", "Пренасрочиха делото за 14 януари", "the interview was moved to Tuesday",
	} {
		assert.Equal(t, Moved, SaysOff(msg), msg)
	}
	for _, msg := range []string{
		"Отмениха ли интервюто?", "Утре е интервюто", "напомни ми, че отмениха интервюто", "Няма да ям днес",
		"Не ми се ходи на лекар", "няма да се дам",
	} {
		assert.Equal(t, NoChange, SaysOff(msg), msg)
	}
}

func TestAMessageThatOnlyPointsAtTheEvent(t *testing.T) {
	assert.True(t, OnlyPoints("Отмениха го"))
	assert.True(t, OnlyPoints("Отпадна."))
	assert.True(t, OnlyPoints("Преместиха го за вторник в 10"))
	assert.False(t, OnlyPoints("Отмениха мача с Левски"), "it names something else")
	assert.False(t, OnlyPoints("Вчера вечерта гледахме един филм и после го отмениха от програмата"), "a story")
}

func TestTheNewDayOfAnEvent(t *testing.T) {
	now := at(2026, 12, 21, 11, 0) // a Monday
	eleven := 11 * 60
	e := Event{What: "интервю за работа", Day: reminders.Day{Year: 2026, Month: time.December, Day: 25}, Minute: &eleven}
	for _, c := range []struct {
		msg    string
		day    int
		minute int // -1: none
	}{
		{"Преместиха интервюто за вторник в 10", 29, 600}, // tomorrow has a word of its own
		{"Преместиха интервюто за утре в 10", 22, 600},
		{"Преместиха интервюто за утре, вторник, в 10", 22, 600},
		{"Преместиха интервюто за 22 декември, вторник, в 10", 22, 600},
		{"Отложиха интервюто за сряда в 9", 30, 540}, // put off is never earlier
		{"Преместиха интервюто за другата сряда в 9", 30, 540},
		{"Преместиха интервюто за сряда другата седмица в 9", 30, 540},
		{"Преместиха интервюто от петък за сряда в 9:30", 23, 570},
		{"Преместиха интервюто от 25 декември за 29 декември в 12", 29, 720},
		{"Отложиха интервюто за 30 декември", 30, -1}, // nobody said the hour stays
		{"Преместиха интервюто за 14 часа", 25, 840},
		{"Преместиха го в 15", 25, 900},
	} {
		to, ok := MovedTo(e, c.msg, now, loc)
		require.True(t, ok, c.msg)
		assert.Equal(t, c.day, to.Day.Day, c.msg)
		assert.Equal(t, "интервю за работа", to.What)
		if c.minute < 0 {
			assert.Nil(t, to.Minute, c.msg)
			continue
		}
		require.NotNil(t, to.Minute, c.msg)
		assert.Equal(t, c.minute, *to.Minute, c.msg)
	}
	for _, msg := range []string{
		"Отложиха интервюто",                      // no day
		"Преместиха интервюто в петък в 11",       // where it is already
		"Преместиха интервюто за днес в 9",        // over
		"Преместиха интервюто за 1 октомври 2027", // further than an event is kept
	} {
		_, ok := MovedTo(e, msg, now, loc)
		assert.False(t, ok, msg)
	}
	assert.Equal(t, 11*60, *e.Minute, "the event told first is not changed")
}

func TestTheModelSaysWhetherTheEventIsOff(t *testing.T) {
	say := func(content string) *Reader {
		return NewReader(&llm.MockLLM{Response: openai.ChatCompletionResponse{Choices: []openai.ChatCompletionChoice{{Message: openai.ChatCompletionMessage{Content: content}}}}})
	}
	off, err := say(`{"off": true}`).Off(context.Background(), "Отмениха го", "интервю", "петък, 25.12")
	require.NoError(t, err)
	assert.True(t, off)
	off, err = say("```json\n{\"off\": false}\n```").Off(context.Background(), "x", "y", "z")
	require.NoError(t, err)
	assert.False(t, off)
	for _, bad := range []string{`{}`, `не`, ``} {
		_, err = say(bad).Off(context.Background(), "x", "y", "z")
		assert.Error(t, err, bad)
	}
	_, err = NewReader(&llm.MockLLM{}).Off(context.Background(), "x", "y", "z")
	assert.Error(t, err)
}
