package codeanswers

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
	// botTrades: what it traded or won: "Ботът направи ли някоя сделка днес?" was answered with trades the
	// model made up, 3 of 3 (P179, 2026-12-22). The backend has none, and the answer says so first.
	botTrades = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:` +
		botNoun + `(?:\s+[\p{L}]+){0,3}\s+(?:сделк\p{L}*|печалб\p{L}*|загуб\p{L}*)|` +
		`(?:сделк\p{L}*|печалб\p{L}*|загуб\p{L}*)(?:\s+[\p{L}]+){0,3}\s+` + botNoun + `|` +
		botNoun + `\s+(?:спечели|изкара|загуби|търгува|купи|продаде)|` +
		`(?:спечели|изкара|загуби|търгува|купи|продаде)\s+(?:ли\s+)?(?:\p{L}+\s+)?` + botNoun + `|` +
		`the\s+(?:trading\s+)?bot\s+(?:\p{L}+\s+){0,3}(?:trades?|win|won|earn(?:ed)?|los[et]|profit)|` +
		`trades?\s+(?:did|has|have)\s+the\s+(?:trading\s+)?bot` +
		`)(?:[^\p{L}]|$)`)
	// botOther: another bot - Lili herself is a Telegram bot ("как работи ботът в телеграм?").
	// Making a bot ("как да направя бот …") never names it with the article, so botAsk misses it.
	botOther = regexp.MustCompile(`(?i)(?:телеграм|telegram|чат\s*-?\s*бот|discord)`)
)

// asksAboutBot tells whether the message asks what the trading bot does.
func asksAboutBot(message string) bool {
	m := strings.TrimSpace(message)
	if m == "" || utf8.RuneCountInString(m) > botAskMaxRunes {
		return false
	}
	return (botAsk.MatchString(m) || asksBotTrades(m)) && !botOther.MatchString(m)
}

// botStory: "ботът ми направи хубава сделка вчера" tells of a trade and asks nothing.
var botStory = regexp.MustCompile(`(?i)\?|(?:^|[^\p{L}])(?:ли|колко|какви|какво|кога|кои|how|what|which|did|has)(?:[^\p{L}]|$)`)

// asksBotTrades tells whether the message asks what the bot traded or won.
func asksBotTrades(m string) bool { return botTrades.MatchString(m) && botStory.MatchString(m) }

// botTradesText stands before the state of the bot when its trades are asked for.
const botTradesText = "Сделките и печалбата на бота не ги виждам — те са в самия бот и не гадая за тях. Ето какво знам за него:\n\n"

// BotReporter is what answers the question: oracle.Bot.
type BotReporter interface {
	Answer(ctx context.Context) string
}

// botAnswerFor is the answer of the code to a question about the trading bot, or "".
func (a *Answers) botAnswerFor(ctx context.Context, message string) string {
	if a.Bot == nil || !asksAboutBot(message) {
		return ""
	}
	if asksBotTrades(message) {
		return botTradesText + a.Bot.Answer(ctx)
	}
	return a.Bot.Answer(ctx)
}
