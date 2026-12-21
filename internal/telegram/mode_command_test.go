package telegram

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent"
	"go-monolith/internal/agent/codeanswers"
)

// "/web цената на златото" sends "цената на златото" in the mode of the internet, as the button
// of the app does; a plain message has no mode.
func TestACommandOfAModeSendsTheTextAfterItInThatMode(t *testing.T) {
	f := newFixture(1)
	f.bot.handleMessage(context.Background(), privateMessage(1, "/web цената на златото"))
	f.bot.handleMessage(context.Background(), privateMessage(1, "/notes@Lili_bot запиши в бележки.md: купи мляко"))
	f.bot.handleMessage(context.Background(), privateMessage(1, "здравей"))

	f.processor.mu.Lock()
	defer f.processor.mu.Unlock()
	require.Len(t, f.processor.reqs, 3)
	assert.Equal(t, "цената на златото", f.processor.reqs[0].Content)
	assert.Equal(t, agent.ModeWeb, f.processor.reqs[0].Mode)
	assert.Equal(t, "запиши в бележки.md: купи мляко", f.processor.reqs[1].Content)
	assert.Equal(t, agent.ModeFiles, f.processor.reqs[1].Mode)
	assert.Equal(t, "здравей", f.processor.reqs[2].Content)
	assert.Empty(t, f.processor.reqs[2].Mode)
}

func TestACommandOfAModeWithNothingAfterItAsksForTheText(t *testing.T) {
	f := newFixture(1)
	f.bot.handleMessage(context.Background(), privateMessage(1, "/add"))
	assert.Zero(t, f.processor.calls.Load())
	require.NotEmpty(t, f.sender.texts())
	assert.Contains(t, f.sender.texts()[0], "/add https://")
}

func TestEveryModeHasACommand(t *testing.T) {
	seen := map[string]bool{}
	for cmd, mode := range modeCommands {
		seen[mode] = true
		assert.NotEmpty(t, modeCommandExample[cmd], cmd)
	}
	for _, m := range []string{agent.ModeBooks, agent.ModeWeb, agent.ModeLibrary, agent.ModeFiles, agent.ModeMemory, agent.ModeStyle} {
		assert.True(t, seen[m], m)
	}
}

// "/pin <име>" and "/unpin" are the button of the app that pins the book of the conversation; the
// code of the agent answers the words they become (agent/codeanswers/pinned_book.go). "/pin" alone asks which
// book is pinned.
func TestPinAndUnpinBecomeTheWordsOfTheChat(t *testing.T) {
	f := newFixture(1)
	f.bot.handleMessage(context.Background(), privateMessage(1, "/pin Дао дъ дзин"))
	f.bot.handleMessage(context.Background(), privateMessage(1, "/pin"))
	f.bot.handleMessage(context.Background(), privateMessage(1, "/unpin@Lili_bot"))

	f.processor.mu.Lock()
	defer f.processor.mu.Unlock()
	require.Len(t, f.processor.reqs, 3)
	assert.Equal(t, "закачи книгата Дао дъ дзин", f.processor.reqs[0].Content)
	assert.Equal(t, "коя книга е закачена?", f.processor.reqs[1].Content)
	assert.Equal(t, "откачи книгата", f.processor.reqs[2].Content)
	for _, r := range f.processor.reqs {
		assert.Empty(t, r.Mode, "the words, not a mode")
	}
}

// /diary (and "/дневник" typed by hand) is the question the code answers from her diary.
func TestTheDiaryCommandBecomesTheQuestionAboutHerDiary(t *testing.T) {
	f := newFixture(1)
	f.bot.handleMessage(context.Background(), privateMessage(1, "/diary"))
	f.bot.handleMessage(context.Background(), privateMessage(1, "/дневник"))

	f.processor.mu.Lock()
	defer f.processor.mu.Unlock()
	require.Len(t, f.processor.reqs, 2)
	for _, r := range f.processor.reqs {
		assert.Equal(t, codeanswers.DiaryQuestion, r.Content)
		assert.Empty(t, r.Mode)
	}
}

// /reproach_on, /reproach_off and /relation_reset are the words the code answers (P163).
func TestTheRelationCommandsBecomeTheirWords(t *testing.T) {
	for command, want := range map[string]string{
		"/reproach_on": codeanswers.ReproachOnQuestion, "/reproach_off": codeanswers.ReproachOffQuestion, "/relation_reset": codeanswers.RelationResetAsk,
	} {
		f := newFixture(1)
		f.bot.handleMessage(context.Background(), privateMessage(1, command))
		f.processor.mu.Lock()
		require.Len(t, f.processor.reqs, 1, command)
		assert.Equal(t, want, f.processor.reqs[0].Content, command)
		assert.Empty(t, f.processor.reqs[0].Mode)
		f.processor.mu.Unlock()
	}
}

// /bot is the question the code answers about the trading bot (Р4).
func TestTheBotCommandBecomesTheQuestionAboutTheTradingBot(t *testing.T) {
	f := newFixture(1)
	f.bot.handleMessage(context.Background(), privateMessage(1, "/bot"))

	f.processor.mu.Lock()
	defer f.processor.mu.Unlock()
	require.Len(t, f.processor.reqs, 1)
	assert.Equal(t, codeanswers.BotQuestion, f.processor.reqs[0].Content)
	assert.Empty(t, f.processor.reqs[0].Mode)
}
