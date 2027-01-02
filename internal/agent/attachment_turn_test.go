package agent

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent/passport"
	"go-monolith/internal/llm"
	"go-monolith/internal/reminders"
	"go-monolith/internal/userfiles"
)

func TestTheWordsSayWhetherAMessageIsAboutTheFile(t *testing.T) {
	e := newAttachmentEnv(t)
	tools := orchestratorWith(t, e, answeringModel()).turnTools()
	attached := []string{"ceni.pdf"}
	about := func(message string, turn *turnState) string { return ofFileByWords(turn, tools, message, attached) }
	for _, m := range []string{"Здравей, как си?", "Благодаря ти", "Лека нощ, до утре", "Ще си лягам, че едвам гледам",
		"Запомни, че пия чая с лимон", "Какво пише според книгите за отлагането?", "потърси в интернет кога е базарът"} {
		assert.Equal(t, aboutOther, about(m, &turnState{}), m)
	}
	for _, m := range []string{"Напоследък нищо не ме радва", "А спирачките?", "Утре тръгвам за Виена", "Колко е таксата?"} {
		assert.Empty(t, about(m, &turnState{}), "the model is asked: %s", m)
	}
	assert.Equal(t, aboutDocument, about("анализирай го според всички книги", &turnState{}))
	named := &turnState{}
	named.setAboutAttached(true)
	assert.Equal(t, aboutDocument, about("Запомни какво пише в ceni.pdf", named), "the file is named")
	given := &turnState{}
	given.setGiven([]openai.ToolCall{givenCall(0, readAttachmentTool, map[string]interface{}{"name": "shop.py"})})
	assert.Equal(t, aboutDocument, about("А save_report къде записва?", given), "a place of the file is read")
	page := &turnState{}
	page.setGiven([]openai.ToolCall{givenCall(0, "web_fetch", map[string]interface{}{"url": "https://example.com"})})
	assert.Equal(t, aboutOther, about("Какво пише тук?", page), "a page is read")
}

// "подобрения по кода" next to a price list is not about the price list (his words of 21.12).
func TestTheCodeIsNotAPriceList(t *testing.T) {
	const message = "подобрения по кода"
	for _, name := range []string{"shop.py", "Main.java", "бележки.txt", "notes.md"} {
		assert.True(t, asksAboutAttachment(message, []string{name}), name)
		assert.True(t, asksAboutAttachment(message, []string{"ceni.pdf", name}), "next to a document: %s", name)
	}
	for _, name := range []string{"ceni.pdf", "Договор.DOCX", "снимка.png", "снимка.png.txt", "книга.epub"} {
		assert.False(t, asksAboutAttachment(message, []string{name}), name)
		assert.True(t, asksAboutAttachment("какво пише във файла", []string{name}), "the file itself: %s", name)
		assert.True(t, asksAboutAttachment("обобщи "+name, []string{name}), "its name: %s", name)
	}
	assert.True(t, asksAboutAttachment(message, nil), "no names are known")
	// Nor is a name with a capital in its middle: "GardenCenter с напомняне".
	const name = "GardenCenter с напомняне"
	assert.True(t, aboutAttachedOnly(name, nil, []string{"shop.py"}))
	assert.False(t, aboutAttachedOnly(name, nil, []string{"ceni.pdf"}))
}

func TestWhatTheModelReadsToSayWhatAMessageIsAbout(t *testing.T) {
	at := func(minute int) time.Time { return time.Date(2026, 12, 21, 10, minute, 0, 0, time.UTC) }
	files := []promptFile{{Name: "а.pdf", Start: "Първи", AttachedAt: at(1)}, {Name: "б.pdf", Start: "Втори", AttachedAt: at(4)},
		{Name: "в.pdf", Start: "Трети", AttachedAt: at(2)}, {Name: "г.pdf", Start: "Четвърти", AttachedAt: at(3)}}
	history := []openai.ChatCompletionMessage{
		{Role: openai.ChatMessageRoleUser, Content: "Много преди"},
		{Role: openai.ChatMessageRoleAssistant, Content: "Стар отговор"},
		{Role: openai.ChatMessageRoleUser, Content: "Колко струва прегледът?" + closingNoteStatement},
		{Role: openai.ChatMessageRoleAssistant, Content: "Гледам."},
		{Role: openai.ChatMessageRoleAssistant, Content: "60 евро."},
		{Role: openai.ChatMessageRoleUser, Content: "А спирачките?"},
	}
	assert.Equal(t, "The document: б.pdf. It begins: Втори\n\nThe document: г.pdf. It begins: Четвърти\n\nThe document: в.pdf. It begins: Трети\n\n"+
		"He wrote before: Колко струва прегледът?\n\nLili answered: 60 евро.\n\nHis message: А спирачките?", ofFileInput("А спирачките?", files, history))
	assert.Equal(t, "The document: а.pdf. It begins: Първи\n\nHis message: А спирачките?", ofFileInput("А спирачките?", files[:1], history[5:]), "the first message of the conversation")
	assert.Equal(t, "а.pdf", files[0].Name, "the order of the prompt is not touched")
}

func TestReadOfFile(t *testing.T) {
	files := []promptFile{{Name: "ceni.pdf", Start: "Цени"}}
	model := liftModel(t, map[string]any{"about": aboutOther})
	said, err := (&Orchestrator{llmClient: model}).readOfFile(context.Background(), "Утре тръгвам за Виена", files, nil)
	require.NoError(t, err)
	assert.Equal(t, aboutOther, said)
	assert.Equal(t, ofFilePrompt, model.LastRequest.Messages[0].Content)
	assert.Zero(t, model.LastRequest.Temperature)
	assert.NotNil(t, model.LastSchema)

	for name, o := range map[string]*Orchestrator{
		"no model":  {},
		"broken":    {llmClient: &llm.MockLLM{Error: errors.New("down")}},
		"no answer": {llmClient: &llm.MockLLM{}},
		"nonsense":  {llmClient: liftModel(t, map[string]any{"about": "books"})},
		"no JSON":   {llmClient: &llm.MockLLM{Response: openai.ChatCompletionResponse{Choices: []openai.ChatCompletionChoice{{Message: openai.ChatCompletionMessage{Content: "document"}}}}}},
	} {
		_, err := o.readOfFile(context.Background(), "x", files, nil)
		assert.Error(t, err, name)
	}
}

// The roads of a talk are open for a message about something else, closed for one about the file, and
// closed when nobody can say: the question at the end is the road seen here.
func TestAFileTakesOnlyTheMessagesAboutIt(t *testing.T) {
	for _, c := range []struct {
		name, message string
		answer        map[string]any
		fresh         bool // the file came right before the message
		question      bool
		what, state   string
	}{
		{name: "something else", message: "Ще сготвя супа", answer: map[string]any{"about": aboutOther}, question: true, what: aboutOther, state: passport.Used},
		{name: "the file", message: "А спирачките колко са?", answer: map[string]any{"about": aboutDocument}, what: aboutDocument, state: passport.Used},
		{name: "nobody knows", message: "Ще сготвя супа", state: passport.Failed},
		{name: "just attached", message: "Скъпо ли е?", answer: map[string]any{"about": aboutDocument}, fresh: true, what: aboutDocument, state: passport.Used},
		{name: "something else right after the upload", message: "Ще сготвя супа", answer: map[string]any{"about": aboutOther}, fresh: true, question: true, what: aboutOther, state: passport.Used},
		{name: "a greeting", message: "Здравей, как си?", answer: map[string]any{"about": aboutDocument}, question: true, what: aboutOther, state: passport.Used},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, model, o := curiousEnv(t, true, "Добре.", "Супер.")
			o.WithPassports([]string{"CuriousRepliesEnabled"})
			if c.answer != nil {
				model.Response = liftModel(t, c.answer).Response
			}
			e.attach(t, e.userID, "curious", "ceni.pdf", "Регулиране на спирачки 12 EUR")
			if !c.fresh {
				_, err := e.db.SqlDB.ExecContext(context.Background(), "UPDATE chat_attachments SET created_at = now() - interval '2 days', updated_at = now() - interval '2 days' WHERE user_id = $1", e.userID)
				require.NoError(t, err)
			}

			liftChat(t, o, e, "curious", c.message)

			_, rec, _ := passportOf(t, e, "curious")
			got := stepOf(t, rec, passport.StepOfFile)
			assert.Equal(t, c.state, got.State)
			assert.Equal(t, c.what, got.What)
			assert.Equal(t, c.question, stepOf(t, rec, passport.StepCurious).State == passport.Used, "the question at the end")
			if c.question {
				assert.NotContains(t, rec.Facts, passport.FactFiles)
			} else {
				assert.Contains(t, rec.Facts, passport.FactFiles)
			}
			assert.Contains(t, systemPromptOf(t, model), "ceni.pdf", "the file stays in the prompt")
			said := liftLastUser(t, model)
			ceni := []promptFile{{Name: "ceni.pdf", Text: "Регулиране на спирачки 12 EUR"}}
			assert.Equal(t, c.what == aboutDocument && !c.fresh, strings.Contains(said, aboutFileNote("", ceni)), "she is told which document")
			assert.Equal(t, c.what == aboutDocument && c.fresh, strings.Contains(said, justAttachedNote("", ceni)))
		})
	}
}

func TestWithNoFileNothingIsAsked(t *testing.T) {
	e, model, o := curiousEnv(t, true, "Добре.", "Супер.")
	o.WithPassports([]string{"CuriousRepliesEnabled"})

	liftChat(t, o, e, "curious", "Ще сготвя супа")

	_, rec, _ := passportOf(t, e, "curious")
	assert.Equal(t, passport.Skipped, stepOf(t, rec, passport.StepOfFile).State)
	assert.NotContains(t, rec.Facts, passport.FactFiles)
	assert.Nil(t, model.LastSchema)
}

// "А спирачките?" with a broad word of knowledge goes neither to the books nor to the internet.
func TestAMessageAboutTheFileIsNotSearchedElsewhere(t *testing.T) {
	e := newAttachmentEnv(t)
	o := orchestratorWith(t, e, answeringModel())
	tools := o.turnTools()
	files := []promptFile{{Name: "ceni.pdf", Start: "Цени"}}
	const message = "Какво е центриране на капла?"
	require.Equal(t, searchDocumentsTool, forcedFirstTool(tools, message), "a word of the message asks for the books")

	const when = "Провери до коя дата важи"
	require.Equal(t, "web_search", forcedFirstTool(tools, when), "and this one for the internet")

	turn := &turnState{}
	o.llmClient = liftModel(t, map[string]any{"about": aboutDocument})
	assert.True(t, o.takenByFile(context.Background(), e.userID, "s", message, files, nil, tools, turn))
	assert.Empty(t, firstToolOf(turn, tools, message))
	assert.Empty(t, firstToolOf(turn, tools, when))

	turn = &turnState{}
	o.llmClient = liftModel(t, map[string]any{"about": aboutOther})
	assert.False(t, o.takenByFile(context.Background(), e.userID, "s", message, files, nil, tools, turn))
	assert.Equal(t, searchDocumentsTool, firstToolOf(turn, tools, message))
	assert.False(t, o.takenByFile(context.Background(), e.userID, "s", message, nil, nil, tools, turn), "no file")
}

// "Колко дни отпуск имам?" next to a contract too big for the prompt: it is read, not the books.
func TestAQuestionAboutABigFileReadsItFirst(t *testing.T) {
	e := newAttachmentEnv(t)
	o := orchestratorWith(t, e, answeringModel())
	tools := o.turnTools()
	files := []promptFile{{Name: "dogovor.txt", Start: "Трудов договор"}}
	turn := &turnState{}
	turn.setHiddenAttachments([]string{"dogovor.txt"}, false)
	assert.False(t, readsAttachmentFirst(turn, "Колко дни отпуск имам?"), "nobody has said that it is about the file")
	o.llmClient = liftModel(t, map[string]any{"about": aboutDocument})
	require.True(t, o.takenByFile(context.Background(), e.userID, "s", "Колко дни отпуск имам?", files, nil, tools, turn))
	assert.True(t, readsAttachmentFirst(turn, "Колко дни отпуск имам?"))
	assert.False(t, readsAttachmentFirst(turn, "жалко"), "there is nothing to look for")
	turn.setHiddenAttachments(nil, false)
	assert.False(t, readsAttachmentFirst(turn, "Колко дни отпуск имам?"), "the file is in the prompt")
}

func TestTheNoteAboutTheFileIsNotHisWords(t *testing.T) {
	assert.Equal(t, "А спирачките?", withoutClosingNote("А спирачките?\n\n"+aboutFileNote("", []promptFile{{Name: "ceni.pdf"}, {Name: "b.pdf"}})))
}

// With a file the message is not about, every road is as with no file at all; none is looked at for a
// message about the file.
func TestNextToAFileEveryRoadIsAsWithNoFile(t *testing.T) {
	yes := map[string]any{"route": routeNone, "plan": true, "how_to_talk": true, "books": true, "sections": []string{"psychology"}, "subject_bg": "самота", "subject_en": "loneliness", "fits": true, "verdict": "no", "query": ""}
	for _, c := range []struct {
		road    passport.StepID
		message string
	}{
		{passport.StepToneWish, "Не ми давай съвети, когато съм уморен"},
		{passport.StepRoute, "Какво мислиш за новата ми работа?"},
		{passport.StepRulesLookup, contractEnds},
		{passport.StepBooksLift, liftSad},
		{passport.StepRaise, "Ще сготвя супа"},
		{passport.StepRelationLevel, liftSad},
		{passport.StepCurious, liftSad},
		{passport.StepCopied, liftSad},
		{passport.StepMemoryMore, liftSad},
		{passport.StepAgenda, liftSad},
		{passport.StepThinkAhead, "Утре сутринта тръгвам с колата за Виена"},
		{passport.StepNothingToAdd, "Добави и яйца в списъка за пазаруване"},
	} {
		t.Run(string(c.road), func(t *testing.T) {
			stored := func(t *testing.T, about string) (passport.Record, []passport.StepState) {
				e, model, o := curiousEnv(t, true, "Добре.", "Супер.")
				store, err := userfiles.Open(t.TempDir(), userfiles.Limits{})
				require.NoError(t, err)
				t.Cleanup(func() { _ = store.Close() })
				e.reg.WithFiles(store)
				o.groups = append(o.groups, filesGroup())
				o.WithPassports(nil).WithBooksLift().WithThinkAhead().WithMemoryRaise().WithRelationLevels().WithToneNotes().WithRouteByModel().WithRulesLookup("Österreich")
				o.WithReminders(reminders.NewStore(e.db), nil, nil)
				said := maps.Clone(yes)
				if about != "" {
					said["about"] = about
					e.attach(t, e.userID, "curious", "ceni.pdf", "Регулиране на спирачки 12 EUR")
					_, err := e.db.SqlDB.ExecContext(context.Background(), "UPDATE chat_attachments SET created_at = now() - interval '2 days', updated_at = now() - interval '2 days' WHERE user_id = $1", e.userID)
					require.NoError(t, err)
				}
				model.Response = liftModel(t, said).Response
				liftChat(t, o, e, "curious", c.message)
				_, rec, _ := passportOf(t, e, "curious")
				var steps []passport.StepState
				for _, s := range rec.Steps {
					if s.ID != passport.StepOfFile && s.ID != passport.StepFiles {
						s.MS = 0
						steps = append(steps, s)
					}
				}
				return rec, steps
			}

			var roads []passport.StepState
			t.Run("no file", func(t *testing.T) {
				rec, steps := stored(t, "")
				roads = steps
				assert.NotContains(t, []string{passport.Skipped, passport.Off}, stepOf(t, rec, c.road).State, "the road is looked at")
			})
			t.Run("about something else", func(t *testing.T) {
				rec, steps := stored(t, aboutOther)
				assert.Equal(t, aboutOther, stepOf(t, rec, passport.StepOfFile).What)
				assert.Equal(t, roads, steps)
			})
			t.Run("about the file", func(t *testing.T) {
				rec, _ := stored(t, aboutDocument)
				assert.Equal(t, aboutDocument, stepOf(t, rec, passport.StepOfFile).What)
				assert.Equal(t, passport.Skipped, stepOf(t, rec, c.road).State, "the file takes the message")
			})
		})
	}
}

// What the one that answers is told, and which tool is first, for a message about the file.
func TestWhatIsSaidOfTheFileNextToAMessage(t *testing.T) {
	names := []string{"ceni.pdf"}
	for _, c := range []struct {
		name, message, text string
		fresh               bool
		note                bool   // the note about the file
		first               string // the tool of the first round
		whole               bool   // the file was read in parts: the question is about all of it
		read                bool   // the code read the place of the question before it
		says, what          string // the model, "" for the document; the passport
	}{
		{name: "shown", message: "А спирачките колко са?", text: "Регулиране на спирачки 12 EUR", note: true, what: aboutDocument},
		{name: "too big", message: "А спирачките колко са?", text: bigFile(), read: true, what: aboutDocument},
		{name: "something else, too big, right after the upload", message: "Уморих се днес, а ти как си?", text: bigFile(), fresh: true, says: aboutOther, what: aboutOther},
		{name: "about it, too big, right after the upload", message: "Как ти се струва?", text: bigFile(), fresh: true, whole: true, what: aboutDocument},
		{name: "a day of the past", message: "Какво ти казах вчера?", text: "Цени", what: aboutDocument},
		{name: "a fact of him that stands in the letter", message: "Как се казва лекарят ми?", text: "Лекар: д-р Примерова", note: true, what: aboutDocument},
		{name: "to keep right after the upload", message: "Запази го накратко във файл", text: "Писмо", fresh: true, note: true, what: aboutDocument},
		{name: "what is noted ahead", message: "Какво ми предстои тази седмица?", text: "Цени", what: aboutOther},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, model, o := curiousEnv(t, true, "Добре.", "Супер.")
			o.WithPassports(nil).WithReminders(reminders.NewStore(e.db), nil, nil)
			model.Response = liftModel(t, map[string]any{"about": cmp.Or(c.says, aboutDocument)}).Response
			e.attach(t, e.userID, "curious", names[0], c.text)
			if !c.fresh {
				_, err := e.db.SqlDB.ExecContext(context.Background(), "UPDATE chat_attachments SET created_at = now() - interval '2 days', updated_at = now() - interval '2 days' WHERE user_id = $1", e.userID)
				require.NoError(t, err)
			}

			liftChat(t, o, e, "curious", c.message)

			said := liftLastUser(t, model)
			assert.Equal(t, c.note, strings.Contains(said, aboutFileNote("", []promptFile{{Name: names[0], Text: c.text}})), said)
			assert.Equal(t, c.note, strings.Contains(said, aboutFileStart), said)
			assert.NotContains(t, said, justAttachedStart)
			assert.Equal(t, c.whole, strings.Contains(said, "so it was read in parts"))
			_, rec, _ := passportOf(t, e, "curious")
			assert.Equal(t, c.what, stepOf(t, rec, passport.StepOfFile).What)
			assert.Equal(t, c.read, slices.ContainsFunc(model.Requests[0].Messages, func(m openai.ChatCompletionMessage) bool {
				return m.Role == openai.ChatMessageRoleTool
			}))
			if c.first == "" {
				assert.Nil(t, model.Requests[0].ToolChoice)
			} else {
				assert.Equal(t, "required", model.Requests[0].ToolChoice)
				require.Len(t, model.Requests[0].Tools, 1)
				assert.Equal(t, c.first, model.Requests[0].Tools[0].Function.Name)
			}
		})
	}
}
