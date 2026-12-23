package codeanswers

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
		// Its trades (P179): the model made them up.
		"Ботът направи ли някоя сделка днес?",
		"Колко спечели ботът тази седмица?",
		"Did the bot make any trades today?",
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
		"Днес сключих добра сделка за колата",
		"ботът ми направи хубава сделка вчера", // tells, asks nothing
		"колко спечели Иван от сделката?",
		"",
	} {
		assert.False(t, asksAboutBot(m), m)
	}
}

func TestTheBotAnswerComesFromTheReporter(t *testing.T) {
	ctx := context.Background()
	assert.Empty(t, (&Answers{}).botAnswerFor(ctx, "какво прави ботът?"), "without the reporter the model answers")

	reporter := &fakeBotReporter{}
	a := &Answers{Bot: reporter}
	assert.Equal(t, "ботът се обажда", a.botAnswerFor(ctx, "какво прави ботът?"))
	assert.Empty(t, a.botAnswerFor(ctx, "какво е бот?"))
	assert.Equal(t, 1, reporter.calls)
	assert.Equal(t, botTradesText+"ботът се обажда", a.botAnswerFor(ctx, "Колко спечели ботът тази седмица?"), "what is not known is said first")
}
