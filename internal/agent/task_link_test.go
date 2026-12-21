package agent

import (
	"bytes"
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/taskrun"
	"go-monolith/internal/webfetch"
)

// linkTaskEnv is the task-run env with add_to_library, and links that the fake fetcher gives.
func linkTaskEnv(t *testing.T) (*taskRunEnv, *fakeFetcher, *fakeAdder) {
	t.Helper()
	e := newTaskRunEnv(t)
	f := &fakeFetcher{
		docs: map[string]*webfetch.Document{
			"https://a.example/paper.pdf": {Name: "paper.pdf", Kind: webfetch.KindPDF, Body: bytes.NewReader([]byte("%PDF-1.4 paper"))},
		},
		errs: map[string]error{"https://c.example/abstract": &webfetch.Error{Reason: webfetch.ReasonAbstractOnly}},
	}
	adder := &fakeAdder{}
	e.reg.WithLibraryAdd(f, adder)
	return e, f, adder
}

const linksMessage = "ето източниците: https://a.example/paper.pdf https://c.example/abstract"

func TestATaskOverTheLinksIsProposedWithWhatEachOneIs(t *testing.T) {
	e, _, adder := linkTaskEnv(t)
	e.say(t, "s", linksMessage)
	asked := len(e.model.Requests)

	out := streamedText(t, e.say(t, "s", "за всеки линк създай файл с информация за стратегии"))

	assert.Equal(t, asked, len(e.model.Requests), "the code answers, the model is not asked")
	assert.Contains(t, out, "Мога да сваля линковете в библиотеката един по един")
	assert.Contains(t, out, "• paper.pdf — PDF")
	assert.Contains(t, out, "Не стават (1)")
	assert.Contains(t, out, "c.example — страницата има само резюме")
	assert.Contains(t, out, "Да започна ли?")
	assert.Contains(t, out, "кажи „цялата“", "no recipe was named: the key facts, and how to get the whole")
	assert.Empty(t, adder.added, "nothing is added before the yes")

	p, err := e.plans.Proposed(context.Background(), e.userID, "s")
	require.NoError(t, err)
	require.NotNil(t, p)
	assert.Equal(t, taskrun.KindKeyFacts, p.Kind)
	require.Len(t, p.Steps, 1, "only the link that gives a document")
	assert.Equal(t, "https://a.example/paper.pdf", p.Steps[0].Link)
	assert.Empty(t, p.Steps[0].Ref)

	start := streamedText(t, e.say(t, "s", "да"))
	assert.Contains(t, start, "Започнах")
	running, err := e.plans.Running(context.Background(), e.userID, "s")
	require.NoError(t, err)
	require.NotNil(t, running)
	assert.Equal(t, taskrun.KindKeyFacts, running.Kind)
	assert.Equal(t, 1, e.waker.n, "the runner is woken")
}

func TestWholeToTheProposalStartsTheNotesOverTheWholeText(t *testing.T) {
	e, _, _ := linkTaskEnv(t)
	e.say(t, "s", linksMessage)
	e.say(t, "s", "за всеки линк създай файл с информация")

	out := streamedText(t, e.say(t, "s", "цялата"))

	assert.Contains(t, out, "Започнах")
	assert.Contains(t, out, "целия текст на части")
	running, err := e.plans.Running(context.Background(), e.userID, "s")
	require.NoError(t, err)
	require.NotNil(t, running)
	assert.Equal(t, taskrun.KindFull, running.Kind)
	assert.Equal(t, "подробни бележки по целия текст на всеки от 1 линка", running.Goal)
	assert.Equal(t, "https://a.example/paper.pdf", running.Steps[0].Link, "the same steps")
}

func TestATaskOverLinksWithoutLinksSaysWhereToPutThem(t *testing.T) {
	e, _, _ := linkTaskEnv(t)
	out := streamedText(t, e.say(t, "s", "за всеки линк създай файл с информация"))
	assert.Contains(t, out, "Не виждам линкове")
	p, err := e.plans.Proposed(context.Background(), e.userID, "s")
	require.NoError(t, err)
	assert.Nil(t, p)
}

func TestLinksThatAllGiveNothingStartNothing(t *testing.T) {
	e, _, _ := linkTaskEnv(t)
	e.say(t, "s", "ето: https://c.example/abstract")
	out := streamedText(t, e.say(t, "s", "за всеки линк създай файл с информация"))
	assert.Contains(t, out, "нищо не започвам")
	p, err := e.plans.Proposed(context.Background(), e.userID, "s")
	require.NoError(t, err)
	assert.Nil(t, p)
}

func TestWithoutLibraryAddTheTaskOverLinksIsNotTheCodes(t *testing.T) {
	e := newTaskRunEnv(t)
	e.say(t, "s", linksMessage)
	out := streamedText(t, e.say(t, "s", "за всеки линк създай файл с информация"))
	assert.NotContains(t, out, "Мога да сваля линковете")
}

func TestAddLinkPutsTheDocumentIntoTheLibraryAndSaysWhyNot(t *testing.T) {
	f := &fakeFetcher{
		docs: map[string]*webfetch.Document{"https://a.example/paper.pdf": pdfDoc("paper.pdf")},
		errs: map[string]error{
			"https://d.example/blocked":  &webfetch.Error{Reason: webfetch.ReasonBlocked},
			"https://e.example/huge.pdf": webfetch.ErrTooLarge,
		},
	}
	adder := &fakeAdder{dup: map[string]bool{}}
	r := addTool(f, adder)

	id, name, err := r.AddLink(context.Background(), uuid.New(), "https://a.example/paper.pdf")
	require.NoError(t, err)
	assert.NotEqual(t, uuid.Nil, id)
	assert.Equal(t, "paper.pdf", name)
	assert.Contains(t, adder.added, "paper.pdf")

	_, _, err = r.AddLink(context.Background(), uuid.New(), "https://d.example/blocked")
	require.Error(t, err)
	assert.Equal(t, "сайтът не пуска програми (отказ 401/403)", err.Error())
	_, _, err = r.AddLink(context.Background(), uuid.New(), "https://e.example/huge.pdf")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "по-голям от")

	_, _, err = (&DefaultToolRegistry{}).AddLink(context.Background(), uuid.New(), "https://a.example/paper.pdf")
	assert.EqualError(t, err, "свалянето на линкове е изключено")
}

func TestTheHelpListNamesTheTaskOverLinks(t *testing.T) {
	e, _, _ := linkTaskEnv(t)
	assert.Contains(t, helpOf(e.o), "За всеки линк направи файл")
	plain := orchestratorWith(t, e.attachmentEnv, answeringModel()).WithFileTools()
	assert.NotContains(t, helpOf(plain), "За всеки линк направи файл", "not without the tasks of the server")
}
