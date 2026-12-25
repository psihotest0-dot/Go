package agent

import (
	"context"
	"errors"
	"strings"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/bizplan"
	"go-monolith/internal/llm"
	"go-monolith/internal/taskrun"
)

// projectReader reads the talk of a plan of a business: the answers in their order for the person's words,
// one answer for the searches.
type projectReader struct {
	*llm.MockLLM
	answers []string
	read    []string
	// examples are the answers for the examples of a program, none after them; asked are the requests.
	examples []string
	asked    []string
}

const projectSearchesAnswer = `{"law": "регистрация на обект за храна", "tax": "праг за ДДС", "prices": "цени на супа Пловдив", "customers": ""}`

func (m *projectReader) ChatWithJSONSchema(_ context.Context, req openai.ChatCompletionRequest, schema interface{}) (openai.ChatCompletionResponse, error) {
	if _, err := llm.SchemaJSON(schema); err != nil {
		return openai.ChatCompletionResponse{}, err
	}
	answer := projectSearchesAnswer
	if strings.Contains(req.Messages[0].Content, "you show them 2 or 3 examples") {
		m.asked, answer = append(m.asked, req.Messages[len(req.Messages)-1].Content), `{"examples": []}`
		if len(m.examples) > 0 {
			answer, m.examples = m.examples[0], m.examples[1:]
		}
	} else if !strings.HasPrefix(req.Messages[0].Content, "You write four web searches") {
		m.read = append(m.read, req.Messages[1].Content)
		if len(m.answers) == 0 {
			return openai.ChatCompletionResponse{}, errors.New("down")
		}
		answer = m.answers[0]
		m.answers = m.answers[1:]
	}
	return openai.ChatCompletionResponse{Choices: []openai.ChatCompletionChoice{{Message: openai.ChatCompletionMessage{Content: answer}}}}, nil
}

// readAs is an answer of the reader: the kind of the message and what differs from an idea nobody spoke of.
func readAs(kind string, fields string) string {
	all := `"name": "", "what": "", "customers": "", "unit": "", "price": null, "unit_costs": [], "monthly_costs": [], "start_costs": [], "money": null, "goal": null, "days": null, "most": null`
	if fields != "" {
		all += ", " + fields // the last of two equal keys counts
	}
	return `{"message": "` + kind + `", ` + all + `}`
}

const (
	soupAsk    = "Направи ми бизнес план за топла супа с доставка до офиси"
	soupWhat   = `"name": "Супа", "what": "топла супа с доставка", "customers": "plan", "unit": "порция"`
	soupWords  = "малки офиси, 5,50 € порцията, продукти 1,60, опаковка 25 цента, наем 450, имам 12 хил., кухня 5 200, 21 дни, 60 на ден, искам 1500"
	soupFields = `"name": "Супа", "what": "топла супа с доставка", "customers": "малки офиси", "unit": "порция", "price": 5.5, ` +
		`"unit_costs": [{"name": "продукти", "amount": 1.6, "per": "unit"}, {"name": "опаковка", "amount": 0.25, "per": "unit"}], ` +
		`"monthly_costs": [{"name": "наем", "amount": 450, "per": "month"}, {"name": "ток", "amount": 200, "per": "month"}], ` +
		`"start_costs": [{"name": "кухня", "amount": 5200, "per": "once"}], "money": 12000, "goal": 1500, "days": 21, "most": 60`
)

func projectTalk(t *testing.T, answers ...string) (*taskRunEnv, *projectReader, *int) {
	t.Helper()
	e, _, searches, _ := researchEnv(t, ocrResults)
	reader := &projectReader{MockLLM: e.model, answers: answers}
	e.o.llmClient = reader
	return e, reader, searches
}

func (e *taskRunEnv) waitingIdea(t *testing.T) *bizplan.Idea {
	t.Helper()
	p, err := e.plans.Proposed(context.Background(), e.userID, "s")
	require.NoError(t, err)
	return taskrun.ProjectIdea(p)
}

func TestAPlanOfABusinessIsAskedAboutProposedAndStarted(t *testing.T) {
	e, reader, searches := projectTalk(t, readAs("plan", soupWhat), readAs("answers", soupFields))
	streamed := len(e.model.Requests)

	out := streamedText(t, e.say(t, "s", soupAsk))
	assert.Contains(t, out, "Ще ти помогна с бизнес план за „Супа“")
	assert.Contains(t, out, "1. Какво точно ще се продава, на кого и къде?", "\"plan\" is no customer")
	assert.Contains(t, out, "5. Колко дни в месеца")
	assert.NotContains(t, out, "Да започна ли?")

	out = streamedText(t, e.say(t, "s", soupWords))
	assert.Contains(t, reader.read[1], "THE ASSISTANT ASKED:\n1. Какво точно")
	assert.Contains(t, reader.read[1], soupAsk)
	assert.Contains(t, out, "Ето как разбрах „Супа“: топла супа с доставка. Клиенти: малки офиси.")
	assert.Contains(t, out, "остават 3,65 € от всяка")
	assert.Contains(t, out, "Месечни разходи: наем 450 €\n", "the 200 for electricity nobody has said")
	assert.Contains(t, out, "след началните разходи остават 6 800 €")
	assert.Contains(t, out, "файл „Супа - бизнес план.md“ с раздели: Накратко; Клиенти и конкуренти;")
	assert.Contains(t, out, "• „регистрация на обект за храна“\n• „праг за ДДС“\n• „цени на супа Пловдив“\n• „клиенти за топла супа с доставка“")
	assert.Contains(t, out, "Пише го местният модел")
	assert.True(t, strings.HasSuffix(strings.TrimSpace(out), "Да започна ли?"))
	assert.Zero(t, *searches, "nothing is searched before the yes")
	assert.Equal(t, streamed, len(e.model.Requests), "the code answers")

	out = streamedText(t, e.say(t, "s", "да"))
	assert.Contains(t, out, "Започнах")
	assert.Contains(t, out, "раздел по раздел в един файл")
	running, err := e.plans.Running(context.Background(), e.userID, "s")
	require.NoError(t, err)
	require.NotNil(t, running)
	assert.Equal(t, taskrun.KindProject, running.Kind)
	assert.Equal(t, []string{soupAsk, soupWords}, taskrun.ProjectIdea(running).Said)
	assert.Len(t, running.Steps, 12)
	assert.Equal(t, 1, e.waker.n)
}

func TestWhatIsNotKnownIsNotAskedTwice(t *testing.T) {
	e, reader, _ := projectTalk(t, readAs("plan", soupWhat))
	e.say(t, "s", soupAsk)
	out := streamedText(t, e.say(t, "s", "не знам още"))
	assert.Len(t, reader.read, 1, "no reading for that")
	assert.Contains(t, out, "Още не знам: кои са клиентите, цената, разходите за една бройка")
	assert.Contains(t, out, "Да започна ли?")
}

func TestThePlanIsCorrectedByASentence(t *testing.T) {
	e, _, _ := projectTalk(t, readAs("plan", soupFields), readAs("answers", strings.Replace(soupFields, `"price": 5.5`, `"price": 6`, 1)))
	out := streamedText(t, e.say(t, "s", soupAsk+": "+soupWords))
	assert.Contains(t, out, "Да започна ли?", "all is said in the first message")
	out = streamedText(t, e.say(t, "s", "не, цената е 6 €"))
	assert.Contains(t, out, "цена 6 €")
	assert.Contains(t, out, "Да започна ли?")
}

func TestTheTalkWaitsThroughOtherMessagesAndTheirYes(t *testing.T) {
	e, _, _ := projectTalk(t, readAs("plan", soupFields), readAs("answers", soupFields), readAs("answers", soupFields), readAs("other", ""), readAs("other", ""))
	e.say(t, "s", soupAsk+": "+soupWords)

	// A question about something of the plan that the reader took for an answer.
	e.say(t, "s", "а какво е осигуровка?")
	require.NotNil(t, e.waitingIdea(t))
	assert.Equal(t, 1, e.waitingIdea(t).Others)
	e.say(t, "s", "да")
	running, err := e.plans.Running(context.Background(), e.userID, "s")
	require.NoError(t, err)
	assert.Nil(t, running, "the yes is for what was said since")

	// The plan is taken up again.
	out := streamedText(t, e.say(t, "s", "продължи с плана за супата"))
	assert.Contains(t, out, "Да започна ли?")
	assert.Zero(t, e.waitingIdea(t).Others)

	e.waitingIdea(t)
	e.say(t, "s", "какво време ще е утре")
	e.say(t, "s", "много съм уморен днес")
	assert.Equal(t, 2, e.waitingIdea(t).Others)
	e.o.llmClient.(*projectReader).answers = []string{readAs("other", "")}
	e.say(t, "s", "разкажи ми нещо интересно")
	assert.Nil(t, e.waitingIdea(t), "after the third the talk is over")
}

func TestThePlanIsLeftByANo(t *testing.T) {
	e, _, _ := projectTalk(t, readAs("plan", soupWhat))
	e.say(t, "s", soupAsk)
	assert.Contains(t, streamedText(t, e.say(t, "s", "не, откажи се")), "Добре, оставям бизнес плана.")
	assert.Nil(t, e.waitingIdea(t))
}

func TestAnotherPlanBeginsAnew(t *testing.T) {
	e, reader, _ := projectTalk(t, readAs("plan", soupWhat), readAs("new_plan", ""), readAs("plan", `"name": "Мед", "what": "продажба на мед"`))
	e.say(t, "s", soupAsk)
	out := streamedText(t, e.say(t, "s", "по-добре направи бизнес план за продажба на мед"))
	assert.Contains(t, out, "бизнес план за „Мед“")
	assert.NotContains(t, reader.read[2], "супа")
	assert.Equal(t, []string{"по-добре направи бизнес план за продажба на мед"}, e.waitingIdea(t).Said)
}

func TestAMessageThatAsksForNoPlanIsTheModels(t *testing.T) {
	e, reader, _ := projectTalk(t, readAs("other", ""))
	e.say(t, "s", "какво е бизнес план?")
	assert.Len(t, reader.read, 1)
	assert.Nil(t, e.waitingIdea(t))
	e.say(t, "s", "какъв е планът за утре?")
	assert.Len(t, reader.read, 1, "without the words the reader is not asked")
	e.say(t, "s", soupAsk) // the reader is down
	assert.Nil(t, e.waitingIdea(t))
}
