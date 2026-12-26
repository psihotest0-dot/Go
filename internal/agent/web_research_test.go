package agent

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/llm"
	"go-monolith/internal/taskrun"
	"go-monolith/internal/webfetch"
)

// The Telegram turns of 2026-11-24, word for word.
const (
	researchAsk      = "Опитай да направиш справочник от примерите за проекти във твоята папка с файлове ,който би послужил за изграждане на успешен OCR проект"
	researchFollowUp = "От интернет имах предвид да,започни"
)

// researchReader is the model of a research env: it reads the request as the test says and keeps
// what it was given; the rest is the mock of the env.
type researchReader struct {
	*llm.MockLLM
	answer string
	fail   bool
	read   [][]openai.ChatCompletionMessage
}

func (m *researchReader) ChatWithJSONSchema(_ context.Context, req openai.ChatCompletionRequest, schema interface{}) (openai.ChatCompletionResponse, error) {
	if _, err := llm.SchemaJSON(schema); err != nil {
		return openai.ChatCompletionResponse{}, err
	}
	m.read = append(m.read, req.Messages)
	if m.fail {
		return openai.ChatCompletionResponse{}, errors.New("down")
	}
	return openai.ChatCompletionResponse{Choices: []openai.ChatCompletionChoice{{Message: openai.ChatCompletionMessage{Content: m.answer}}}}, nil
}

// researchEnv is the task-run env with the local fetch of pages, a search of its own and the model's
// reading of the request.
func researchEnv(t *testing.T, results string) (*taskRunEnv, *fakePages, *int, *researchReader) {
	t.Helper()
	e := newTaskRunEnv(t)
	searches := 0
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		searches++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(results))
	}))
	t.Cleanup(web.Close)
	t.Setenv("DEEPSEEK_API_KEY", "test-key")
	e.reg.webBaseURL, e.reg.httpClient = web.URL, web.Client()
	pages := &fakePages{title: "page", text: strings.Repeat("Tesseract reads text. ", 20)}
	e.reg.WithLocalWebFetch(pages)
	reader := &researchReader{MockLLM: e.model, answer: `{"wanted": "guide", "topic": "изграждане на OCR система", "query": "how to build an OCR system tutorial"}`}
	e.o.llmClient = reader
	return e, pages, &searches, reader
}

const ocrResults = `{"results":[` +
	`{"title":"Build your own OCR with Tesseract","url":"https://a.example/tesseract","site_name":"A Blog"},` +
	`{"title":"OCR in 10 minutes","url":"https://www.youtube.com/watch?v=x","site_name":"YouTube"},` +
	`{"title":"EasyOCR tutorial","url":"https://b.example/easyocr"}]}`

type paidGuides struct{ codeanswers.TaskRunWaker }

func (paidGuides) PaidGuides() bool { return true }

// GUIDE_LLM=deepseek: who writes it and the price are said before the yes.
func TestTheProposalOfAGuideNamesThePaidModel(t *testing.T) {
	for _, model := range []string{"local", "deepseek"} {
		t.Run(model, func(t *testing.T) {
			e, _, _, _ := researchEnv(t, ocrResults)
			if model == "deepseek" {
				e.o.runner = paidGuides{e.o.runner}
			}
			e.say(t, "s", researchAsk)
			out := streamedText(t, e.say(t, "s", researchFollowUp))
			assert.Equal(t, model == "deepseek", strings.Contains(out, "Пише го DeepSeek (платеният модел)"), out)
			assert.Contains(t, out, "Да започна ли?")
		})
	}
}

func TestAResearchIsProposedWithThePagesTheSearchFound(t *testing.T) {
	e, pages, searches, reader := researchEnv(t, ocrResults)
	e.say(t, "s", researchAsk)
	asked := len(e.model.Requests)

	out := streamedText(t, e.say(t, "s", researchFollowUp))

	assert.Equal(t, asked, len(e.model.Requests), "the code answers, the turn is not streamed by the model")
	assert.Equal(t, 1, *searches)
	assert.Contains(t, out, "Потърсих в интернет „how to build an OCR system tutorial“")
	assert.Contains(t, out, "един файл „изграждане на OCR система - справочник.md“")
	assert.Contains(t, out, "• Build your own OCR with Tesseract — A Blog")
	assert.Contains(t, out, "• EasyOCR tutorial — b.example")
	assert.NotContains(t, out, "YouTube", "a video gives no text")
	assert.Contains(t, out, "чак след твоето „да“")
	assert.Contains(t, out, "Да започна ли?")
	assert.Zero(t, pages.calls, "no page is opened before the yes")
	// The model read the request: the message before it too.
	require.Len(t, reader.read, 1)
	read := reader.read[0]
	require.Len(t, read, 3)
	assert.Contains(t, read[1].Content, "OCR проект")
	assert.Equal(t, researchFollowUp, read[2].Content)

	p, err := e.plans.Proposed(context.Background(), e.userID, "s")
	require.NoError(t, err)
	require.NotNil(t, p)
	assert.Equal(t, taskrun.KindResearch, p.Kind)
	assert.Equal(t, "справочник „изграждане на OCR система“ от страници в интернет", p.Goal)
	require.Len(t, p.Steps, 2)
	assert.Equal(t, "https://a.example/tesseract", p.Steps[0].Link)
	assert.Equal(t, "изграждане на OCR система", p.Steps[0].About)
	assert.Equal(t, "how to build an OCR system tutorial", p.Steps[0].Query)
	assert.Empty(t, p.Steps[0].Ref)
	assert.Empty(t, p.Steps[0].Also, "two pages were found, none waits")

	start := streamedText(t, e.say(t, "s", "да"))
	assert.Contains(t, start, "Започнах")
	assert.Contains(t, start, "всичко в един файл")
	running, err := e.plans.Running(context.Background(), e.userID, "s")
	require.NoError(t, err)
	require.NotNil(t, running)
	assert.Equal(t, taskrun.KindResearch, running.Kind)
	assert.Equal(t, 1, e.waker.n)
}

func TestTheOtherPagesFoundWaitInTheProposal(t *testing.T) {
	var results []string
	for _, n := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		results = append(results, `{"title":"OCR tutorial `+n+`","url":"https://`+n+`.example/ocr"}`)
	}
	e, _, _, _ := researchEnv(t, `{"results":[`+strings.Join(results, ",")+`]}`)
	out := streamedText(t, e.say(t, "s", "намери в интернет статии за OCR и направи справочник във файл"))
	assert.Contains(t, out, "Ако някоя не се отвори или не каже нищо ново, ще пробвам и:\n• OCR tutorial f — f.example\n• OCR tutorial g — g.example")
	p, err := e.plans.Proposed(context.Background(), e.userID, "s")
	require.NoError(t, err)
	require.Len(t, p.Steps, 5)
	assert.Equal(t, []string{"https://f.example/ocr", "https://g.example/ocr"}, p.Steps[0].Also)
}

func TestAResearchOnEverydayLifeLooksForBulgarianPages(t *testing.T) {
	var asked string
	e, _, _, reader := researchEnv(t, "")
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		asked = string(body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"results":[{"title":"Tomatoes on a balcony","url":"https://en.example/x"},{"title":"Домати на балкона","url":"https://bg.example/x"}]}`)
	}))
	t.Cleanup(web.Close)
	e.reg.webBaseURL, e.reg.httpClient = web.URL, web.Client()
	reader.answer = `{"wanted": "guide", "topic": "домати на балкон", "pages": "bulgarian", "query": "отглеждане на домати на балкон"}`
	out := streamedText(t, e.say(t, "s", "изрови от интернет материали за домати на балкон и ми сглоби документ"))
	assert.Contains(t, asked, "отглеждане на домати на балкон на български")
	assert.Contains(t, out, "• Домати на балкона — bg.example\n• Tomatoes on a balcony — en.example", "the Bulgarian ones first")
}

func TestWholeToAResearchIsNoTaskOverLinksOfTheLibrary(t *testing.T) {
	e, _, _, _ := researchEnv(t, ocrResults)
	e.say(t, "s", researchAsk)
	e.say(t, "s", researchFollowUp)

	e.say(t, "s", "цялата")

	running, err := e.plans.Running(context.Background(), e.userID, "s")
	require.NoError(t, err)
	assert.Nil(t, running, "the pages of a search are not put into the library to be read whole")
}

func TestAResearchWithNoReadablePageSaysSo(t *testing.T) {
	e, _, _, _ := researchEnv(t, `{"results":[{"title":"OCR","url":"https://www.youtube.com/watch?v=x"}]}`)
	out := streamedText(t, e.say(t, "s", "намери в интернет статии за OCR и направи справочник във файл"))
	assert.Contains(t, out, "не намерих страници, които мога да прочета като текст")
	p, err := e.plans.Proposed(context.Background(), e.userID, "s")
	require.NoError(t, err)
	assert.Nil(t, p)
}

func TestAResearchIsLeftToTheModelWhenTheRequestCannotBeRead(t *testing.T) {
	e, _, searches, reader := researchEnv(t, ocrResults)
	reader.fail = true
	asked := len(e.model.Requests)
	e.say(t, "s", "намери в интернет статии за OCR и направи справочник във файл")
	assert.Zero(t, *searches, "nothing is searched")
	assert.Greater(t, len(e.model.Requests), asked, "the model answers the turn")
	p, err := e.plans.Proposed(context.Background(), e.userID, "s")
	require.NoError(t, err)
	assert.Nil(t, p)
}

func TestTheWordsOfAResearchAloneProposeNothing(t *testing.T) {
	e, _, searches, reader := researchEnv(t, ocrResults)
	reader.answer = `{"wanted": "other", "topic": "ръководство", "query": "guide"}`
	asked := len(e.model.Requests)
	e.say(t, "s", "колега прочете в интернет ръководство и направи беля")
	require.Len(t, reader.read, 1, "the model is asked what is wanted")
	assert.Zero(t, *searches, "nothing is searched")
	assert.Greater(t, len(e.model.Requests), asked, "the model answers the turn")
	p, err := e.plans.Proposed(context.Background(), e.userID, "s")
	require.NoError(t, err)
	assert.Nil(t, p)
}

func TestReadPageReadsHereThenSaysWhyNot(t *testing.T) {
	pages := &fakePages{title: "Tesseract", text: "Tesseract reads text."}
	r := &DefaultToolRegistry{}
	r.WithLocalWebFetch(pages)
	title, text, err := r.ReadPage(context.Background(), "https://a.example/x")
	require.NoError(t, err)
	assert.Equal(t, "Tesseract", title)
	assert.Equal(t, "Tesseract reads text.", text)

	pages.err = &webfetch.Error{Reason: webfetch.ReasonBlocked}
	_, _, err = r.ReadPage(context.Background(), "https://a.example/x")
	require.Error(t, err)
	assert.Equal(t, "сайтът не пуска програми (отказ 401/403)", err.Error())

	_, _, err = r.ReadPage(context.Background(), "http://localhost/x")
	require.Error(t, err)
	assert.Equal(t, 1+1, pages.calls, "a local address is not fetched")

	_, _, err = (&DefaultToolRegistry{}).ReadPage(context.Background(), "https://a.example/x")
	assert.EqualError(t, err, "четенето на страници е изключено")
}
