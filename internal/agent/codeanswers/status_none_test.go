package codeanswers

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"
	"github.com/sqlc-dev/pqtype"
	"github.com/stretchr/testify/assert"

	"go-monolith/internal/db"
	"go-monolith/internal/jobs"
	"go-monolith/internal/taskplan"
)

// "Успя ли?" with no work behind it got "Успях, разбира се!" (P176, 2026-12-22).
func TestTheCodeSaysThatNothingWasBegun(t *testing.T) {
	ctx := context.Background()
	turn := func(message, asked string, last *db.Message) Input {
		in := Input{UserID: uuid.New(), Message: message, Last: last}
		if last != nil {
			in.History = answerThen(last.Content, message)
			in.History[0].Content = asked
		} else {
			in.History = []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: message}}
		}
		return in
	}
	a := &Answers{}
	for _, m := range []string{"Успя ли?", "готово ли е", "Стана ли?", "Докъде стигна?", "А, свърши ли?", "Лили, успя ли", "did you finish it?"} {
		assert.Contains(t, a.nothingBegan(ctx, turn(m, "", nil)), "не съм започвала нищо", m)
	}
	talk := storedAnswer("Почини си, днес беше дълъг ден.", ptr(""))
	assert.Contains(t, a.nothingBegan(ctx, turn("Стана ли?", "Днес съм малко уморен", talk)), "Не съм започвала нищо")
	// The code put passages of the books next to talk of a feeling: still no work (2026-12-23, "Да, стана!").
	lifted := storedAnswer("Почини си, днес беше дълъг ден.", ptr(""))
	lifted.SourceChunkIds = pqtype.NullRawMessage{RawMessage: []byte(`["` + uuid.NewString() + `"]`), Valid: true}
	assert.Contains(t, a.nothingBegan(ctx, turn("Стана ли?", "Днес съм малко уморен", lifted)), "Не съм започвала нищо")

	for _, m := range []string{"Успя ли да си починеш малко?", "Готова ли си?", "Стана ли ти ясно?", "Готово ли е яденето?", "как върви?", "успях", ""} {
		assert.Empty(t, a.nothingBegan(ctx, turn(m, "", nil)), m)
	}
	for name, in := range map[string]Input{
		"a tool was called":           turn("успя ли?", "има ли новини", storedAnswer("Има.", ptr("web_search \"новини\": results read (1 KB)"))),
		"an answer of the code":       turn("успя ли?", "какво можеш", storedAnswer("Ето какво мога…", ptr(CodeAnswerLog))),
		"no record is kept":           turn("успя ли?", "здравей", storedAnswer("Здравей!", nil)),
		"she promised work":           turn("успя ли?", "добре", storedAnswer("Ще започна работа по файла веднага.", ptr(""))),
		"he asked for a file":         turn("успя ли?", "запиши го в бележки.md", storedAnswer("Добре.", ptr(""))),
		"he asked for something done": turn("успя ли?", "преведи ми това изречение", storedAnswer("Добре.", ptr(""))),
	} {
		assert.Empty(t, a.nothingBegan(ctx, in), name)
	}
	planned := turn("успя ли?", "", nil)
	planned.Plan = &taskplan.Plan{}
	assert.Empty(t, a.nothingBegan(ctx, planned))

	// "The plan" with no plan in the conversation, whatever was done before it (2026-12-23).
	searched := storedAnswer("Има.", ptr("web_search \"новини\": results read (1 KB)"))
	for _, m := range []string{"Докъде стигна с плана?", "докъде сме с плана", "Лили, до къде си със задачата?", "докъде е планът"} {
		in := turn(m, "има ли новини", searched)
		assert.Equal(t, noPlanText, a.nothingBegan(ctx, in), m)
		in.Plan = &taskplan.Plan{}
		assert.Empty(t, a.nothingBegan(ctx, in), "with a plan: "+m)
	}
	for _, m := range []string{"докъде стигна с плана за почивката?", "докъде стигна с плана за файловете", "какъв е планът?", "докъде стигна с книгата?"} {
		assert.Empty(t, a.nothingBegan(ctx, turn(m, "", nil)), m)
	}

	files := func(f []jobs.DistillationFile, err error) *Answers {
		return &Answers{Distillation: func(context.Context, uuid.UUID, time.Time) ([]jobs.DistillationFile, error) { return f, err }}
	}
	assert.NotEmpty(t, files([]jobs.DistillationFile{{Status: "completed"}}, nil).nothingBegan(ctx, turn("Готово ли е?", "", nil)))
	assert.Empty(t, files([]jobs.DistillationFile{{Status: "processing"}}, nil).nothingBegan(ctx, turn("Готово ли е?", "", nil)), "a book is on its way")
	assert.Empty(t, files([]jobs.DistillationFile{{Status: "completed", Job: "available"}}, nil).nothingBegan(ctx, turn("Готово ли е?", "", nil)))
	assert.Empty(t, files(nil, errors.New("no database")).nothingBegan(ctx, turn("Готово ли е?", "", nil)), "it is not known")
}

func TestTheQuestionTheLastAnswerAnswered(t *testing.T) {
	line := func(role, text string) openai.ChatCompletionMessage {
		return openai.ChatCompletionMessage{Role: role, Content: text}
	}
	assert.Equal(t, "втори", questionBeforeLast([]openai.ChatCompletionMessage{
		line("user", "първи"), line("assistant", "а"), line("user", "втори"), line("assistant", "б"), line("user", "сега")}))
	assert.Equal(t, "първи", questionBeforeLast([]openai.ChatCompletionMessage{
		line("user", "първи"), line("assistant", "а"), line("user", "без отговор"), line("user", "сега")}))
	assert.Empty(t, questionBeforeLast([]openai.ChatCompletionMessage{line("user", "сега")}))
	assert.Empty(t, questionBeforeLast(nil))
}
