package telegram

import (
	"log/slog"
	"regexp"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

// The commands under "/" in Telegram (P190, 2026-12-23). The bot never told Telegram which ones it
// has, so the owner's menu still listed those of another program that had used the same bot
// ("/switch", "/model", "/proof"…): none of them did anything here, and none of ours was there. Now
// the list is sent at every start, and a command that does not exist is said to be one, instead of
// going to the model as a message.

// menu is the list Telegram shows, in the order it shows it. /id, /link, /approve and /reject work
// too, but nobody looks for them in a menu.
var menu = []tgbotapi.BotCommand{
	{Command: "help", Description: "Какво мога и как да ме питаш"},
	{Command: "reminders", Description: "Какви напомняния имаш"},
	{Command: "remind", Description: "Ново напомняне: /remind утре в 9 да платя тока"},
	{Command: "books", Description: "Питай книгите: /books какво казва Сенека за гнева?"},
	{Command: "pin", Description: "Закачи книга към разговора: /pin и име на книга"},
	{Command: "unpin", Description: "Откачи книгата"},
	{Command: "web", Description: "Търси в интернет: /web цената на златото днес"},
	{Command: "notes", Description: "Моите файлове: /notes запиши в бележки.md: …"},
	{Command: "memory", Description: "Запомни или си спомни: /memory запомни, че …"},
	{Command: "add", Description: "Добави в библиотеката: /add и линк"},
	{Command: "pending", Description: "Какво чака твоето „да“"},
	{Command: "style", Description: "Как да говоря с теб: /style по-кратко"},
	{Command: "diary", Description: "Какво си записах в дневника"},
	{Command: "bot", Description: "Какво прави ботът за търговия"},
	{Command: "reproach_on", Description: "Включи упреците"},
	{Command: "reproach_off", Description: "Изключи упреците"},
	{Command: "relation_reset", Description: "Започни връзката ни отначало (питам пак)"},
}

// inBulgarian are the commands typed by hand in Bulgarian. Telegram offers only Latin ones, and
// "/напомняния" went to the model, which went on about the film of the talk before (P190).
var inBulgarian = map[string]string{
	"помощ": "help", "напомняния": "reminders", "напомни": "remind", "книги": "books", "закачи": "pin", "откачи": "unpin", "интернет": "web",
	"файлове": "notes", "бележки": "notes", "запомни": "memory", "добави": "add", "чакащи": "pending", "стил": "style", "дневник": "diary", "бот": "bot",
}

// commandShape is what Telegram takes for a command: "/home/me/a.txt" and "/нещо" are text.
var commandShape = regexp.MustCompile(`^[a-z0-9_]{1,32}$`)

// unknownCommand answers a command the bot does not have.
func unknownCommand(command string) string {
	return "Нямам команда /" + command + ". Кои имам се вижда в менюто „/“, а какво мога — с /help."
}

// sendMenu gives Telegram the list of the commands. Without it the bot works the same, so a failure
// is only logged.
func (b *Bot) sendMenu() {
	if _, err := b.sender.Request(tgbotapi.NewSetMyCommands(menu...)); err != nil {
		slog.Warn("Telegram did not take the list of the commands; the menu stays as it was", slog.Any("error", err))
	}
}
