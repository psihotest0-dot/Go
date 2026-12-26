package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/llm"
	"go-monolith/internal/program"
	"go-monolith/internal/taskplan"
	"go-monolith/internal/taskrun"
)

// programMaker is a runner that writes programs.
type programMaker struct {
	llm.MockLLM
	n           int
	ready, paid bool
}

func (m *programMaker) Wake()                                 { m.n++ }
func (m *programMaker) Programs(context.Context) (bool, bool) { return m.ready, m.paid }

const (
	storeAsk  = "Направи ми програма за малкия ми магазин: добавям стока с цена и при продажба бройката намалява. Нищо да не трие"
	storeRead = `{"message": "program", "name": "Склад", "what": "Програма за малък магазин.", "wants": ["добавя стока с цена", "при продажба бройката намалява", "нищо да не трие", "праща фактури по пощата"]}`
	notOrder  = `{"message": "other", "name": "", "what": "", "wants": []}`
)

func programTalk(t *testing.T, maker *programMaker, answers ...string) (*taskRunEnv, *projectReader) {
	t.Helper()
	e := newTaskRunEnv(t)
	reader := &projectReader{MockLLM: e.model, answers: answers}
	e.o.llmClient = reader
	if maker != nil {
		e.o.WithTaskRun(e.plans, maker)
	}
	return e, reader
}

func (e *taskRunEnv) waitingOrder(t *testing.T) *program.Order {
	t.Helper()
	p, err := e.plans.Proposed(context.Background(), e.userID, "s")
	require.NoError(t, err)
	return taskrun.ProgramOrder(p)
}

func (e *taskRunEnv) runningPlan(t *testing.T) *taskplan.Plan {
	t.Helper()
	p, err := e.plans.Running(context.Background(), e.userID, "s")
	require.NoError(t, err)
	return p
}

func TestAProgramIsShownAsAListAndStartedByAYes(t *testing.T) {
	maker := &programMaker{ready: true, paid: true}
	e, _ := programTalk(t, maker, storeRead)
	streamed := len(e.model.Requests)

	out := streamedText(t, e.say(t, "s", storeAsk))
	assert.Contains(t, out, "Ето как разбрах „Склад“: Програма за малък магазин.\n\nЩе прави това:\n• добавя стока с цена\n• при продажба бройката намалява\n• нищо да не трие\n\n", "the invoices nobody has asked for")
	assert.Contains(t, out, `в отделна папка „Програми\Склад“`)
	assert.Contains(t, out, "На компютъра ти не пускам нищо.")
	assert.Contains(t, out, "Пише я DeepSeek (платеният модел): при него отива само тази поръчка")
	assert.Contains(t, out, "най-много около 10")
	assert.Contains(t, out, "Да започна ли?")
	assert.NotContains(t, out, "Знам малко")
	assert.Equal(t, streamed, len(e.model.Requests), "the code answers")
	assert.Nil(t, e.runningPlan(t))
	assert.Zero(t, maker.n)

	out = streamedText(t, e.say(t, "s", "да"))
	assert.Contains(t, out, "Започнах")
	assert.Contains(t, out, "пробвам в затвореното място")
	running := e.runningPlan(t)
	require.NotNil(t, running)
	assert.Equal(t, taskrun.KindProgram, running.Kind)
	assert.Equal(t, []string{storeAsk}, taskrun.ProgramOrder(running).Said)
	assert.Len(t, running.Steps, 3)
	assert.Equal(t, 1, maker.n)
}

func TestAnOrderIsCorrectedByASentence(t *testing.T) {
	e, reader := programTalk(t, &programMaker{ready: true}, storeRead,
		`{"message": "answers", "name": "Склад", "what": "Програма за магазин", "wants": ["добавя стока с цена", "показва кое е под минимума"]}`,
		`{"message": "answers", "name": "Рафтове", "what": "Програма за магазин", "wants": ["добавя стока с цена"]}`,
		`{"message": "answers", "name": "Магазинче", "what": "Програма за магазин", "wants": ["добавя стока с цена", "пише и датата"]}`)
	assert.Contains(t, streamedText(t, e.say(t, "s", storeAsk)), "Пише я местният модел, безплатно")
	out := streamedText(t, e.say(t, "s", "не, искам и да показва кое е под минимума"))
	assert.Contains(t, out, "• показва кое е под минимума")
	assert.Contains(t, out, "Да започна ли?")
	assert.Contains(t, reader.read[1], "- добавя стока с цена")
	assert.Equal(t, []string{storeAsk, "не, искам и да показва кое е под минимума"}, e.waitingOrder(t).Said)
	assert.Equal(t, "Рафтове", nameAfter(t, e, "кръсти я Рафтове"))
	out = streamedText(t, e.say(t, "s", "не, нека пише и датата"))
	assert.Contains(t, out, "• пише и датата", "a short correction begins with a no too")
	assert.Contains(t, out, "„Рафтове“", "the name stays when it was not spoken of")
	assert.Contains(t, out, "около 3 минути")
	assert.Contains(t, streamedText(t, e.say(t, "s", "да")), "(≈ 3 минути)", "the same time")
}

func TestAProgramWaitsThroughOtherMessagesAndTheirYes(t *testing.T) {
	e, _ := programTalk(t, &programMaker{ready: true}, storeRead, notOrder, notOrder, notOrder)
	e.say(t, "s", storeAsk)
	e.say(t, "s", "какво време ще е утре")
	require.NotNil(t, e.waitingOrder(t))
	assert.Equal(t, 1, e.waitingOrder(t).Others)
	e.say(t, "s", "да")
	assert.Nil(t, e.runningPlan(t), "the yes is for what was said since")
	e.say(t, "s", "много съм уморен днес")
	require.NotNil(t, e.waitingOrder(t))
	e.say(t, "s", "разкажи ми нещо интересно")
	assert.Nil(t, e.waitingOrder(t), "after the third it is over")
}

func TestAProgramIsLeftByANoOrWrittenInTheChat(t *testing.T) {
	e, _ := programTalk(t, &programMaker{ready: true}, storeRead, storeRead)
	e.say(t, "s", storeAsk)
	assert.Contains(t, streamedText(t, e.say(t, "s", "не, откажи се")), "няма да правя програмата")
	assert.Nil(t, e.waitingOrder(t))

	e.say(t, "s", storeAsk)
	require.NotNil(t, e.waitingOrder(t))
	streamed := len(e.model.Requests)
	e.say(t, "s", "дай ми само кода")
	assert.Nil(t, e.waitingOrder(t))
	assert.Greater(t, len(e.model.Requests), streamed, "the model writes it")
}

func TestAnotherProgramBeginsAnew(t *testing.T) {
	e, _ := programTalk(t, &programMaker{ready: true}, storeRead, `{"message": "new_program", "name": "", "what": "", "wants": []}`,
		`{"message": "program", "name": "Кредит", "what": "Калкулатор за кредит", "wants": ["калкулатор за кредит"]}`)
	e.say(t, "s", storeAsk)
	out := streamedText(t, e.say(t, "s", "по-добре ми направи калкулатор за кредит"))
	assert.Contains(t, out, "Ето как разбрах „Кредит“")
	assert.Contains(t, out, "Знам малко за нея", "one thing is said of it")
	assert.Equal(t, []string{"по-добре ми направи калкулатор за кредит"}, e.waitingOrder(t).Said)
}

func TestWhatIsNoOrderIsTheModels(t *testing.T) {
	e, reader := programTalk(t, &programMaker{ready: true}, notOrder)
	e.say(t, "s", "измисли ми една игра с думи")
	assert.Len(t, reader.read, 1)
	for _, m := range []string{"напиши ми скрипт на PowerShell, който чисти папката", "направи ми програма за тренировки за 3 дни", "какво е скрипт?",
		"искаш ли да играем една игра с думи", "направено е като улички, навремето имаше една игра за телефон, змия"} {
		e.say(t, "s", m)
	}
	assert.Len(t, reader.read, 1, "these are not even read")
	assert.Nil(t, e.waitingOrder(t))
	e.say(t, "s", storeAsk) // the reader is down
	assert.Nil(t, e.waitingOrder(t))
}

func TestWithoutTheClosedPlaceNoProgramIsPromised(t *testing.T) {
	e, _ := programTalk(t, &programMaker{}, storeRead)
	streamed := len(e.model.Requests)
	assert.NotContains(t, streamedText(t, e.say(t, "s", storeAsk)), "Да започна ли?")
	assert.Nil(t, e.waitingOrder(t))
	assert.Greater(t, len(e.model.Requests), streamed)
}

func TestARunnerThatWritesNoProgramsIsNotAskedForOne(t *testing.T) {
	e, reader := programTalk(t, nil, storeRead)
	e.say(t, "s", storeAsk)
	assert.Empty(t, reader.read)
}

// nameAfter is the name of the order that waits after a message.
func nameAfter(t *testing.T, e *taskRunEnv, message string) string {
	t.Helper()
	e.say(t, "s", message)
	return e.waitingOrder(t).Name
}

const (
	bigStoreAsk  = "направи ми програма за магазина: стоки, доставки, продажби, отчет, отстъпки, фактури, клиенти"
	bigStoreRead = `{"message": "program", "name": "Склад", "what": "програма за магазин", "wants": ["стоки", "доставки", "продажби", "отчет", "отстъпки", "фактури", "клиенти"]}`
)

func TestABigProgramIsProposedInParts(t *testing.T) {
	e, _ := programTalk(t, &programMaker{ready: true}, bigStoreRead)
	out := streamedText(t, e.say(t, "s", bigStoreAsk))
	assert.Contains(t, out, "Поръчката е голяма, затова ще я правя на 2 части: всяка се пробва, преди да започне следващата.")
	assert.Contains(t, out, "Пише я местният модел, безплатно, около 6 минути")
	assert.Contains(t, out, "Ще се ползва с писане на команди. Ако я искаш с прозорец и бутони или като страница, кажи го.")
	out = streamedText(t, e.say(t, "s", "да"))
	assert.Contains(t, out, "част по част")
	assert.Contains(t, out, "6 минути")
	assert.Len(t, e.runningPlan(t).Steps, 5)
}

func TestAFullListSaysThatThereIsMore(t *testing.T) {
	const rest = "\n• и останалото от думите ти, ако нещо не се е побрало в този списък\n"
	full := `{"message": "program", "name": "Склад", "what": "програма за магазин", "wants": ["стоки"` + strings.Repeat(`, "продажби"`, 19) + `]}`
	e, _ := programTalk(t, &programMaker{ready: true}, full, strings.Replace(full, `"program"`, `"answers"`, 1), bigStoreRead)
	assert.Contains(t, streamedText(t, e.say(t, "s", bigStoreAsk)), rest)
	assert.Equal(t, 1, strings.Count(streamedText(t, e.say(t, "s", "и с отчет за месеца")), rest))
	assert.NotContains(t, streamedText(t, e.say(t, "another", bigStoreAsk)), rest)
}

func TestThePaidModelMakesABigProgramAtOnce(t *testing.T) {
	e, _ := programTalk(t, &programMaker{ready: true, paid: true}, bigStoreRead)
	out := streamedText(t, e.say(t, "s", bigStoreAsk))
	assert.NotContains(t, out, "части")
	assert.Contains(t, out, "Обикновено струва 1-3 цента, най-много около 10, и отнема около 2 минути")
	out = streamedText(t, e.say(t, "s", "да"))
	assert.NotContains(t, out, "част по част")
	assert.Len(t, e.runningPlan(t).Steps, 3)
}

func TestHowAProgramLooksIsNotAskedWhenItIsSaid(t *testing.T) {
	e, _ := programTalk(t, &programMaker{ready: true}, storeRead)
	out := streamedText(t, e.say(t, "s", storeAsk+" с прозорец и бутони"))
	assert.Contains(t, out, "Ето как разбрах")
	assert.NotContains(t, out, "Ще се ползва с писане на команди")
	assert.NotContains(t, out, "на 2 части")
}

func TestAnExampleIsCorrectedByASentence(t *testing.T) {
	e, reader := programTalk(t, &programMaker{ready: true, paid: true}, storeRead,
		`{"message": "answers", "name": "Склад", "what": "Програма за магазин", "wants": ["добавя стока с цена"]}`, notOrder, `{"message": "new_program", "name": "", "what": "", "wants": []}`, storeRead)
	reader.examples = []string{
		`{"examples": [{"do": "Имаш 20 мляко и продаваш 3", "get": "остават [1]", "steps": "", "sums": ["20-3"]}, {"do": "Продаваш 5, а имаш 2", "get": "казва, че няма толкова", "sums": []}]}`,
		`{"examples": [{"do": "Имаш 20 мляко и продаваш 3", "get": "остават 17 от 20", "sums": []}, {"do": "Продаваш 5, а имаш 2", "get": "продава 2 и казва, че още 3 липсват", "sums": []}]}`,
	}
	out := streamedText(t, e.say(t, "s", storeAsk))
	assert.Contains(t, out, "• нищо да не трие\n\nНапример:\n• Имаш 20 мляко и продаваш 3 → остават 17\n• Продаваш 5, а имаш 2 → казва, че няма толкова\nАко някой пример не е верен, кажи ми как трябва да е: програмата ще я проверя точно с тях.")
	assert.Contains(t, reader.asked[0], "THE ORDER:\n"+storeAsk)

	const corrected = "вторият пример не е така: нека продаде 2 и да каже, че още 3 липсват"
	out = streamedText(t, e.say(t, "s", corrected))
	assert.Contains(t, reader.read[1], "WITH THESE EXAMPLES:\n- Имаш 20 мляко и продаваш 3 → остават 17")
	assert.Contains(t, reader.asked[1], "THE EXAMPLES THEY WERE SHOWN BEFORE THEIR NEWEST MESSAGE:\n- Имаш 20 мляко и продаваш 3 → остават 17\n- Продаваш 5, а имаш 2 → казва, че няма толкова\n\nTHEIR NEWEST MESSAGE:\n"+corrected+"\n")
	assert.Contains(t, out, "• Продаваш 5, а имаш 2 → продава 2 и казва, че още 3 липсват\n", "the numbers are the person's own")
	assert.NotContains(t, out, "остават 17 от 20")
	require.Len(t, e.waitingOrder(t).Shown, 1)

	e.say(t, "s", "какво време ще е утре")
	assert.Len(t, e.waitingOrder(t).Shown, 1, "they wait with the order")
	assert.Len(t, reader.asked, 2)
	e.say(t, "s", "по-добре ми направи друга програма за магазина")
	assert.NotContains(t, reader.asked[2], "THE EXAMPLES THEY WERE SHOWN", "another program begins anew")
	assert.Empty(t, e.waitingOrder(t).Shown)
}
