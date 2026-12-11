package agent

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/jobs"
)

func TestAsksForDistillation(t *testing.T) {
	for _, m := range []string{
		"до къде стигна дистилацията на файловете",
		"докъде стигна дистилацията?",
		"Готова ли е дистилацията на книгите?",
		"как върви дистилацията",
		"какво става с дистилацията на последната книга?",
		"колко файла чакат дистилация?",
		"колко остава до края на дистилацията",
		"дистилирани ли са всички файлове?",
		"дистилира ли се Handbook of Gardening?",
		"коя книга се дистилира в момента?",
		"приключи ли дистилирането",
		"има ли напредък с дистилацията?",
		"докъде стигна дистилацията на „Химия за напреднали“",
		"how far is the distillation of the files?",
		"is the distillation done?",
		// The owner's own words of 2026-11-30, which the model answered (P119.0).
		"Здравей , приключи ли дестилацията на файловете",
		"Чудех се дали можеш да провериш дали файловете са обработени ,за тази дестилация ставаше въпрос",
		"как върви дестилацията",
		"дестилирани ли са всички файлове?",
	} {
		assert.True(t, asksForDistillation(m, nil), m)
	}
	for _, m := range []string{
		"",
		"какво е дистилация?",
		"какво означава дистилацията на файловете",
		"обясни ми как върви дистилацията",
		"защо чака дистилацията?",
		"как се прави дистилация на спирт, готов ли е за 2 часа",
		"спри дистилацията, готово ли е?",
		"пусни дистилацията на чакащите файлове",
		"готова ли е ракията след втората дистилация?",
		"колко чака водата при дистилация",
		"запиши във файл докъде стигна дистилацията",
		"докъде стигна с книгите?",
		"успя ли?",
		"харесва ми дистилацията",
		"дистилацията " + strings.Repeat("на файловете ", 14) + "готова ли е?",
		"what is distillation and is it done",
		"какво е дестилация и докъде стига?",
		"обработи дестилацията на новите файлове",
		"готова ли е ракията след дестилацията?",
	} {
		assert.False(t, asksForDistillation(m, nil), m)
	}

	after := answerThen(distillationIntro+" (22:30): готови са 3 от 5 файла.", "")
	for _, m := range []string{"а сега?", "Сега докъде е?", "докъде стигна", "до къде е сега?", "готова ли е?", "готови ли са вече", "свърши ли?", "колко остава?", "колко още остава"} {
		assert.True(t, asksForDistillation(m, after), m)
		assert.False(t, asksForDistillation(m, nil), m+" (without the answer before it)")
	}
	for _, m := range []string{"успя ли да запишеш файла?", "а какво е това", "благодаря", "сега ми кажи за Сенека", "докъде стигна с плана за файловете"} {
		assert.False(t, asksForDistillation(m, after), m)
	}
	assert.False(t, asksForDistillation("а сега?", answerThen("Записах файла.", "")))
}

var distillNow = time.Date(2026, 12, 3, 22, 30, 0, 0, time.Local)

func at(hour, minute int) time.Time { return time.Date(2026, 12, 3, hour, minute, 0, 0, time.Local) }

// doneBook is a finished file.
func doneBook(name string, done, parts int, last time.Time) jobs.DistillationFile {
	return jobs.DistillationFile{ID: uuid.New(), Name: name, Status: "completed", Added: last, Parts: parts, Done: done, Complete: true, LastSummary: last}
}

func TestDistillationTextWhileItWorks(t *testing.T) {
	files := []jobs.DistillationFile{
		{Name: "Нова.pdf", Status: "processing"},
		{Name: "Качена.pdf", Status: "pending"},
		{Name: "Счупена.pdf", Status: "failed"},
		{Name: "Втора.pdf", Status: "completed", Parts: 200, Job: "available", JobID: 12},
		{Name: "Първа.pdf", Status: "completed", Parts: 100, Done: 40, Job: "retryable", JobID: 11},
		{Name: "В работа.pdf", Status: "completed", Parts: 529, Done: 312, Job: "running", JobID: 10, JobStarted: at(21, 40), LastSummary: at(22, 29), Recent: 100},
		{Name: "Изоставена.pdf", Status: "completed", Parts: 50, Done: 10},
		doneBook("Днешна.pdf", 535, 535, at(17, 17)),
		doneBook("С дупка.pdf", 796, 906, at(2, 0).AddDate(0, 0, -1)),
		doneBook("Стара.pdf", 100, 100, at(12, 0).AddDate(0, 0, -20)),
		doneBook("Почти цяла.pdf", 315, 316, at(12, 0).AddDate(0, 0, -20)),
		{Name: "Къса.md", Status: "completed", Parts: 1, Complete: true, Added: at(10, 0)},
	}
	text := distillationText(files, distillNow)
	assert.Equal(t, strings.Join([]string{
		"Дистилацията на файловете (22:30): готови са 5 от 12 файла.",
		"",
		"▶ Сега: „В работа.pdf“ — 312 от 529 части (58 %), последната в 22:29",
		"",
		"⏳ Чакат ред: 2",
		"• „Първа.pdf“ — 40 от 100 части, ще се опита пак",
		"• „Втора.pdf“ — 200 части",
		"",
		"✂ Още се режат (дистилират се след това): 2",
		"• „Нова.pdf“",
		"• „Качена.pdf“",
		"",
		"⚠ Недовършени: 1 (сървърът ги поема при следващото си пускане)",
		"• „Изоставена.pdf“ — 10 от 50 части",
		"",
		"✖ Файлът не можа да се обработи: 1",
		"• „Счупена.pdf“",
		"",
		"✅ Готови през последното денонощие: 2",
		"• „Днешна.pdf“ — готова, 535 от 535 части, в 17:17",
		"• „Къса.md“ — готова; текстът е толкова къс, че не се дистилира",
		"",
		"◐ Готови, но с пропуснати части: 1",
		"• „С дупка.pdf“ — готова, 796 от 906 части, в 02.12 02:00 (без резюме: 110)",
		"",
		"Остават общо 477 части; при сегашната скорост (6,7 в минута) — около 1 ч 12 мин.",
	}, "\n"), text)
}

func TestDistillationTextWhenNothingWorks(t *testing.T) {
	text := distillationText([]jobs.DistillationFile{
		doneBook("Днешна.pdf", 535, 535, at(17, 17)), doneBook("Стара.pdf", 100, 100, at(12, 0).AddDate(0, 0, -20)),
	}, distillNow)
	assert.Equal(t, "Дистилацията на файловете (22:30): нищо не се работи и нищо не чака. Готови са 2 от 2 файла.\n\n"+
		"✅ Готови през последното денонощие: 1\n• „Днешна.pdf“ — готова, 535 от 535 части, в 17:17", text)

	assert.Equal(t, "Дистилацията на файловете: в библиотеката няма файлове.", distillationText(nil, distillNow))

	var many []jobs.DistillationFile
	for range distillationListed + 3 {
		many = append(many, doneBook("Книга.pdf", 10, 10, at(12, 0)))
	}
	text = distillationText(many, distillNow)
	assert.Contains(t, text, "денонощие: 11\n")
	assert.Equal(t, distillationListed, strings.Count(text, "Книга.pdf"))
	assert.True(t, strings.HasSuffix(text, "• и още 3"), text)
}

func TestDistillationETA(t *testing.T) {
	running := func(done, recent int, started time.Time) jobs.DistillationFile {
		return jobs.DistillationFile{Name: "А", Status: "completed", Parts: 300, Done: done, Job: "running", JobStarted: started, LastSummary: at(22, 29), Recent: recent}
	}
	waiting := jobs.DistillationFile{Name: "Б", Status: "completed", Parts: 100, Job: "available"}
	eta := func(files ...jobs.DistillationFile) string {
		return distillationETA(groupDistillation(files), distillNow)
	}

	assert.Equal(t, "\nОстават общо 150 части; при сегашната скорост (10,0 в минута) — около 15 мин.", eta(running(150, 150, at(20, 0))))
	assert.Equal(t, "\nОстават общо 250 части; при сегашната скорост (10,0 в минута) — около 25 мин.", eta(running(150, 150, at(20, 0)), waiting))
	assert.Equal(t, "\nОстават общо 250 части; при сегашната скорост (10,0 в минута) — около 25 мин.",
		eta(running(50, 50, at(22, 25))), "since the work began, not over a quarter of an hour")
	before := doneBook("В", 100, 100, at(22, 24))
	before.Recent = 100
	assert.Equal(t, "\nОстават общо 250 части; при сегашната скорост (10,0 в минута) — около 25 мин.",
		eta(running(50, 50, at(22, 25)), before), "the book before it worked in the window too")
	assert.Equal(t, "\nОстават общо 300 части.", eta(running(0, distillationMinRecent-1, at(22, 25))), "too little to tell a speed from")
	firstMinute := running(7, 7, distillNow.Add(-30*time.Second))
	assert.Equal(t, "\nОстават общо 293 части; при сегашната скорост (14,0 в минута) — около 21 мин.", eta(firstMinute),
		"in the first minute the speed is since the start, not over a minute")
	assert.Equal(t, "\nОстават общо 100 части.", eta(waiting), "nothing works")
	stopped := waiting
	stopped.Recent = 60
	assert.NotContains(t, eta(stopped), "скорост", "a job that went back to the queue: nothing works now")
	assert.Equal(t, "", eta(doneBook("В", 796, 906, at(17, 17))), "the gap of a finished file is not work left")

	assert.Equal(t, "1 мин", lengthInWords(0))
	assert.Equal(t, "59 мин", lengthInWords(59))
	assert.Equal(t, "2 ч", lengthInWords(120))
	assert.Equal(t, "2 ч 10 мин", lengthInWords(130))
}

func TestDistillationFileText(t *testing.T) {
	quiet := jobs.DistillationFile{Name: "А.pdf", Status: "completed", Parts: 10, Done: 4, Job: "running", JobID: 5, JobStarted: at(21, 0), LastSummary: at(22, 0)}
	assert.Equal(t, "„А.pdf“ — 4 от 10 части (40 %), последната в 22:00; от 30 минути няма нова", distillationFileText(quiet, nil, distillNow))
	fresh := jobs.DistillationFile{Name: "А.pdf", Status: "completed", Parts: 10, Job: "running", JobStarted: at(22, 29)}
	assert.Equal(t, "„А.pdf“ — 0 от 10 части (0 %)", distillationFileText(fresh, nil, distillNow), "no summary yet")
	resumed := jobs.DistillationFile{Name: "А.pdf", Status: "completed", Parts: 10, Done: 4, Job: "running", JobStarted: at(22, 29), LastSummary: at(12, 0)}
	assert.Equal(t, "„А.pdf“ — 4 от 10 части (40 %)", distillationFileText(resumed, nil, distillNow), "the last summary is of an earlier run")

	waiting := jobs.DistillationFile{Name: "Б.pdf", Status: "completed", Parts: 20, Job: "available", JobID: 9}
	all := []jobs.DistillationFile{quiet, waiting, {Name: "В.pdf", Job: "available", JobID: 7}, {Name: "Г.pdf", Job: "available", JobID: 11}, doneBook("Д", 1, 1, at(1, 0))}
	assert.Equal(t, "„Б.pdf“ — чака ред, пред нея: 2; 20 части", distillationFileText(waiting, all, distillNow))
	assert.Equal(t, "„Б.pdf“ — чака ред; 20 части", distillationFileText(waiting, []jobs.DistillationFile{waiting}, distillNow),
		"nothing of the person's before it: no \"пред нея: 0\"")

	assert.Equal(t, "„А“ — недовършена, 10 от 50 части; сървърът я поема при следващото си пускане",
		distillationFileText(jobs.DistillationFile{Name: "А", Status: "completed", Parts: 50, Done: 10}, nil, distillNow))
	assert.Contains(t, distillationFileText(jobs.DistillationFile{Name: "А", Status: "processing"}, nil, distillNow), "още се реже на откъси")
	assert.Contains(t, distillationFileText(jobs.DistillationFile{Name: "А", Status: "failed"}, nil, distillNow), "не можа да се обработи")
}

func TestNamedInDistillation(t *testing.T) {
	garden, bees, wood := doneBook("handbook-gardening_-_WEB.pdf", 1, 1, at(1, 0)), doneBook("handbook-beekeeping-3e.pdf", 1, 1, at(1, 0)), doneBook("handbook-carpentry-3e.pdf", 1, 1, at(1, 0))
	cutting := jobs.DistillationFile{ID: uuid.New(), Name: "Нова книга за ИИ.pdf", Status: "processing"}
	files := []jobs.DistillationFile{garden, bees, wood, cutting}
	named := func(message string) (out []string) {
		for _, f := range namedInDistillation(files, message) {
			out = append(out, f.Name)
		}
		return out
	}
	assert.Equal(t, []string{garden.Name}, named("докъде стигна дистилацията на Handbook of Gardening?"))
	assert.Equal(t, []string{garden.Name}, named("дистилира ли се книгата handbook gardening"))
	assert.Equal(t, []string{bees.Name, wood.Name}, named("готова ли е дистилацията на handbook 3e"))
	assert.Equal(t, []string{garden.Name}, named("дистилацията на handbook gardening готова ли е вече?"))
	assert.Equal(t, []string{cutting.Name}, named("докъде стигна дистилацията на „Нова книга за ИИ“"), "a file that is still cut too")
	for _, m := range []string{"докъде стигна дистилацията на файловете?", "дистилирани ли са всички книги вече", "готова ли е дистилацията на последната книга",
		"как върви дистилацията", "handbook gardening готова ли е", "дистилацията на Сенека готова ли е"} {
		assert.Empty(t, named(m), m)
	}
	assert.Len(t, named("готова ли е дистилацията на handbook"), 3)
	for range distillationListed - 2 {
		files = append(files, doneBook("handbook of something.pdf", 1, 1, at(1, 0)))
	}
	assert.Empty(t, named("готова ли е дистилацията на handbook"), "too many to tell apart")
}

// The turn itself: the code answers, about all the files or about the one named, before the answer
// to how far other work is; a failure is said, and without the reader the model answers.
func TestTheTurnAnswersHowFarTheDistillationIs(t *testing.T) {
	e := newAttachmentEnv(t)
	e.book(t, "Handbook of Gardening.pdf", 1)
	garden := e.fileIDOf(t, "Handbook of Gardening.pdf")
	var since time.Time
	var fail error
	read := func(_ context.Context, userID uuid.UUID, recentSince time.Time) ([]jobs.DistillationFile, error) {
		assert.Equal(t, e.userID, userID)
		since = recentSince
		other := doneBook("Друга.pdf", 10, 10, time.Now())
		return []jobs.DistillationFile{
			{ID: garden, Name: "Handbook of Gardening.pdf", Status: "completed", Parts: 529, Done: 312, Job: "running", JobStarted: time.Now(), LastSummary: time.Now()}, other,
		}, fail
	}
	o := orchestratorWith(t, e, answeringModel()).WithStatusAnswer().WithDistillationStatus(read)
	n := 0
	ask := func(message, mode string, before ...[2]string) string {
		n++
		session := "d" + string(rune('a'+n))
		storeTurnMessages(t, e, session, append(before, [2]string{"user", message})...)
		prep, err := o.prepareTurn(context.Background(), e.userID, ChatRequest{SessionID: session, Content: message, Mode: mode}, false)
		require.NoError(t, err)
		return prep.turn.statusAnswerText()
	}

	all := ask("до къде стигна дистилацията на файловете", "",
		[2]string{"user", "запиши бележките във файл бележки.md"}, [2]string{"assistant", "Записах бележките във файла бележки.md."})
	assert.True(t, strings.HasPrefix(all, distillationIntro+" ("), all)
	assert.Contains(t, all, "▶ Сега: „Handbook of Gardening.pdf“ — 312 от 529 части")
	assert.Contains(t, all, "„Друга.pdf“")
	assert.WithinDuration(t, time.Now().Add(-distillationRecent), since, time.Minute)

	one := ask("докъде стигна дистилацията на Handbook of Gardening?", "")
	assert.True(t, strings.HasPrefix(one, distillationIntro+" ("), one)
	assert.Contains(t, one, "\n• „Handbook of Gardening.pdf“ — 312 от 529 части")
	assert.NotContains(t, one, "Друга.pdf")

	assert.Contains(t, ask("а сега?", "", [2]string{"user", "докъде стигна дистилацията"}, [2]string{"assistant", all}), "▶ Сега")
	assert.Equal(t, "", ask("какво е дистилация?", ""))

	// P118, 2026-12-05 16:34: "Уведоми ме когато приключат" after the answer is told what the code
	// does on its own; with no Telegram, where to ask instead.
	notify := ask("Уведоми ме когато приключат", "", [2]string{"user", "докъде стигна дистилацията"}, [2]string{"assistant", all})
	assert.Contains(t, notify, "Известието за края на дистилацията идва само в Telegram, а към теб няма свързан Telegram.")
	_, err := e.db.SqlDB.Exec(`INSERT INTO telegram_users (telegram_chat_id, user_id) VALUES ($1, $2)`, 7118000000+time.Now().UnixNano()%100000, e.userID)
	require.NoError(t, err)
	notify = ask("пиши ми щом свърши дистилацията", "")
	assert.Contains(t, notify, "ти идва известие в Telegram")
	assert.Equal(t, "", ask("уведоми ме когато приключиш с превода", "", [2]string{"user", "докъде стигна"}, [2]string{"assistant", "Готово."}),
		"not after another answer")
	assert.Equal(t, "", ask("кажи ми когато дистилацията на ракия е готова", ""), "the distillation of something else")
	assert.Equal(t, "", ask("до къде стигна дистилацията на файловете", ModeBooks), "in a mode the person asked for the road")

	fail = errors.New("the database is away")
	assert.Contains(t, ask("докъде стигна дистилацията", ""), "не успях да прочета")
	o.distillation = nil
	assert.Equal(t, "", ask("докъде стигна дистилацията", ""))
}

func TestHelpSaysHowToAskForTheDistillation(t *testing.T) {
	o := &Orchestrator{}
	assert.NotContains(t, o.helpText(), "дистилацията")
	o.WithDistillationStatus(func(context.Context, uuid.UUID, time.Time) ([]jobs.DistillationFile, error) { return nil, nil })
	assert.Contains(t, o.helpText(), "„До къде стигна дистилацията на файловете?“")
	assert.Contains(t, o.helpText(), "когато файл е готов, ти пиша в Telegram")
	assert.True(t, asksForDistillation("До къде стигна дистилацията на файловете?", []openai.ChatCompletionMessage{}))
}
