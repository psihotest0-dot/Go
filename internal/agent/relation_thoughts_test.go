package agent

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/db"
	"go-monolith/internal/llm"
)

func TestTheNoteOfHerThoughts(t *testing.T) {
	assert.Empty(t, relationThoughtsNoteFor("", nil), "nothing written yet: no note")
	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
	newestFirst := []db.ListLiliThoughtsRow{
		{Day: day(20), Text: "He trusted me [again]."},
		{Day: day(19), Text: "I worry\nabout his sleep."},
	}
	note := relationThoughtsNoteFor("I value  his honesty.", newestFirst)
	assert.True(t, strings.HasPrefix(note, relationThoughtsNoteStart), note)
	assert.True(t, strings.HasSuffix(note, "]"), note)
	assert.Contains(t, note, " Your picture of him: I value his honesty.")
	assert.Contains(t, note, " Your latest thoughts: 19.12: I worry about his sleep. | 20.12: He trusted me (again).", "the oldest first, no brackets")
	assert.Equal(t, 1, strings.Count(note, "]"), "the note ends at its only ]")
	assert.Contains(t, relationThoughtsNoteFor("", newestFirst[:1]), "Your latest thoughts: 20.12")
	assert.NotContains(t, relationThoughtsNoteFor("", newestFirst[:1]), "picture of him:")

	r := relationReproachNoteFor("yesterday", "It hurt me when he called me [stupid].")
	assert.True(t, strings.HasPrefix(r, relationReproachNoteStart+"yesterday - in your own words: \"It hurt me when he called me (stupid).\""), r)
	assert.Equal(t, 1, strings.Count(r, "]"))
	assert.Contains(t, relationReproachNoteFor("the day before yesterday", ""), "he hurt you the day before yesterday - he was rude to you.")
}

func TestTheNotesOfTheRelationshipAreNotHisWords(t *testing.T) {
	msg := "Здравей мило"
	notes := []string{relationNoteLevel3, relationThoughtsNoteFor("I value him.", []db.ListLiliThoughtsRow{{Day: time.Now(), Text: "A thought."}}),
		relationReproachNoteFor("yesterday", "It hurt.")}
	with := []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: msg + closingNoteStatement}}
	for _, n := range notes {
		with = withNoteOnLastUser(with, n)
	}
	assert.Equal(t, msg, withoutClosingNote(with[0].Content))
}

func TestTheWordsOfTheReproach(t *testing.T) {
	for _, m := range []string{"Извинявай за вчера", "съжалявам, не исках", "Прости ми", "сори бе", "не исках да те обидя"} {
		assert.True(t, apologyWords.MatchString(m), m)
	}
	for _, m := range []string{"Тъжно ми е", "Много съм уморен", "Писна ми от шефа", "Самотен съм тази вечер", "Зле ми е"} {
		assert.True(t, heavyWords.MatchString(m), m)
	}
	for _, m := range []string{"Добро утро", "Какво ще правиш днес?", "Здравей мило"} {
		assert.False(t, apologyWords.MatchString(m) || heavyWords.MatchString(m), m)
	}
}

func TestTheWordsOfTheSwitch(t *testing.T) {
	for _, m := range []string{"включи упреците", "Включи упреците.", "пусни упреците и негативното мнение", ReproachOnQuestion} {
		assert.True(t, reproachOnWords.MatchString(m), m)
	}
	for _, m := range []string{"изключи упреците", "Спри упреците!", ReproachOffQuestion} {
		assert.True(t, reproachOffWords.MatchString(m), m)
	}
	for _, m := range []string{"нулирай връзката", "Рестартирай всички нива", "започни отначало връзката", RelationResetAsk} {
		assert.True(t, relationResetWords.MatchString(m), m)
	}
	for _, m := range []string{"как да включа упреците?", "включи упреците и после ми кажи за времето", "нулирай таймера", "мразя упреците"} {
		assert.False(t, reproachOnWords.MatchString(m) || reproachOffWords.MatchString(m) || relationResetWords.MatchString(m), m)
	}
}

// ---------------------------------------------------------------- the whole way (test database)

type relationThoughtsEnv struct {
	*attachmentEnv
	model *llm.MockLLM
	o     *Orchestrator
	ctx   context.Context
}

func newRelationThoughtsEnv(t *testing.T, thoughts bool) *relationThoughtsEnv {
	t.Helper()
	e := newAttachmentEnv(t)
	model := &llm.MockLLM{StreamChunks: []openai.ChatCompletionStreamResponse{textChunk("Здравей и на теб.")}}
	o := orchestratorWith(t, e, model).WithRelationLevels()
	if thoughts {
		o.WithRelationThoughts()
	}
	return &relationThoughtsEnv{attachmentEnv: e, model: model, o: o, ctx: context.Background()}
}

func (e *relationThoughtsEnv) thought(t *testing.T, day time.Time, text string) {
	t.Helper()
	require.NoError(t, e.db.Queries.CreateLiliThought(e.ctx, db.CreateLiliThoughtParams{UserID: e.userID, Day: day, Text: text}))
}

func (e *relationThoughtsEnv) hurtDay(t *testing.T, day time.Time) {
	t.Helper()
	_, err := e.db.Queries.CreateRelationDay(e.ctx, db.CreateRelationDayParams{UserID: e.userID, Day: day, Messages: 3, Hurt: true})
	require.NoError(t, err)
}

func (e *relationThoughtsEnv) reproach(t *testing.T, on bool) {
	t.Helper()
	require.NoError(t, e.db.Queries.SetRelationReproach(e.ctx, db.SetRelationReproachParams{UserID: e.userID, Reproach: on}))
}

// chat sends a message and gives what went to the model as his last message ("" when the code
// answered and no model was asked).
func (e *relationThoughtsEnv) chat(t *testing.T, session, message string) (body, last string) {
	t.Helper()
	e.model.Requests = nil
	body = liftChat(t, e.o, e.attachmentEnv, session, message)
	if len(e.model.Requests) == 0 {
		return body, ""
	}
	return body, liftLastUser(t, e.model)
}

// Her thoughts go next to a message no tool takes from level 1, the newest three.
func TestHerThoughtsGoNextToTheMessage(t *testing.T) {
	e := newRelationThoughtsEnv(t, true)
	setRelationLevel(t, e.attachmentEnv, e.userID, 1)
	today := personDay(time.Now())
	for i, text := range []string{"Old thought.", "He shared his worry.", "He laughed with me.", "He was tired but kind."} {
		e.thought(t, today.AddDate(0, 0, i-4), text)
	}
	require.NoError(t, e.db.Queries.CreateLiliPicture(e.ctx, db.CreateLiliPictureParams{UserID: e.userID, MadeOn: today.AddDate(0, 0, -2), Text: "I value his honesty."}))

	_, last := e.chat(t, "thoughts-1", "Здравей мило")
	assert.Contains(t, last, "\n\n"+relationThoughtsNoteStart)
	assert.NotContains(t, last, relationNoteStart, "level 1 has no note of the level")
	assert.Contains(t, last, "Your picture of him: I value his honesty.")
	assert.Contains(t, last, "He shared his worry. | ")
	assert.Contains(t, last, "He was tired but kind.]")
	assert.NotContains(t, last, "Old thought.", "the newest three only")
	assert.NotContains(t, last, relationReproachNoteStart)
	assert.Equal(t, "Здравей мило", strings.TrimSpace(withoutClosingNote(last)))

	_, last = e.chat(t, "thoughts-2", "Потърси в интернет кога е мачът")
	assert.NotContains(t, last, relationThoughtsNoteStart, "a task gets no note")

}

func TestHerThoughtsOffGiveNoNote(t *testing.T) {
	off := newRelationThoughtsEnv(t, false)
	setRelationLevel(t, off.attachmentEnv, off.userID, 1)
	off.thought(t, personDay(time.Now()), "A thought.")
	_, last := off.chat(t, "thoughts-off", "Здравей мило")
	assert.NotContains(t, last, relationThoughtsNoteStart, "the thoughts off")
}

// A day he hurt her, with the switch on: the first message after it gets the reproach, once; an
// apology lets it go; a sad message leaves it for later; with the switch off there is none.
func TestTheReproachOfADayHeHurtHer(t *testing.T) {
	yesterday := personDay(time.Now()).AddDate(0, 0, -1)

	t.Run("once", func(t *testing.T) {
		e := newRelationThoughtsEnv(t, true)
		e.reproach(t, true)
		e.hurtDay(t, yesterday)
		e.thought(t, yesterday, "It hurt when he called me stupid.")
		_, last := e.chat(t, "r-once", "Добро утро")
		assert.Contains(t, last, relationReproachNoteStart+`yesterday - in your own words: "It hurt when he called me stupid."`)
		assert.Equal(t, "Добро утро", strings.TrimSpace(withoutClosingNote(last)))
		_, last = e.chat(t, "r-once", "Какво ще правиш днес?")
		assert.NotContains(t, last, relationReproachNoteStart, "never twice")
	})
	t.Run("an apology", func(t *testing.T) {
		e := newRelationThoughtsEnv(t, true)
		e.reproach(t, true)
		e.hurtDay(t, yesterday)
		_, last := e.chat(t, "r-sorry", "Извинявай за вчера")
		assert.NotContains(t, last, relationReproachNoteStart)
		_, last = e.chat(t, "r-sorry", "Добро утро")
		assert.NotContains(t, last, relationReproachNoteStart, "the apology let it go")
	})
	t.Run("sad first", func(t *testing.T) {
		e := newRelationThoughtsEnv(t, true)
		e.reproach(t, true)
		e.hurtDay(t, yesterday)
		_, last := e.chat(t, "r-sad", "Тъжно ми е тази сутрин")
		assert.NotContains(t, last, relationReproachNoteStart, "not when he is low")
		_, last = e.chat(t, "r-sad", "Добро утро")
		assert.Contains(t, last, relationReproachNoteStart+"yesterday - he was rude to you.", "it waited; no thought of the day")
	})
	t.Run("switch off", func(t *testing.T) {
		e := newRelationThoughtsEnv(t, true)
		e.hurtDay(t, yesterday)
		_, last := e.chat(t, "r-off", "Добро утро")
		assert.NotContains(t, last, relationReproachNoteStart)
	})
	t.Run("the day before yesterday", func(t *testing.T) {
		e := newRelationThoughtsEnv(t, true)
		e.reproach(t, true)
		e.hurtDay(t, yesterday.AddDate(0, 0, -1))
		_, last := e.chat(t, "r-two", "Добро утро")
		assert.Contains(t, last, relationReproachNoteStart+"the day before yesterday - he was rude to you.")
	})
	t.Run("too old", func(t *testing.T) {
		e := newRelationThoughtsEnv(t, true)
		e.reproach(t, true)
		e.hurtDay(t, yesterday.AddDate(0, 0, -2))
		_, last := e.chat(t, "r-old", "Добро утро")
		assert.NotContains(t, last, relationReproachNoteStart, "three days back is let go")
	})
}

// The switch and the reset by words; the reset only after a yes.
func TestTheSwitchAndTheResetByWords(t *testing.T) {
	e := newRelationThoughtsEnv(t, true)
	body, last := e.chat(t, "sw", "Включи упреците")
	assert.Empty(t, last, "the code answers")
	assert.Contains(t, body, "Включих упреците")
	on, err := e.db.Queries.GetRelationReproach(e.ctx, e.userID)
	require.NoError(t, err)
	assert.True(t, on)

	body, _ = e.chat(t, "sw", "изключи упреците")
	assert.Contains(t, body, "Изключих упреците")
	on, err = e.db.Queries.GetRelationReproach(e.ctx, e.userID)
	require.NoError(t, err)
	assert.False(t, on)

	setRelationLevel(t, e.attachmentEnv, e.userID, 2)
	e.thought(t, personDay(time.Now()), "A thought.")
	body, _ = e.chat(t, "sw", "нулирай връзката")
	assert.Contains(t, body, relationResetAskHead)
	body, _ = e.chat(t, "sw", "не")
	assert.Contains(t, body, "нищо не пипам")
	_, err = e.db.Queries.GetRelationLevel(e.ctx, e.userID)
	require.NoError(t, err, "a no keeps it")

	e.chat(t, "sw", "нулирай връзката")
	body, _ = e.chat(t, "sw", "да")
	assert.Contains(t, body, "Нулирах я")
	_, err = e.db.Queries.GetRelationLevel(e.ctx, e.userID)
	assert.ErrorIs(t, err, sql.ErrNoRows)
	thoughts, err := e.db.Queries.ListLiliThoughts(e.ctx, db.ListLiliThoughtsParams{UserID: e.userID, MaxRows: 10})
	require.NoError(t, err)
	assert.Empty(t, thoughts)
	prefs, err := e.db.Queries.GetRelationPrefs(e.ctx, e.userID)
	require.NoError(t, err)
	assert.False(t, prefs.Reproach, "the switch stays as it was")
	assert.Equal(t, personDay(time.Now()), prefs.ResetOn.Time)

	_, last = e.chat(t, "sw", "да")
	assert.NotEmpty(t, last, "a yes with no question goes to the model")

}

func TestTheSwitchWordsAreTheModelsWithTheThoughtsOff(t *testing.T) {
	off := newRelationThoughtsEnv(t, false)
	_, last := off.chat(t, "sw-off", "включи упреците")
	assert.NotEmpty(t, last, "the thoughts off: the words are the model's")
	_, err := off.db.Queries.GetRelationReproach(off.ctx, off.userID)
	assert.ErrorIs(t, err, sql.ErrNoRows)
}
