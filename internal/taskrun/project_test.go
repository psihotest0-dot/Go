package taskrun

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/bizplan"
	"go-monolith/internal/llm"
	"go-monolith/internal/retrieval"
	"go-monolith/internal/taskplan"
)

// planWriter writes the sections, looks the plan over, and makes notes of pages, each as the test says, and
// keeps the requests.
type planWriter struct {
	llm.MockLLM
	sections map[string][]string // by a word of the title; the last answer again after them
	review   string
	notes    string
	err      error
	requests []openai.ChatCompletionRequest
}

func (w *planWriter) Chat(_ context.Context, req openai.ChatCompletionRequest) (openai.ChatCompletionResponse, error) {
	w.requests = append(w.requests, req)
	if w.err != nil {
		return openai.ChatCompletionResponse{}, w.err
	}
	answer := w.notes
	system := req.Messages[0].Content
	switch {
	case strings.HasPrefix(system, "Преглеждаш готов бизнес план"):
		answer = w.review
	case strings.HasPrefix(system, "Пишеш бизнес план"):
		answer = goodSection
		ask := req.Messages[1].Content
		ask = ask[strings.LastIndex(ask, "Напиши раздел"):]
		for word, answers := range w.sections {
			if strings.Contains(ask, "„"+word) {
				answer = answers[0]
				if len(answers) > 1 {
					w.sections[word] = answers[1:]
				}
			}
		}
	}
	return openai.ChatCompletionResponse{Choices: []openai.ChatCompletionChoice{{Message: openai.ChatCompletionMessage{Content: answer}}}}, nil
}

func (w *planWriter) asked(part string) int {
	n := 0
	for _, r := range w.requests {
		if strings.Contains(r.Messages[len(r.Messages)-1].Content, part) {
			n++
		}
	}
	return n
}

// goodSection has only what the facts of the test have: 5,50 €, 466 sales, the pages [2] and [3].
const goodSection = "Продаваш топла супа с питка на малки офиси в центъра на града, на цена 5,50 € за порция. За нула ти трябват 466 порции на месец. " +
	"Обектът се регистрира, преди да започне работа [2]. Първата седмица обиколи 20 офиса и питай кой би поръчал."

// planWeb is the search and the pages of a plan.
type planWeb struct {
	fakePages
	found   map[string][]WebHit
	queries []string
}

func (w *planWeb) FindPages(_ context.Context, query string) ([]WebHit, error) {
	w.queries = append(w.queries, query)
	hits, ok := w.found[query]
	if !ok {
		return nil, errors.New("down")
	}
	return hits, nil
}

// planLibrary is the search in the books.
type planLibrary struct{ found []retrieval.SearchResult }

func (planLibrary) SearchFileChunks(context.Context, uuid.UUID, uuid.UUID, string, int) ([]retrieval.SearchResult, error) {
	return nil, nil
}

func (l planLibrary) SearchRawPool(context.Context, uuid.UUID, string, int, int) ([]retrieval.SearchResult, error) {
	return l.found, nil
}

func soupIdea() *bizplan.Idea {
	return &bizplan.Idea{Name: "Супа на колело", What: "топла супа с доставка", Customers: "малки офиси", Unit: "порция супа", Price: 5.50,
		UnitCosts:    []bizplan.Cost{{Name: "продукти", Amount: 1.60}, {Name: "опаковка", Amount: 0.25}},
		MonthlyCosts: []bizplan.Cost{{Name: "всичко", Amount: 1700}}, StartCosts: []bizplan.Cost{{Name: "оборудване", Amount: 10300}},
		Money: 12000, Days: 21, Most: 60, Said: []string{"искам да продавам супа с колело"}}
}

// projectEnv starts the plan of the soup: a book, a search of laws with two pages, one of prices that fails.
func projectEnv(t *testing.T, local, paid *planWriter) (*env, *planWeb) {
	t.Helper()
	e := newEnv(t)
	web := &planWeb{found: map[string][]WebHit{"закони": {
		{Title: "Регистрация в БАБХ", Link: "https://law.example/babh"}, {Title: "Данъци за малък бизнес", Link: "https://tax.example/dds"}, {Title: "Трета", Link: "https://c.example/3"}}}}
	web.pages = map[string][2]string{
		"https://law.example/babh": {"Регистрация на обект в БАБХ", "Обект за храни се регистрира в БАБХ, преди да започне работа. Таксата е 51 евро."},
		"https://tax.example/dds":  {"Данъци за малък бизнес", "Регистрацията по ДДС е задължителна над 51 130 евро оборот. Такса 51 няма."},
	}
	library := planLibrary{found: []retrieval.SearchResult{{FileName: "Introduction to Business.pdf", Content: "Break-even is where revenue meets costs. 51"}}}
	e.runner = New(e.db, e.plans, library, local, e.files).WithPages(web)
	if paid != nil {
		e.runner.WithProjects(web, paid)
	} else {
		e.runner.WithProjects(web, nil)
	}
	steps := ProjectSteps(soupIdea(), []ProjectSearch{{About: "закони за супа", Query: "закони"}, {About: "цени на супа", Query: "цени"}})
	proposed, err := e.plans.Propose(e.ctx, e.user, "s", KindProject, "бизнес план „Супа на колело“", steps)
	require.NoError(t, err)
	_, err = e.plans.Start(e.ctx, e.user, proposed.ID)
	require.NoError(t, err)
	return e, web
}

const (
	planFile  = "Супа на колело - бизнес план.md"
	pageNotes = "- Обектът се регистрира, преди да започне работа.\n- Таксата е 51 евро."
)

func TestAPlanOfABusinessIsOneFileWithTheSumsAndTheSources(t *testing.T) {
	local, paid := &planWriter{notes: pageNotes}, &planWriter{review: "НЯМА"}
	e, web := projectEnv(t, local, paid)
	e.walk(t)

	p := e.plan(t, "s")
	require.Equal(t, taskplan.PlanDone, p.Status)
	text := e.read(t, planFile)
	assert.True(t, strings.HasPrefix(text, "# Бизнес план: Супа на колело"))
	last := -1
	for _, title := range []string{"## 1. Накратко", "## 2. Клиенти", "## 3. Как ще работи", "## 4. Парите", "## 5. Рискове", "## 6. Първите 30 дни", "## Сметките", "## Още не е решено", "## Не намерих в интернет", "## Източници"} {
		at := strings.Index(text, title)
		assert.Greater(t, at, last, title)
		last = at
	}
	assert.Contains(t, text, "- За нула (нито печалба, нито загуба): 466 бройки на месец")
	assert.Contains(t, text, "- колко да остава на месец")
	assert.Contains(t, text, "1. Introduction to Business — книга от библиотеката\n2. Регистрация на обект в БАБХ — https://law.example/babh\n3. Данъци за малък бизнес — https://tax.example/dds\n")
	assert.Contains(t, text, "провери го.\n\n- цени на супа\n\n## Източници", "only the search that gave nothing")
	assert.Equal(t, []string{"закони", "цени"}, web.queries)
	assert.Equal(t, []string{"https://law.example/babh", "https://tax.example/dds"}, web.asked, "two pages of a search are enough")

	// The notes are the local model's, the sections and the look the paid one's.
	assert.Len(t, local.requests, 3)
	assert.Len(t, paid.requests, 7, "five sections, the look, the short one")
	pack := paid.requests[0].Messages[1].Content
	assert.Contains(t, pack, "искам да продавам супа с колело")
	assert.Contains(t, pack, "остават 3,65 € от всяка")
	assert.Contains(t, pack, "[2] Регистрация на обект в БАБХ (law.example)")
	assert.Contains(t, pack, "НЕ Е КАЗАНО")
	assert.Regexp(t, `(?m)^НЕ Е НАМЕРЕНО В ИНТЕРНЕТ .*\n- цени на супа\n\nИЗТОЧНИЦИ`, pack)
	assert.Contains(t, paid.requests[6].Messages[1].Content, "Напиши раздел 1: „Накратко“", "written last")
	assert.Contains(t, paid.requests[6].Messages[1].Content, "РАЗДЕЛ 6. Първите 30 дни")

	report := e.assistantMessages(t, "s")
	require.Len(t, report, 1)
	assert.Contains(t, report[0], "6 от 6 раздела")
	assert.Contains(t, report[0], "Файлът: "+planFile)
	assert.Contains(t, report[0], "Накратко:\nПродаваш топла супа")
	assert.Contains(t, report[0], "1 книга и 2 страници от интернет")
	assert.Contains(t, report[0], "от интернет: цени — търсенето в интернет не стана")
	assert.NotContains(t, report[0], "местният")
}

func TestANumberWithNoSourceIsAskedAboutAndThenLeftOut(t *testing.T) {
	bad := goodSection + " Таксата за регистрация е 87 €. Ще продаваш 20 порции на ден."
	paid := &planWriter{review: "НЯМА", sections: map[string][]string{
		"Клиенти": {bad, goodSection}, "Парите": {bad}, "Рискове": {"Имате 87 € за такси."}}}
	e, _ := projectEnv(t, &planWriter{notes: pageNotes}, paid)
	e.walk(t)

	assert.Equal(t, 3, paid.asked("Тези числа ги няма в дадените факти: 87."))
	assert.Equal(t, 1, paid.asked("Говори на „ти“"))
	text := e.read(t, planFile)
	assert.NotContains(t, text, "87")
	assert.Contains(t, text, "Ще продаваш 20 порции на ден.", "only the sentence with the number goes")
	assert.NotContains(t, text, "## 5. Рискове", "nothing was left of it")
	report := e.assistantMessages(t, "s")[0]
	assert.Contains(t, report, "5 от 6 раздела")
	assert.Contains(t, report, "Махнах 1 изречение с число, което го няма в данните.")
	assert.Contains(t, report, "раздел „Рискове, липси и противоречия“ — разделът не мина проверката на числата")
}

func TestWhatTheLookFindsIsWrittenAgain(t *testing.T) {
	early := goodSection + " Продавай още в понеделник."
	paid := &planWriter{review: "Раздел 6: продажбите са преди регистрацията.\n- 4: оборотът не е казан\n9: няма такъв",
		sections: map[string][]string{"Първите 30 дни": {early, goodSection + " Продавай след регистрацията."}}}
	e, _ := projectEnv(t, &planWriter{notes: pageNotes}, paid)
	e.walk(t)

	text := e.read(t, planFile)
	assert.Contains(t, text, "Продавай след регистрацията.")
	assert.NotContains(t, text, "Продавай още в понеделник.")
	assert.Equal(t, 2, paid.asked("При прегледа се видя"))
	assert.Equal(t, 1, paid.asked("При прегледа се видя:\n- продажбите са преди регистрацията."))
	assert.Contains(t, e.assistantMessages(t, "s")[0], "поправи „Парите“, „Първите 30 дни“")
}

func TestTheLocalModelWritesThePlanWhenThePaidOneDoesNot(t *testing.T) {
	local := &planWriter{notes: pageNotes, review: "НЯМА"}
	e, _ := projectEnv(t, local, &planWriter{err: errors.New("the daily limit is reached")})
	e.walk(t)
	assert.Contains(t, e.assistantMessages(t, "s")[0], "Платеният модел не отговори за 6 раздела, писа ги местният.")
}

func TestWithoutAPaidModelNothingIsSaidOfIt(t *testing.T) {
	e, _ := projectEnv(t, &planWriter{notes: pageNotes, review: "НЯМА"}, nil)
	assert.False(t, e.runner.PaidProjects())
	e.walk(t)
	report := e.assistantMessages(t, "s")[0]
	assert.Contains(t, report, "6 от 6 раздела")
	assert.NotContains(t, report, "Платеният")
}

func TestPagesThatDoNotOpenAreSaidInTheReport(t *testing.T) {
	e, web := projectEnv(t, &planWriter{notes: pageNotes}, &planWriter{review: "НЯМА"})
	web.pages = nil
	e.walk(t)
	report := e.assistantMessages(t, "s")[0]
	assert.Contains(t, report, "от интернет: закони — страниците от търсенето не се отвориха")
	assert.Contains(t, report, "1 книга и 0 страници от интернет")
	assert.Contains(t, report, "6 от 6 раздела", "the plan is written without them")
}

func TestAPlanGoesOnAfterARestartWithoutAnotherFile(t *testing.T) {
	e, _ := projectEnv(t, &planWriter{notes: pageNotes}, &planWriter{review: "НЯМА"})
	for range 5 { // the books, two searches and two sections
		require.True(t, e.runner.pass(e.ctx))
	}
	p := e.plan(t, "s")
	require.Equal(t, planFile, p.Steps[4].File)
	// The backend stopped in the middle of the next step: it is still "doing" in the plan.
	p.Steps[5].Status = taskplan.StepDoing
	ok, err := e.plans.SaveRun(e.ctx, e.user, p)
	require.NoError(t, err)
	require.True(t, ok)
	e.walk(t)

	files, err := e.files.List(e.user)
	require.NoError(t, err)
	require.Len(t, files, 1)
	text := e.read(t, planFile)
	assert.Equal(t, 1, strings.Count(text, "## 2. Клиенти"))
	assert.Contains(t, text, "## 6. Първите 30 дни")
}

func TestADeletedFileOfAPlanIsMadeAgain(t *testing.T) {
	e, _ := projectEnv(t, &planWriter{notes: pageNotes}, &planWriter{review: "НЯМА"})
	for range 4 {
		require.True(t, e.runner.pass(e.ctx))
	}
	require.NoError(t, e.files.Delete(e.user, planFile))
	e.walk(t)
	assert.Contains(t, e.read(t, planFile), "## 2. Клиенти")
}

func TestOnlyNumbersThatNeedASourceAreAskedForOne(t *testing.T) {
	known := numbersIn(joinThousands("12 000 € са парите, 5,50 € цената, чл. 26, 51 130 €"))
	for text, want := range map[string][]string{
		"Имаш 12000 € и цена 5.50 €.":                nil,
		"Имаш 12 000 € [7].":                         nil,
		"От 11:30 до 13:00, 3 пъти, 20 офиса, 2026.": nil,
		"Наемът е 300 € и 10 % комисиона.":           {"300", "10"},
		"Нужни са 877 порции.":                       {"877"},
		"По чл. 26 и чл. 12 се регистрираш.":         {"12"},
		"Остават 1,90 на порция.":                    {"1,90"},
		"Над 51 130 € има ДДС, над 100 000 € също.":  {"100000"},
	} {
		assert.ElementsMatch(t, want, unknownNumbers(text, known), text)
	}
}

func TestASentenceGoesAndTheLineStays(t *testing.T) {
	known := numbersIn("26 5,50")
	text, dropped := withoutUnknown("- Провери наема. Той е 300 €. По чл. 26 се регистрираш.\n- Таксата е 90 €.\n1. Ще струва 700 €.\n\nЦената е 5,50 € [1] [9].", known, 2)
	assert.Equal(t, "- Провери наема. По чл. 26 се регистрираш.\n\nЦената е 5,50 € [1].", text)
	assert.Equal(t, 3, dropped)
}

func TestTheTitleOfASectionIsWrittenByTheCode(t *testing.T) {
	assert.Equal(t, "Текст.\n### Ден 1\nОще.", plainSection("## 4. Парите\n\nТекст.\n## Ден 1\nОще.", "Парите"))
	assert.Equal(t, "Текст.", plainSection("**Раздел 4: „Парите“**\nТекст.", "Парите"))
	assert.Equal(t, "Парите стигат.", plainSection("Парите стигат.", "Парите"))
	assert.Equal(t, "Готвиш супа.\n\n**Парите.** Стигат.", plainSection("**Накратко.** Готвиш супа.\n\n**Парите.** Стигат.", "Накратко"))
	assert.Equal(t, "**Клиенти.** Офиси.", plainSection("**Клиенти.** Офиси.", "Клиенти и конкуренти"))
}

func TestTheSumsAreNoSource(t *testing.T) {
	assert.Equal(t, "Остават 1 700 €. Прагът е 51 130 € [1].", plainSection("Остават 1 700 € [сметки]. Прагът е 51 130 € [1][сметки].", "Парите"))
	assert.Equal(t, "Един готви. Таванът е 60.", plainSection("Един готви [Описанието]. Таванът е 60 [от сметките].", "Парите"))
	kept := "Около 20 офиса [предположение], виж [сайта](https://a.example) [2]."
	assert.Equal(t, kept, plainSection(kept, "Парите"))
}

func TestFaultsOfASection(t *testing.T) {
	long := strings.Repeat("дума ", 130)
	faults := strings.Join(sectionFaults("Можете да почнете, приdim. [4] "+long, nil, 2, 100), "\n")
	assert.Contains(t, faults, "Говори на „ти“")
	assert.Contains(t, faults, "съкрати го до 100")
	assert.Contains(t, faults, "Няма източник с номер 4.")
	assert.Contains(t, faults, "приdim")
	assert.Empty(t, sectionFaults(goodSection, numbersIn("5,50 466"), 2, 100))
}
