package telegram

import (
	"context"
	"errors"
	"os"
	"regexp"
	"strings"
	"testing"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent/codeanswers"
)

// Telegram refuses the whole list for one bad entry, and the menu would stay the old one.
func TestTheMenuIsOneTelegramTakes(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range menu {
		assert.Regexp(t, commandShape, c.Command)
		assert.False(t, seen[c.Command], "%s is there twice", c.Command)
		seen[c.Command] = true
		n := len([]rune(c.Description))
		assert.True(t, n >= 3 && n <= 256, "%s: a description of %d signs", c.Command, n)
	}
	assert.LessOrEqual(t, len(menu), 100)
}

// Every command of the menu does something of its own: none of them reaches the model as it was
// typed, and none is called unknown.
func TestEveryCommandOfTheMenuWorks(t *testing.T) {
	for _, c := range menu {
		f := newFixture(1)
		f.bot.handleMessage(context.Background(), privateMessage(1, "/"+c.Command))
		for _, text := range f.processor.contents() {
			assert.NotContains(t, text, "/", c.Command)
		}
		for _, text := range f.sender.texts() {
			assert.NotContains(t, text, "Нямам команда", c.Command)
		}
	}
}

// Every command the bot knows is in the menu, but for the ones that are not looked for there.
func TestEveryCommandIsInTheMenu(t *testing.T) {
	src, err := os.ReadFile("bot.go")
	require.NoError(t, err)
	inMenu := map[string]bool{"start": true, "id": true, "link": true, "approve": true, "reject": true}
	for _, c := range menu {
		inMenu[c.Command] = true
	}
	for cmd := range modeCommands {
		assert.True(t, inMenu[cmd], cmd)
	}
	_, body, ok := strings.Cut(string(src), "\tswitch command {")
	require.True(t, ok)
	found := 0
	for _, line := range regexp.MustCompile(`(?m)^\tcase ("[^:]+):`).FindAllStringSubmatch(body, -1) {
		for _, cmd := range regexp.MustCompile(`"([a-z_]+)"`).FindAllStringSubmatch(line[1], -1) {
			found++
			assert.True(t, inMenu[cmd[1]], cmd[1])
		}
	}
	assert.GreaterOrEqual(t, found, 10, "the commands are read from the source")
}

func TestStartAndHelpAskWhatSheCanDo(t *testing.T) {
	f := newFixture(1)
	f.bot.handleMessage(context.Background(), privateMessage(1, "/start"))
	f.bot.handleMessage(context.Background(), privateMessage(1, "/help@Lili_bot"))
	assert.Equal(t, []string{"какво можеш?", "какво можеш?"}, f.processor.contents())
}

// The menu of another program was left in the chat: a press of "/switch" went to the model.
func TestAnUnknownCommandIsSaidToBeOne(t *testing.T) {
	f := newFixture(1)
	f.bot.handleMessage(context.Background(), privateMessage(1, "/switch"))
	f.bot.handleMessage(context.Background(), privateMessage(1, "/history 25"))
	assert.Empty(t, f.processor.contents())
	require.Len(t, f.sender.texts(), 2)
	assert.Contains(t, f.sender.texts()[0], "Нямам команда /switch")
	assert.Contains(t, f.sender.texts()[0], "/help")
}

func TestATextThatBeginsWithASlashIsNoCommand(t *testing.T) {
	f := newFixture(1)
	texts := []string{"/home/me/a.txt не се отваря", "/ 5 е колко", "/нещо"}
	for _, text := range texts {
		f.bot.handleMessage(context.Background(), privateMessage(1, text))
	}
	assert.Equal(t, texts, f.processor.contents())
}

func TestTheCommandsInBulgarian(t *testing.T) {
	inMenu := map[string]bool{}
	for _, c := range menu {
		inMenu[c.Command] = true
	}
	for bg, latin := range inBulgarian {
		assert.True(t, inMenu[latin], bg)
	}
	f := newFixture(1)
	for _, text := range []string{"/Напомняния", "/помощ", "/закачи Писма", "/запомни че обичам чай", "/дневник"} {
		f.bot.handleMessage(context.Background(), privateMessage(1, text))
	}
	assert.Equal(t, []string{"какви напомняния имам?", "какво можеш?", "закачи книгата Писма", "че обичам чай", codeanswers.DiaryQuestion}, f.processor.contents())
}

type refusingSender struct{ *fakeSender }

func (refusingSender) Request(tgbotapi.Chattable) (*tgbotapi.APIResponse, error) {
	return nil, errors.New("no network")
}

func TestTheMenuIsSentAndItsFailureStopsNothing(t *testing.T) {
	f := newFixture(1)
	f.bot.sendMenu()
	require.Len(t, f.sender.requestLog(), 1)
	sent, ok := f.sender.requestLog()[0].(tgbotapi.SetMyCommandsConfig)
	require.True(t, ok)
	assert.Equal(t, menu, sent.Commands)

	f.bot.sender = refusingSender{f.sender}
	assert.NotPanics(t, f.bot.sendMenu)
}
