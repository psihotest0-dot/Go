package agent

import (
	"context"
	"regexp"
	"strings"
	"unicode/utf8"
)

// "Какво прави ботът?" (Р4): the trading bot is a program of its own that asks the backend's
// Oracle about its signals. The model knew nothing of it and searched the books for bots in
// general (Telegram, 2026-12-11 17:14, "Какво прави бота"). The code answers from what the backend
// sees: when the bot last called and what the Oracle answered it (oracle/bot.go). The trades and
// their results are the bot's and are not in the answer.

// BotQuestion is the question the Telegram command /bot becomes.
const BotQuestion = "какво прави ботът?"

// botAskMaxRunes: a longer message carries more than the question. The four real messages that
// name the bot (2026-11-09 - 2026-12-11) are 15 to 190 characters; the two stories among them are
// the long ones.
const botAskMaxRunes = 120

// The bot is "бота/ботът" (its name in the chat), "трейдинг бота", "alpaca бота" or "the bot".
const botNoun = `(?:(?:трейдинг|търговския|търговският|alpaca)\s+)?бот(?:а|ът)`

var (
	// botAsk: a question about what the bot does or how it is.
	botAsk = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:` +
		`какво\s+(?:прави|става\s+с|ново\s+(?:при|с))\s+` + botNoun + `|` +
		`как\s+(?:е|върви|се\s+справя|работи|се\s+чувства)\s+` + botNoun + `|` +
		`(?:работи|върви|жив|включен)\s+ли\s+(?:е\s+)?` + botNoun + `|` +
		botNoun + `\s+(?:работи|върви|жив\s+ли|включен\s+ли)|` +
		`(?:инфо|информация|състояние(?:то)?|статус(?:ът)?|новини)\s+(?:за|от|на)\s+` + botNoun + `|` +
		`what(?:'s|\s+is)\s+the\s+(?:trading\s+)?bot\s+doing|how(?:'s|\s+is)\s+the\s+(?:trading\s+)?bot|` +
		`is\s+the\s+(?:trading\s+)?bot\s+(?:running|alive|working|up)` +
		`)(?:[^\p{L}]|$)`)
	// botOther: another bot - Lili herself is a Telegram bot ("как работи ботът в телеграм?").
	// Making a bot ("как да направя бот …") never names it with the article, so botAsk misses it.
	botOther = regexp.MustCompile(`(?i)(?:телеграм|telegram|чат\s*-?\s*бот|discord)`)
)

// asksAboutBot tells whether the message asks what the trading bot does.
func asksAboutBot(message string) bool {
	m := strings.TrimSpace(withoutClosingNote(message))
	if m == "" || utf8.RuneCountInString(m) > botAskMaxRunes {
		return false
	}
	return botAsk.MatchString(m) && !botOther.MatchString(m)
}

// BotReporter is what answers the question: oracle.Bot.
type BotReporter interface {
	Answer(ctx context.Context) string
}

// WithBot gives the answer to "какво прави ботът?"; without it the model answers.
func (o *Orchestrator) WithBot(r BotReporter) *Orchestrator {
	o.bot = r
	return o
}

// botAnswerFor is the answer of the code to a question about the trading bot, or "".
func (o *Orchestrator) botAnswerFor(ctx context.Context, message string) string {
	if o.bot == nil || !asksAboutBot(message) {
		return ""
	}
	return o.bot.Answer(ctx)
}
