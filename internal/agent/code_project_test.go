package agent

import (
	"context"
	"errors"
	"strings"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/codeproject"
	"go-monolith/internal/llm"
)

// gateReader says that a message is about the project when it holds one of the words.
type gateReader struct {
	*llm.MockLLM
	about []string
	asked []string
}

func (m *gateReader) ChatWithJSONSchema(_ context.Context, req openai.ChatCompletionRequest, _ interface{}) (openai.ChatCompletionResponse, error) {
	text := req.Messages[len(req.Messages)-1].Content
	if !strings.Contains(req.Messages[0].Content, "whether the message is about that program") {
		return openai.ChatCompletionResponse{}, errors.New("down")
	}
	m.asked = append(m.asked, text)
	_, message, _ := strings.Cut(text, "His message: ")
	answer := `{"about": "other"}`
	for _, w := range m.about {
		if strings.Contains(message, w) {
			answer = `{"about": "project"}`
		}
	}
	return openai.ChatCompletionResponse{Choices: []openai.ChatCompletionChoice{{Message: openai.ChatCompletionMessage{Content: answer}}}}, nil
}

// paidReader answers the requests of the paid model in their order.
type paidReader struct {
	*llm.MockLLM
	answers []string
	asked   []openai.ChatCompletionRequest
}

func (m *paidReader) Chat(_ context.Context, req openai.ChatCompletionRequest) (openai.ChatCompletionResponse, error) {
	m.asked = append(m.asked, req)
	if len(m.answers) == 0 {
		return openai.ChatCompletionResponse{}, errors.New("down")
	}
	answer := m.answers[0]
	m.answers = m.answers[1:]
	return openai.ChatCompletionResponse{Choices: []openai.ChatCompletionChoice{{Message: openai.ChatCompletionMessage{Content: answer}}}}, nil
}

const (
	badgeAsk    = "къде се решава колко често се обновява значката? 100%s"
	badgeWant   = `{"places": ["badge.py::Badge.refresh"], "search": []}`
	badgeAnswer = "В badge.py, ред 3: BADGE_SECONDS е 60."
	consentTail = "Да изпращам ли части от този код на DeepSeek?"
)

func codeTalk(t *testing.T, answers ...string) (*taskRunEnv, *gateReader, *paidReader, *codeproject.Store) {
	t.Helper()
	e := newTaskRunEnv(t)
	gate := &gateReader{MockLLM: e.model, about: []string{"значк", "BADGE", "badge", "а защо"}}
	e.o.llmClient = gate
	paid := &paidReader{MockLLM: answeringModel(), answers: answers}
	store := codeproject.NewStore(e.db)
	e.o.WithPaidModel(paid, "deepseek-flash", true).WithCodeProjects(store, paid)
	e.attachBadge(t, store, "s")
	return e, gate, paid, store
}

func (e *taskRunEnv) attachBadge(t *testing.T, store *codeproject.Store, session string) {
	t.Helper()
	_, err := store.Put(context.Background(), e.userID, session, &codeproject.Project{Name: "Клиент", Folder: `C:\Тайна папка`, Files: []codeproject.File{{
		Path: "badge.py", Text: "\n\nBADGE_SECONDS = 60\n\nclass Badge:\n    def refresh(self):\n        return BADGE_SECONDS\n",
		Parts:  []codeproject.Part{{Name: "Badge", First: 5, Last: 7, Class: true}, {Name: "Badge.refresh", First: 6, Last: 7}},
		Values: []codeproject.Part{{Name: "BADGE_SECONDS", First: 3, Last: 3}},
	}}})
	require.NoError(t, err)
}

func sentTo(m *paidReader) string {
	var b strings.Builder
	for _, req := range m.asked {
		for _, x := range req.Messages {
			b.WriteString(x.Content + "\n")
		}
	}
	return b.String()
}

func TestAProjectIsAnsweredAboutOnlyAfterAYes(t *testing.T) {
	e, _, paid, store := codeTalk(t, badgeWant, badgeAnswer, badgeWant, "Защото така е записано в badge.py.", badgeWant, "Три пъти в cache.py.")
	streamed := len(e.model.Requests)

	out := streamedText(t, e.say(t, "s", badgeAsk))
	assert.Contains(t, out, "Закачил си проекта „Клиент“ (1 файл, 7 реда)")
	assert.Contains(t, out, "Първият въпрос струва около 0,2 цента, следващите – около 0,2")
	assert.True(t, strings.HasSuffix(strings.TrimSpace(out), consentTail))
	assert.True(t, codeanswers.AwaitsYes(out), "the buttons of the clients")
	assert.Empty(t, paid.asked, "nothing goes out before the yes")

	body := e.say(t, "s", "да")
	out = streamedText(t, body)
	assert.Contains(t, out, badgeAnswer, "the yes answers the question it was asked about")
	assert.Contains(t, out, "📁 По кода на „Клиент“, прочетен на ")
	assert.False(t, codeanswers.AwaitsYes(out))
	assert.Contains(t, body, "deepseek", "the client is told who answered")
	require.Len(t, paid.asked, 2)
	assert.Contains(t, paid.asked[0].Messages[0].Content, "## badge.py (7 lines)\nBadge:5, Badge.refresh:6")
	assert.Contains(t, paid.asked[0].Messages[1].Content, "Въпрос: "+badgeAsk+"\n")
	assert.Contains(t, paid.asked[1].Messages[1].Content, "3 BADGE_SECONDS = 60\n…\n6     def refresh(self):")
	assert.NotContains(t, sentTo(paid), "Тайна папка", "where the folder is stays home")
	assert.Equal(t, streamed, len(e.model.Requests), "the local model writes nothing")

	out = streamedText(t, e.say(t, "s", "а защо толкова?"))
	assert.Contains(t, out, "Защото така е записано")
	assert.Contains(t, paid.asked[2].Messages[1].Content, "Преди това те попитаха: "+badgeAsk+"\nТи отговори: "+badgeAnswer+"\n\nВъпрос: а защо толкова?")

	// Another conversation with the same folder is not asked again, and does not hear of this one.
	e.attachBadge(t, store, "other")
	out = streamedText(t, e.say(t, "other", "къде още се ползва значката?"))
	assert.Contains(t, out, "⚠ Това го няма в проекта: cache.py.")
	assert.NotContains(t, paid.asked[4].Messages[1].Content, "Преди това")
}

func TestAMessageAboutSomethingElseStaysAtHome(t *testing.T) {
	e, gate, paid, store := codeTalk(t, badgeWant, badgeAnswer)
	require.NoError(t, store.Allow(context.Background(), e.userID, `C:\Тайна папка`))
	streamed := len(e.model.Requests)
	e.say(t, "s", badgeAsk)
	asked := len(paid.asked)
	e.say(t, "s", "уморен съм от работа, пусни ми нещо весело за вечерта")
	assert.Len(t, paid.asked, asked, "it is not sent")
	require.Greater(t, len(e.model.Requests), streamed, "the local model answers")
	assert.Contains(t, gate.asked[len(gate.asked)-1], "He wrote before: "+badgeAsk+"\n\nLili answered: "+badgeAnswer+"\n\nHis message: уморен")
	for _, m := range e.model.Requests[len(e.model.Requests)-1].Messages {
		assert.NotContains(t, m.Content, "📁 По кода на", "the local model does not learn the line")
	}
}

func TestANoLeavesTheCodeHere(t *testing.T) {
	e, _, paid, store := codeTalk(t)
	e.say(t, "s", badgeAsk)
	out := streamedText(t, e.say(t, "s", "не"))
	assert.Contains(t, out, "кодът остава тук")
	info, err := store.Info(context.Background(), e.userID, "s")
	require.NoError(t, err)
	assert.False(t, info.Allowed)
	out = streamedText(t, e.say(t, "s", badgeAsk))
	assert.True(t, strings.HasSuffix(strings.TrimSpace(out), consentTail), "the next question asks again")
	assert.Empty(t, paid.asked)
}

func TestAYesAfterTheProjectIsTakenAwaySendsNothing(t *testing.T) {
	e, _, paid, store := codeTalk(t)
	e.say(t, "s", badgeAsk)
	_, err := store.Delete(context.Background(), e.userID, "s")
	require.NoError(t, err)
	assert.Contains(t, streamedText(t, e.say(t, "s", "да")), "вече не е закачен")
	assert.Empty(t, paid.asked)
}

func TestWhatBreaksGetsTheLinesToLookAt(t *testing.T) {
	e, _, paid, store := codeTalk(t, `{"places": [], "search": ["BADGE_SECONDS"]}`)
	require.NoError(t, store.Allow(context.Background(), e.userID, `C:\Тайна папка`))
	out := streamedText(t, e.say(t, "s", "какво ще се счупи, ако преименувам BADGE_SECONDS?"))
	assert.Contains(t, out, "`BADGE_SECONDS` (2)\nbadge.py\n  • ред 3: `BADGE_SECONDS = 60`\n  • ред 7: `return BADGE_SECONDS`")
	assert.Contains(t, out, "Файлове с такива редове: badge.py.")
	require.Len(t, paid.asked, 1, "no answer of the model")
	assert.Contains(t, paid.asked[0].Messages[1].Content, "`обект.име`")
}

func TestTheModelMayAskForMoreCodeOnce(t *testing.T) {
	e, _, paid, store := codeTalk(t, badgeWant, `{"places": ["badge.py"], "search": []}`, badgeWant)
	require.NoError(t, store.Allow(context.Background(), e.userID, `C:\Тайна папка`))
	out := streamedText(t, e.say(t, "s", badgeAsk))
	assert.Contains(t, out, "Не събрах достатъчно от кода")
	require.Len(t, paid.asked, 3)
	assert.Contains(t, paid.asked[2].Messages[1].Content, "вече не е възможно")
}

func TestWhenTheProjectCannotBeAnsweredItIsSaid(t *testing.T) {
	e, _, paid, store := codeTalk(t)
	require.NoError(t, store.Allow(context.Background(), e.userID, `C:\Тайна папка`))
	assert.Contains(t, streamedText(t, e.say(t, "s", badgeAsk)), "DeepSeek не отговори")
	assert.Len(t, paid.asked, 1)

	e.o.WithCodeProjects(store, nil)
	assert.Contains(t, streamedText(t, e.say(t, "s", badgeAsk)), "изключен за проекти (CODE_PROJECT_LLM")
	assert.Len(t, paid.asked, 1)
}

func TestTheButtonOfTheComputerKeepsTheProjectHere(t *testing.T) {
	e, _, paid, store := codeTalk(t)
	require.NoError(t, store.Allow(context.Background(), e.userID, `C:\Тайна папка`))
	home := false
	res, err := e.o.ProcessChatTurn(WithLLMChoice(context.Background(), &home), e.userID, ChatRequest{SessionID: "s", Content: badgeAsk})
	require.NoError(t, err)
	assert.Contains(t, res.Answer, "Не съм изпратила нищо")
	assert.Empty(t, paid.asked)
}
