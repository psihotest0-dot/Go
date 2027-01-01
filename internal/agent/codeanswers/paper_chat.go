package codeanswers

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"

	"github.com/google/uuid"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/paperwork"
	"go-monolith/internal/userfiles"
	"go-monolith/metrics"
)

// The documents in Telegram (P202, 2027-01-01): on the phone the path of a file is of no use. What is made in a turn of
// the bot goes into the tray of the turn, and the bot sends it right after the answer. "Прати ми договора" puts one there
// that is ready; in the app "прати ми го в Telegram" sends it to the chat of the person at once.

// ChatPaper is a file to send to the person in the chat.
type ChatPaper struct{ Name, Path string }

// paperTrayKey is where the tray of a turn stands in its context.
type paperTrayKey struct{}

// paperTray holds the files of one turn.
type paperTray struct {
	mu     sync.Mutex
	papers []ChatPaper
}

// WithPaperTray is ctx for a turn whose documents are sent to the chat after its answer; taken gives them.
func WithPaperTray(ctx context.Context) (trayed context.Context, taken func() []ChatPaper) {
	tray := &paperTray{}
	return context.WithValue(ctx, paperTrayKey{}, tray), func() []ChatPaper {
		tray.mu.Lock()
		defer tray.mu.Unlock()
		return slices.Clone(tray.papers)
	}
}

// PapersGoToChat tells whether the documents of this turn are sent to the chat after its answer.
func PapersGoToChat(ctx context.Context) bool {
	_, ok := ctx.Value(paperTrayKey{}).(*paperTray)
	return ok
}

// intoTray puts a file in the tray of the turn, once; false when the turn has none.
func intoTray(ctx context.Context, name, path string) bool {
	tray, ok := ctx.Value(paperTrayKey{}).(*paperTray)
	if !ok {
		return false
	}
	tray.mu.Lock()
	defer tray.mu.Unlock()
	if paper := (ChatPaper{Name: name, Path: path}); !slices.Contains(tray.papers, paper) {
		tray.papers = append(tray.papers, paper)
	}
	return true
}

var (
	// ErrNoChat: the person has no Telegram chat, or the bot is not there.
	ErrNoChat = errors.New("no Telegram chat to send a file to")
	// ErrPaperTooBig: a bot may not send a file of that size.
	ErrPaperTooBig = errors.New("the file is too big for Telegram")
)

// ChatPaperMax is the most a file sent by a bot may be.
const ChatPaperMax = 50 << 20

// PaperNotSent is what the person is told when the file name did not get to the chat.
func PaperNotSent(name string, err error) string {
	switch {
	case errors.Is(err, ErrNoChat):
		return fmt.Sprintf("⚠️ „%s“ не е пратен: в момента нямам връзка с твоя Telegram.", name)
	case errors.Is(err, ErrPaperTooBig):
		return fmt.Sprintf("⚠️ „%s“ е над %d MB и не мога да го пратя в Telegram. Ако е PDF, кажи „смали го“ и ще пробвам.", name, ChatPaperMax>>20)
	}
	return fmt.Sprintf("⚠️ „%s“ може да не е стигнал до Telegram. Пази се на компютъра; кажи „прати ми го“ и ще опитам пак.", name)
}

// handPaper sends the file name at path to the chat: after the answer in a turn of the bot, at once in the app.
func (a *Answers) handPaper(ctx context.Context, userID uuid.UUID, name, path string) string {
	if intoTray(ctx, name, path) {
		return fmt.Sprintf("📎 Пращам ти „%s“ в Telegram.", name)
	}
	err := ErrNoChat
	if a.Papers.ToChat != nil {
		err = a.Papers.ToChat(ctx, userID, name, path)
	}
	if err != nil {
		metrics.UserFileOps.WithLabelValues("telegram", "refused").Inc()
		slog.WarnContext(ctx, "a document did not get to Telegram", "err", err)
		return PaperNotSent(name, err) + "\nТук е: " + path
	}
	metrics.UserFileOps.WithLabelValues("telegram", "sent").Inc()
	return fmt.Sprintf("📎 Пратих ти „%s“ в Telegram.", name)
}

// wantsPaperInChat tells whether a message asks for a file to be sent to the person in Telegram: in the app it has to say
// so, in the chat itself "прати ми го" is enough.
func wantsPaperInChat(ctx context.Context, message string) bool {
	return asks.ToHandOver(message) && (PapersGoToChat(ctx) || asks.SaysTelegram(message))
}

// speaksOfSending tells whether "прати ми го" or "прати ми договора" is about one of the things: most of what is asked to
// be sent ("прати ми виц") is no file.
func speaksOfSending(message, before string, things []paperSource) bool {
	it := asks.SaysIt(message)
	if it && paperDone.MatchString(before) {
		return true
	}
	return slices.ContainsFunc(things, func(t paperSource) bool {
		return t.where != paperText && (namedIn(t.name, message) || it && strings.Contains(before, t.name))
	})
}

// goesAsItIs tells whether the one thing that is meant is a file that can be sent without a change: the PDF a picture or a
// list would become is made only when a kind is asked for.
func goesAsItIs(wish paperWish, picked []paperSource, job paperJob) bool {
	if len(picked) != 1 || job.pages || wish.Smaller || paperEndings[wish.To] != "" && job.change {
		return false
	}
	return picked[0].where != paperText && (picked[0].where != paperAttached || userfiles.IsDocument(picked[0].name))
}

// sendApart sends several things, each as a file of its own; parts are where they can be read. One that has to be made into a
// document first and could not be is told, and the others go.
func (a *Answers) sendApart(ctx context.Context, in Input, wish paperWish, picked []paperSource, parts []paperwork.Part, way paperWay) string {
	var told []string
	var files []ChatPaper
	for i, p := range picked {
		one, named := picked[i:i+1], wish
		if p.where != paperText {
			named.Name = "" // one name is not for all of them
		}
		job := paperJobOf(wish, one)
		if !job.change || (way.chat || way.copied) && goesAsItIs(wish, one, job) {
			files = append(files, ChatPaper{Name: p.name, Path: parts[i].File})
			continue
		}
		a.say(ctx, "Правя документа…")
		name, path, made, err := a.Papers.Document(ctx, in.UserID, parts[i:i+1], paperName(in.Message, named, one), job.ending, 0)
		if err != nil {
			why := whyNoPaper(ctx, err)
			if p.name != "" {
				why = "„" + p.name + "“: " + why
			}
			told = append(told, why)
			continue
		}
		told = append(told, paperMadeText(name, path, made, job.notes))
		if way.chat && PapersGoToChat(ctx) {
			continue // what is made in a turn of the bot goes by itself
		}
		files = append(files, ChatPaper{Name: name, Path: path})
	}
	switch {
	case len(files) == 0:
	case way.mail:
		told = append(told, a.mailPapers(ctx, in, files, way))
	case way.copied:
		told = append(told, a.copyPapers(ctx, in.UserID, files))
	default:
		lines := make([]string, len(files))
		for i, f := range files {
			lines[i] = a.handPaper(ctx, in.UserID, f.Name, f.Path)
		}
		told = append(told, strings.Join(lines, "\n"))
	}
	return strings.Join(told, "\n\n")
}
