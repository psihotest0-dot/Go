package telegram

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent/codeanswers"
)

// paperAt is a file of her with that content.
func paperAt(t *testing.T, name, content string) codeanswers.ChatPaper {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return codeanswers.ChatPaper{Name: name, Path: path}
}

func TestADocumentIsSentAfterTheAnswer(t *testing.T) {
	f := newFixture(7)
	f.processor.answer = "✅ Готово: „Договор.pdf“."
	f.processor.papers = []codeanswers.ChatPaper{paperAt(t, "Договор.pdf", "contract")}

	f.bot.handleMessage(context.Background(), privateMessage(7, "Направи го на PDF"))

	require.Len(t, f.sender.documents, 1)
	sent := f.sender.documents[0]
	assert.Equal(t, int64(7), sent.ChatID)
	assert.Equal(t, tgbotapi.FileBytes{Name: "Договор.pdf", Bytes: []byte("contract")}, sent.File, "the name without the folder")
	events := f.sender.eventLog()
	assert.Equal(t, []string{"message", "document"}, events[len(events)-2:])
}

func TestADocumentThatDidNotArriveIsTold(t *testing.T) {
	f := newFixture(7)
	f.processor.answer = "Готово."
	f.processor.papers = []codeanswers.ChatPaper{{Name: "няма.pdf", Path: filepath.Join(t.TempDir(), "няма.pdf")}, paperAt(t, "има.pdf", "x")}
	f.bot.handleMessage(context.Background(), privateMessage(7, "Направи ги на PDF"))
	assert.Len(t, f.sender.documents, 1, "the others are sent")
	assert.Contains(t, f.sender.texts()[1], "„няма.pdf“ може да не е стигнал")
}

func TestADocumentThatSurelyDidNotArriveIsSentAgain(t *testing.T) {
	f := newFixture(7)
	f.bot.pause = func(time.Duration) {}
	tries := 0
	f.sender.rejectFile = func() error {
		if tries++; tries == 1 {
			return &net.OpError{Op: "dial", Err: errors.New("no network")}
		}
		return nil
	}
	p := paperAt(t, "a.pdf", "whole")
	require.NoError(t, f.bot.sendPaper(7, p.Name, p.Path))
	assert.Equal(t, 2, tries)
	assert.Equal(t, []byte("whole"), f.sender.documents[0].File.(tgbotapi.FileBytes).Bytes)
}

func TestADocumentOverTheLimitIsNotSent(t *testing.T) {
	f := newFixture(7)
	p := paperAt(t, "голям.pdf", "")
	require.NoError(t, os.Truncate(p.Path, codeanswers.ChatPaperMax+1))
	assert.ErrorIs(t, f.bot.sendPaper(7, p.Name, p.Path), codeanswers.ErrPaperTooBig)
	assert.Empty(t, f.sender.documents)
}

func TestFromTheAppADocumentGoesOnlyToTheChatOfThePerson(t *testing.T) {
	f := newFixture(7, 8)
	owner := uuid.New()
	f.store.linked[7], f.store.linked[9] = owner, owner
	p := paperAt(t, "a.pdf", "x")
	ctx := context.Background()
	require.NoError(t, f.bot.SendPaper(ctx, owner, 7, p.Name, p.Path))
	assert.ErrorIs(t, f.bot.SendPaper(ctx, uuid.New(), 7, p.Name, p.Path), codeanswers.ErrNoChat, "of somebody else")
	assert.ErrorIs(t, f.bot.SendPaper(ctx, owner, 8, p.Name, p.Path), codeanswers.ErrNoChat, "not linked")
	assert.ErrorIs(t, f.bot.SendPaper(ctx, owner, 9, p.Name, p.Path), codeanswers.ErrNoChat, "not allowed")
	assert.Len(t, f.sender.documents, 1)
}
