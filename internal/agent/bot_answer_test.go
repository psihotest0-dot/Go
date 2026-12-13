package agent

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAQuestionAboutTheTradingBotIsTheCodes(t *testing.T) {
	for _, m := range []string{
		"Какво прави бота", // Telegram, 2026-12-11 17:14 - the model searched the books for bots
		BotQuestion,        // the Telegram command /bot
		"Какво прави ботът?",
		"какво прави трейдинг бота?",
		"Как е ботът днес?",
		"как върви бота",
		"Работи ли ботът?",
		"ботът работи ли?",
		"Какво става с бота?",
		// 2026-11-09: "пробвай да извадиш информация за бота- дали имаш команди за инфо от него".
		"пробвай да извадиш информация за бота- дали имаш команди за инфо от него",
		"състоянието на бота?",
		"what is the bot doing?",
		"How's the trading bot?",
		"is the bot running?",
		"напиши ми какво прави ботът",
	} {
		assert.True(t, asksAboutBot(m), m)
	}
}

func TestOtherWordsAboutBotsStayWithTheModel(t *testing.T) {
	for _, m := range []string{
		// The two real stories that name the bot (2026-11-09): no question about what it does.
		"Ооо да доста добре починах ,сега съм на работа и съм оставих сървъра включен за да тествам Alpaca бота ,че се сетих че и ти си онлине",
		"Той е в друг проект и е трейдинг бот праща въпрос към бекенда и той му връща та за това си помислих че може би имаш инфо за сенчестият режим колко сделки е напр",
		"Какво прави телеграм бота?",
		"как работи ботът в Telegram?", // Lili herself
		"какво прави ботът в телеграм",
		"как работи чатбот?",
		"как да направя бот за търговия?",
		"Как е работата?",
		"какво прави работата ти",
		"кои са най-добрите ботове за търговия?",
		"какво е бот?",
		"",
	} {
		assert.False(t, asksAboutBot(m), m)
	}
}

type fakeBotReporter struct{ calls int }

func (f *fakeBotReporter) Answer(context.Context) string {
	f.calls++
	return "ботът се обажда"
}

func TestTheBotAnswerComesFromTheReporter(t *testing.T) {
	ctx := context.Background()
	assert.Empty(t, (&Orchestrator{}).botAnswerFor(ctx, "какво прави ботът?"), "without the reporter the model answers")

	reporter := &fakeBotReporter{}
	o := (&Orchestrator{}).WithBot(reporter)
	assert.Equal(t, "ботът се обажда", o.botAnswerFor(ctx, "какво прави ботът?"))
	assert.Empty(t, o.botAnswerFor(ctx, "какво е бот?"))
	assert.Equal(t, 1, reporter.calls)
}

func TestTheHelpNamesTheBotOnlyWhenItIsThere(t *testing.T) {
	assert.NotContains(t, (&Orchestrator{}).helpText(), "Какво прави ботът?")
	assert.Contains(t, (&Orchestrator{}).WithBot(&fakeBotReporter{}).helpText(), "„Какво прави ботът?“")
}
