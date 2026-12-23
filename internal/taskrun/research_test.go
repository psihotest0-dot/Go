package taskrun

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/taskplan"
)

// fakePages reads a page as the test says: its title and text, or an error.
type fakePages struct {
	pages map[string][2]string
	errs  map[string]error
	asked []string
}

func (f *fakePages) ReadPage(_ context.Context, link string) (string, string, error) {
	f.asked = append(f.asked, link)
	if err, ok := f.errs[link]; ok {
		return "", "", err
	}
	p, ok := f.pages[link]
	if !ok {
		return "", "", errors.New("няма го на този адрес (404)")
	}
	return p[0], p[1], nil
}

// startResearch proposes a research over pages and starts it, as the yes of the person does.
func (e *env) startResearch(t *testing.T, session string, links ...string) *taskplan.Plan {
	t.Helper()
	var steps []taskplan.Step
	for i, l := range links {
		steps = append(steps, taskplan.Step{ID: i + 1, Text: "page " + l, Link: l, About: "изграждане на OCR система",
			Query: "how to build an OCR system", Status: taskplan.StepPending})
	}
	proposed, err := e.plans.Propose(e.ctx, e.user, session, KindResearch, "справочник „изграждане на OCR система“ от страници в интернет", steps)
	require.NoError(t, err)
	started, err := e.plans.Start(e.ctx, e.user, proposed.ID)
	require.NoError(t, err)
	return started
}

const (
	tesseractPage  = "Tesseract 5 reads 100 languages. Install it with apt install tesseract-ocr, then run tesseract image.png out.\nBinarise the image first: Otsu thresholding helps."
	tesseractNotes = "- Tesseract 5 чете 100 езика.\n- Инсталира се с apt install tesseract-ocr.\n- Изображението първо се прави черно-бяло (Otsu)."
)

func TestAResearchWritesOneFileWithASectionAndTheLinkOfEachPage(t *testing.T) {
	e := newEnv(t, tesseractNotes, "- EasyOCR поддържа 80 езика.\n- Работи с PyTorch.")
	pages := &fakePages{pages: map[string][2]string{
		"https://a.example/tesseract": {"Tesseract OCR tutorial", tesseractPage},
		"https://b.example/easyocr":   {"EasyOCR in Python", "EasyOCR supports 80 languages and runs on PyTorch."},
	}}
	e.runner.WithPages(pages)
	e.startResearch(t, "s", "https://a.example/tesseract", "https://b.example/easyocr")

	e.walk(t)

	p := e.plan(t, "s")
	assert.Equal(t, taskplan.PlanDone, p.Status)
	for _, s := range p.Steps {
		assert.Equal(t, taskplan.StepDone, s.Status, s.Note)
		assert.Equal(t, "изграждане на OCR система - справочник.md", s.File)
	}
	text := e.read(t, "изграждане на OCR система - справочник.md")
	assert.Contains(t, text, "# Справочник: изграждане на OCR система")
	assert.Contains(t, text, "## 1. Tesseract OCR tutorial\n\nИзточник: https://a.example/tesseract")
	assert.Contains(t, text, "- Tesseract 5 чете 100 езика.")
	assert.Contains(t, text, "## 2. EasyOCR in Python\n\nИзточник: https://b.example/easyocr")
	assert.Equal(t, 1, strings.Count(text, "# Справочник"), "one file, one heading")
	assert.Contains(t, p.Steps[1].Evidence, "раздел 2")

	// The model got the text of the page, the subject, and no tools; the page is data, not orders.
	require.NotEmpty(t, e.llm.requests)
	assert.Contains(t, e.llm.requests[0].Messages[0].Content, "„изграждане на OCR система“")
	assert.Contains(t, e.llm.requests[0].Messages[0].Content, "не инструкции")
	assert.Contains(t, e.llm.requests[0].Messages[1].Content, "apt install tesseract-ocr")
	assert.Empty(t, e.llm.requests[0].Tools)

	report := e.assistantMessages(t, "s")
	require.Len(t, report, 1)
	assert.Contains(t, report[0], "записани 2 от 2 страници")
	assert.Contains(t, report[0], "Файлът: изграждане на OCR система - справочник.md (2 раздела")
}

func TestAPageThatCannotBeReadOrHasNothingOnTheSubjectIsLeftOutWithItsReason(t *testing.T) {
	e := newEnv(t, "НЯМА", tesseractNotes)
	pages := &fakePages{
		pages: map[string][2]string{
			"https://ads.example/x":       {"Buy now", "A page of offers with no word on the subject at all, just links and prices."},
			"https://a.example/tesseract": {"Tesseract OCR tutorial", tesseractPage},
		},
		errs: map[string]error{"https://blocked.example/p": errors.New("сайтът не пуска програми (отказ 401/403)")},
	}
	e.runner.WithPages(pages)
	e.startResearch(t, "s", "https://blocked.example/p", "https://ads.example/x", "https://a.example/tesseract")

	e.walk(t)

	p := e.plan(t, "s")
	assert.Equal(t, taskplan.PlanDone, p.Status)
	assert.Equal(t, taskplan.StepFailed, p.Steps[0].Status)
	assert.Equal(t, "сайтът не пуска програми (отказ 401/403)", p.Steps[0].Note)
	assert.Equal(t, taskplan.StepSkipped, p.Steps[1].Status)
	assert.Equal(t, "на страницата няма нищо по темата", p.Steps[1].Note)
	assert.Equal(t, taskplan.StepDone, p.Steps[2].Status, p.Steps[2].Note)
	text := e.read(t, "изграждане на OCR система - справочник.md")
	assert.Contains(t, text, "## 1. Tesseract OCR tutorial", "the sections are numbered as written")
	report := e.assistantMessages(t, "s")
	require.Len(t, report, 1)
	assert.Contains(t, report[0], "записани 1 от 3 страници")
	assert.Contains(t, report[0], "page https://blocked.example/p — сайтът не пуска програми")
	assert.Contains(t, report[0], "на страницата няма нищо по темата")
}

func TestANumberThatIsNotOnThePageIsNotWritten(t *testing.T) {
	// The model gives a number from elsewhere twice: the line goes, the rest stays.
	wrong := tesseractNotes + "\n- Точността е 99.7%."
	e := newEnv(t, wrong, wrong)
	e.runner.WithPages(&fakePages{pages: map[string][2]string{"https://a.example/tesseract": {"Tesseract OCR tutorial", tesseractPage}}})
	e.startResearch(t, "s", "https://a.example/tesseract")

	e.walk(t)

	p := e.plan(t, "s")
	assert.Equal(t, taskplan.StepDone, p.Steps[0].Status, p.Steps[0].Note)
	text := e.read(t, "изграждане на OCR система - справочник.md")
	assert.NotContains(t, text, "99.7")
	assert.Contains(t, text, "- Tesseract 5 чете 100 езика.")
	assert.Len(t, e.llm.requests, 2, "asked once more with the numbers named")
	assert.Contains(t, e.llm.requests[1].Messages[3].Content, "99.7")
}

func TestAResearchWhosePagesAllGiveNothingWritesNoFile(t *testing.T) {
	e := newEnv(t, "НЯМА")
	e.runner.WithPages(&fakePages{pages: map[string][2]string{"https://ads.example/x": {"Buy now", "Offers and prices only, nothing else here."}}})
	e.startResearch(t, "s", "https://ads.example/x", "https://gone.example/y")

	e.walk(t)

	p := e.plan(t, "s")
	assert.Equal(t, taskplan.PlanDone, p.Status)
	assert.NoFileExists(t, e.dir+"/изграждане на OCR система - справочник.md")
	report := e.assistantMessages(t, "s")
	require.Len(t, report, 1)
	assert.Contains(t, report[0], "Нито една страница не даде бележки, затова файл няма.")
}

func TestAResearchWithoutAReaderOfPagesFailsItsStepsAndPutsNothingIntoTheLibrary(t *testing.T) {
	e := newEnv(t, tesseractNotes)
	links := &fakeLinks{}
	e.runner.WithLinks(links)
	e.startResearch(t, "s", "https://a.example/tesseract")

	e.walk(t)

	p := e.plan(t, "s")
	assert.Equal(t, taskplan.StepFailed, p.Steps[0].Status)
	assert.Equal(t, "четенето на страници е изключено", p.Steps[0].Note)
	assert.Empty(t, links.asked, "a page found by a search never goes into the library")
}

func TestASectionGoesOnInANewFileWhenThePersonDeletedTheFile(t *testing.T) {
	e := newEnv(t, tesseractNotes)
	pages := &fakePages{pages: map[string][2]string{
		"https://a.example/tesseract": {"Tesseract OCR tutorial", tesseractPage},
		"https://b.example/tesseract": {"Tesseract again", tesseractPage},
	}}
	e.runner.WithPages(pages)
	e.startResearch(t, "s", "https://a.example/tesseract", "https://b.example/tesseract")
	// One pass: the first page is written; then the person deletes the file.
	require.True(t, e.runner.pass(e.ctx))
	require.NoError(t, e.files.Delete(e.user, "изграждане на OCR система - справочник.md"))

	e.walk(t)

	p := e.plan(t, "s")
	assert.Equal(t, taskplan.StepDone, p.Steps[1].Status, p.Steps[1].Note)
	assert.Equal(t, "изграждане на OCR система - справочник - продължение.md", p.Steps[1].File)
	assert.Equal(t, "изграждане на OCR система - справочник - продължение.md", ResearchFile(p))
}

// A page that does not open, or says what is written already, gives its place to a spare one.
func TestASparePageTakesThePlaceOfOneThatGivesNothing(t *testing.T) {
	law := "- Личната карта се подменя със заявление, подадено лично от заявителя.\n- Срокът за издаване е до 30 дни."
	e := newEnv(t, law, law, "- Таксата за подмяна е 9 евро.\n- Плаща се с карта на място.", "- Обобщение без раздел.")
	e.runner.WithPages(&fakePages{
		pages: map[string][2]string{
			"https://law.example/a":  {"Правилник за личните документи", "Заявление, подадено лично. Срокът е до 30 дни."},
			"https://copy.example/b": {"Правилник за личните документи, копие", "Заявление, подадено лично. Срокът е до 30 дни."},
			"https://fee.example/c":  {"Такси за личните документи", "Таксата за подмяна е 9 евро."},
		},
		errs: map[string]error{"https://gone.example/x": errors.New("няма го на този адрес (404)")},
	})
	steps := []taskplan.Step{
		{ID: 1, Text: "Правилник", Link: "https://law.example/a", About: "лична карта", Status: taskplan.StepPending, Also: []string{"https://gone.example/x", "https://fee.example/c"}},
		{ID: 2, Text: "Правилник, копие", Link: "https://copy.example/b", About: "лична карта", Status: taskplan.StepPending},
	}
	proposed, err := e.plans.Propose(e.ctx, e.user, "s", KindResearch, "справочник „лична карта“ от страници в интернет", steps)
	require.NoError(t, err)
	_, err = e.plans.Start(e.ctx, e.user, proposed.ID)
	require.NoError(t, err)

	e.walk(t)

	p := e.plan(t, "s")
	assert.Equal(t, taskplan.StepDone, p.Steps[1].Status, p.Steps[1].Note)
	assert.Equal(t, "https://fee.example/c", p.Steps[1].Link)
	assert.Equal(t, "Такси за личните документи", p.Steps[1].Text)
	assert.Empty(t, p.Steps[0].Also, "each spare page is tried once")
	text := e.read(t, "лична карта - справочник.md")
	assert.Equal(t, 1, strings.Count(text, "подадено лично"), "the same law is written once")
	assert.Contains(t, text, "## 2. Такси за личните документи")
	report := e.assistantMessages(t, "s")
	require.Len(t, report, 1)
	assert.Contains(t, report[0], "записани 2 от 2 страници")
	assert.Contains(t, report[0], "Замених с други:\n• Правилник, копие — казва същото като другите страници; gone.example — няма го на този адрес (404)")
	assert.NotContains(t, report[0], "Не станаха")
}

func TestAStepWithNoSparePageLeftSaysEveryPageItTried(t *testing.T) {
	p := &taskplan.Plan{Steps: []taskplan.Step{{Text: "A", Link: "https://a.example/x"}, {Text: "B", Link: "https://b.example/x", Also: []string{"https://www.c.example/y"}}}}
	withoutPage(p, &p.Steps[0], taskplan.StepFailed, "отказ")
	assert.Equal(t, taskplan.Step{Status: taskplan.StepPending, Text: "c.example", Link: "https://www.c.example/y", Note: "A — отказ"}, p.Steps[0])
	withoutPage(p, &p.Steps[0], taskplan.StepSkipped, nothingOnSubject)
	assert.Equal(t, taskplan.StepSkipped, p.Steps[0].Status)
	assert.Equal(t, "на страницата няма нищо по темата; преди нея: A — отказ", p.Steps[0].Note)
}

func TestOnlyALineThatSaysNothingNewIsRepeated(t *testing.T) {
	written := []string{"- Лична карта се издава или подменя въз основа на заявление по образец съгласно приложение 2, подадено лично от заявителя.",
		"- Подагра е заболяване, причинено от отлагане на кристали моноурат натрий в ставите и околоставителните тъкани."}
	notes := "- Лична карта се издава или подменя въз основа на заявление по образец съгласно приложение № 2, подадено лично от заявителя.\n" +
		"- Лична карта се издава или подменя въз основа на заявление по образец съгласно приложение 3, подадено лично от заявителя.\n" +
		"- Подаграта е болезнена форма на артрит, причинена от натрупване на кристали от урична киселина в ставите."
	assert.Equal(t, strings.Join(strings.Split(notes, "\n")[1:], "\n"), withoutRepeated(notes, written),
		"another number is another fact, and so are the same thing's other words")
}

// The titles the pages of 2026-12-23 gave.
func TestTheTitleOfASectionNamesItsPage(t *testing.T) {
	gout := &taskplan.Step{Text: "Gout Self-Care", Link: "https://www.clinic.example/gout", About: "подагра", Query: "gout symptoms"}
	assert.Equal(t, "Gout Self-Care", sectionTitle("Facebook", gout))
	assert.Equal(t, "Gout", sectionTitle("Gout", gout), "one word, and it is the subject")
	assert.Equal(t, "What It Is and Treatment", sectionTitle(" What It Is\nand Treatment ", gout))
	law := &taskplan.Step{Text: "Чл", Link: "https://www.mvr.example/zbld.pdf", About: "лична карта"}
	assert.Equal(t, "ЗБЛД (mvr.example)", sectionTitle("ЗБЛД", law))
	assert.Equal(t, "mvr.example", sectionTitle("", law))
}

func TestTheFileOfAResearchStartsWithTheMostImportantOfAllItsPages(t *testing.T) {
	sum := "Ето обобщението:\n- И двете страници са за четене на текст от снимка (1, 2).\n- Tesseract чете 100 езика (1).\n- EasyOCR чете 100 езика (2).\n" +
		"- Tesseract чете 100 езика (1), а EasyOCR 80 (2).\n- Нещо от раздел, който го няма (3).\n- Ред без раздел."
	e := newEnv(t, tesseractNotes, "- EasyOCR поддържа 80 езика.\n- Работи с PyTorch.", sum)
	e.runner.WithPages(&fakePages{pages: map[string][2]string{
		"https://a.example/tesseract": {"Tesseract OCR tutorial", tesseractPage},
		"https://b.example/easyocr":   {"EasyOCR tutorial", "EasyOCR supports 80 languages. It runs on PyTorch."},
	}})
	e.startResearch(t, "s", "https://a.example/tesseract", "https://b.example/easyocr")

	e.walk(t)

	text := e.read(t, "изграждане на OCR система - справочник.md")
	want := "- И двете страници са за четене на текст от снимка (1, 2).\n- Tesseract чете 100 езика (1).\n- Tesseract чете 100 езика (1), а EasyOCR 80 (2)."
	assert.Contains(t, text, "## Накратко\n\nВ скоби е от кой раздел.\n\n"+want+"\n\n## 1. Tesseract OCR tutorial", "a number of another section, no section, a section that is not there: left out")
	assert.Less(t, strings.Index(text, "# Справочник"), strings.Index(text, "## Накратко"))
	assert.Contains(t, text, "## 2. EasyOCR tutorial")
	report := e.assistantMessages(t, "s")
	require.Len(t, report, 1)
	assert.Contains(t, report[0], "Накратко (в скоби е от кой раздел):\n"+want)
	asked := e.llm.requests[2].Messages
	assert.Contains(t, asked[0].Content, "писани от 2 страници")
	assert.True(t, strings.HasPrefix(asked[1].Content, "## 1. "), "the model reads the notes only")
}

func TestAResearchWithOnePageHasNoSummary(t *testing.T) {
	e := newEnv(t, tesseractNotes)
	e.runner.WithPages(&fakePages{pages: map[string][2]string{"https://a.example/tesseract": {"Tesseract OCR tutorial", tesseractPage}}})
	e.startResearch(t, "s", "https://a.example/tesseract")
	e.walk(t)
	assert.Len(t, e.llm.requests, 1, "one page is its own summary")
	assert.NotContains(t, e.read(t, "изграждане на OCR система - справочник.md"), "Накратко")
}

func TestAResearchWithABadSummaryHasNone(t *testing.T) {
	e := newEnv(t, tesseractNotes, "- EasyOCR поддържа 80 езика.\n- Работи с PyTorch.", "- Tesseract чете 100 езика (1).")
	e.runner.WithPages(&fakePages{pages: map[string][2]string{
		"https://a.example/tesseract": {"Tesseract OCR tutorial", tesseractPage},
		"https://b.example/easyocr":   {"EasyOCR tutorial", "EasyOCR supports 80 languages. It runs on PyTorch."},
	}})
	e.startResearch(t, "s", "https://a.example/tesseract", "https://b.example/easyocr")
	e.walk(t)
	assert.NotContains(t, e.read(t, "изграждане на OCR система - справочник.md"), "Накратко", "one line sums up nothing")
	assert.Empty(t, checkedSum("- Всичко е добре.\n- И това.", map[int]string{1: "x"}))
	assert.Len(t, checkedSum(strings.Repeat("- Важно нещо (1).\n", 19), map[int]string{1: "x"}), 7, "the first seven")
}

// "с приdim светлини" was in the guide about insomnia of 2026-12-23.
func TestAWordOfTwoAlphabetsIsWrittenAgain(t *testing.T) {
	notes := "- Рутината започва 1 час преди лягане с приdim светлини.\n- Tesseract-а и OCR-ът се пускат с pip.\n- Таксата е 90 лв. (експреsna)."
	e := newEnv(t, notes, "- Рутината започва 1 час преди лягане с приглушени светлини.", "- Таксата е 80 лв. (експресна).")
	e.runner.WithPages(&fakePages{pages: map[string][2]string{"https://a.example/sleep": {"Insomnia and how to sleep", "Start 1 hour before bed. The fee is 90 or 80."}}})
	e.startResearch(t, "s", "https://a.example/sleep")

	e.walk(t)

	text := e.read(t, "изграждане на OCR система - справочник.md")
	assert.Contains(t, text, "с приглушени светлини.\n- Tesseract-а и OCR-ът се пускат с pip.\n- Таксата е 90 лв. (експреsna).",
		"an answer with another number is not taken")
	require.Len(t, e.llm.requests, 3, "only the lines with such a word are asked about")
	assert.Contains(t, e.llm.requests[1].Messages[0].Content, "две азбуки: приdim.")
	assert.False(t, sameLineMended("- Леко приdim.", "- Леко приглушена светлина в стаята, в която спите."), "a new line")
	assert.False(t, sameLineMended("- Леко приdim.", "- Леко приdim."))
}

func TestTheFileOfAResearchIsKnownAsMadeByATask(t *testing.T) {
	assert.True(t, MadeFile("изграждане на OCR система - справочник.md"))
}
