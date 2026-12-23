package agent

import (
	"context"
	"strings"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/llm"
	"go-monolith/internal/userfiles"
)

func TestAsksToAppendToFile(t *testing.T) {
	for _, m := range []string{
		"Добави в списък.txt мляко и кафе",
		"Допиши във файла бележки.md, че ключът от мазето е у Петър",
		"Append eggs to списък.txt",
		"Можеш ли да добавиш хляб в списък.txt",
		"Добави хляб във файла покупки.txt" + closingNoteStatement,
	} {
		assert.True(t, asksToAppendToFile(m), m)
	}
	for _, m := range []string{
		"",
		"Добавих мляко в списък.txt",                        // he did it
		"Добави мляко в списъка",                            // no file by name
		"Добави в бележки.md какво казва Сенека за гнева",   // must be found first
		"Прочети списък.txt и допиши колко неща има в него", // read first
		"Добави в план.md резюме на разговора ни",           // must be written first
		"Добави в началото на план.md датата",               // not at the end
		"Допиши в a.md същото като в b.md",                  // two files
		"Създай файл план.md и добави първата идея",         // a new file
		"Да добавя ли мляко в списък.txt?",
		"Добави в линкове.md https://example.com/a",
	} {
		assert.False(t, asksToAppendToFile(m), m)
	}
}

func TestTheFileAMessageAddsToWithoutItsName(t *testing.T) {
	known := []string{"бележки.md", "списък.txt"}
	for m, want := range map[string]string{
		"Сложи и яйца в списъка за пазаруване":          "списък.txt",
		"Добави мляко в списъка":                        "списък.txt",
		"запиши в бележките, че ключът е у Петър":       "бележки.md",
		"добави бележките ти към списъка":               "списък.txt",
		"Add eggs to the shopping list":                 "списък.txt",
		"Добави мляко в списъка" + closingNoteStatement: "списък.txt",
		"Какво има в списъка?":                          "",
		"Сложих яйца в списъка":                         "",
		"Сложи яйцата в тенджерата":                     "",
		"Добави в списъка какво казва Сенека":           "",
		"добави хляб в списък.txt":                      "", // named: asksToAppendToFile
		"сложи яйца в плана":                            "",
	} {
		assert.Equal(t, want, fileToAppendTo(m, known, nil, ""), m)
	}
	assert.Empty(t, fileToAppendTo("Добави мляко в списъка", known, []string{"списък 2.txt"}, ""), "it may be the attached one")
}

// "Добавих яйцата в списъка ти", of a list that is not there (P176).
func TestAddingToAListThatIsNotThere(t *testing.T) {
	message := "Сложи и яйца в списъка за пазаруване"
	talk := func(before ...string) []openai.ChatCompletionMessage {
		var out []openai.ChatCompletionMessage
		for _, b := range before {
			out = append(out, chatLine(openai.ChatMessageRoleAssistant, b))
		}
		return append(out, chatLine(openai.ChatMessageRoleUser, message))
	}
	assert.True(t, addsToNothing(message, talk()))
	assert.True(t, addsToNothing(message, talk("Добро утро!")))
	assert.False(t, addsToNothing(message, talk("Ето списък за пазара:\n- хляб\n- сирене", "Нещо друго?")), "the list of the answer before")
	assert.True(t, addsToNothing(message, talk("Ето ти списък", "1", "2", "3", "4", "5", "6", "7", "8")), "too far back")
	assert.False(t, addsToNothing("Сложи яйцата в тенджерата", talk()))
	assert.False(t, addsToNothing("Сложих яйца в списъка", talk()))
	assert.Equal(t, message, withoutClosingNote(message+"\n\n"+nothingToAddTo))
	assert.Equal(t, message, withoutClosingNote(message+"\n\n"+nothingToKeep))

	e := newAttachmentEnv(t)
	store, err := userfiles.Open(t.TempDir(), userfiles.Limits{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	e.reg.WithFiles(store)
	o := orchestratorWith(t, e, answeringModel())
	o.groups = []toolGroup{filesGroup()}
	storeTurnMessages(t, e, "s", [2]string{"user", message})
	prep, err := o.prepareTurn(context.Background(), e.userID, ChatRequest{SessionID: "s", Content: message}, false)
	require.NoError(t, err)
	assert.Contains(t, prep.messages[len(prep.messages)-1].Content, nothingToAddTo)
	assert.Empty(t, prep.turn.appendTo())
	assert.Empty(t, firstToolOf(prep.turn, prep.tools, message))
}

// The whole way: the file is found, append_file is the first tool, and it writes there whatever name the
// model gives.
func TestAddingToTheListWritesInItsFile(t *testing.T) {
	e := newAttachmentEnv(t)
	store, err := userfiles.Open(t.TempDir(), userfiles.Limits{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	e.reg.WithFiles(store)
	_, err = store.Create(e.userID, "списък.txt", "хляб")
	require.NoError(t, err)
	_, err = store.Create(e.userID, "бележки.md", "нищо")
	require.NoError(t, err)
	o := orchestratorWith(t, e, answeringModel())
	o.groups = []toolGroup{filesGroup()}
	message := "Сложи и яйца в списъка за пазаруване"
	storeTurnMessages(t, e, "s", [2]string{"user", message})

	prep, err := o.prepareTurn(context.Background(), e.userID, ChatRequest{SessionID: "s", Content: message}, false)

	require.NoError(t, err)
	assert.Equal(t, "списък.txt", prep.turn.appendTo())
	assert.Equal(t, appendFileTool, firstToolOf(prep.turn, prep.tools, message))
	ctx := context.WithValue(context.Background(), turnKey{}, prep.turn)
	res, err := e.reg.executeAppendFile(ctx, e.userID, map[string]interface{}{"name": "пазаруване.txt", "content": "яйца"})
	require.NoError(t, err)
	assert.Equal(t, "списък.txt", res.(map[string]interface{})["name"])
	_, err = e.reg.executeAppendFile(ctx, e.userID, map[string]interface{}{"name": "бележки.md", "content": "яйца"})
	require.NoError(t, err)
	text, _, err := store.Text(e.userID, "бележки.md")
	require.NoError(t, err)
	assert.Contains(t, text, "яйца", "a file that is there is the one the model means")
}

func TestAddingToANamedFileMustCallAppendFile(t *testing.T) {
	registry := &fakeToolRegistry{result: "ok"}
	model := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
		{toolCallChunk(0, "c1", appendFileTool, `{"name": "списък.txt", "content": "мляко"}`)}, {textChunk("Добавих го.")},
	}}
	o := newGenerateOrchestrator(model, registry)
	o.WithFileTools()

	// The tools of a conversation without a file of its own (orchestrator_prepare.go).
	tools := withoutTools(o.turnTools(), readAttachmentTool)

	ctx, _ := withTurn(context.Background(), "s", false)
	_, _, err := o.generateResponse(ctx, []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "Добави в списък.txt мляко"}}, tools, nil)

	require.NoError(t, err)
	assert.Equal(t, []string{appendFileTool}, toolNames(model.Requests[0].Tools), "offered on its own, though its group is behind the stub")
	assert.Equal(t, "required", model.Requests[0].ToolChoice)
	assert.Nil(t, model.Requests[1].ToolChoice)
	assert.False(t, hasTool(model.Requests[1].Tools, writeFileTool), "the group stays locked")

	assert.Equal(t, appendFileTool, firstToolOf(&turnState{}, tools, "Добави в списък.txt мляко"))
	assert.Empty(t, firstToolOf(&turnState{}, o.turnTools(), "Добави в списък.txt мляко"), "a file of the conversation may be the one he means")
	assert.Empty(t, firstToolOf(&turnState{}, onlyTool(o.turnTools(), "web_search"), "Добави в списък.txt мляко"), "no file tools")
}

// "Добави" never becomes a replacement that loses the file (P176).
func TestAddingIsNotAReplacement(t *testing.T) {
	e, store := newFilesToolEnv(t)
	_, err := store.Create(e.userID, "списък.txt", "хляб\nсирене\nдомати")
	require.NoError(t, err)
	turn := func(message string) context.Context {
		ctx, _ := e.turn("s", false)
		return context.WithValue(ctx, currentQueryKey{}, message)
	}
	write := func(message, content string) (map[string]interface{}, error) {
		return e.callFile(t, turn(message), writeFileTool, map[string]interface{}{"name": "списък.txt", "content": content})
	}

	_, err = write("Добави в списък.txt мляко", "мляко")
	var refused *toolArgumentError
	require.ErrorAs(t, err, &refused)
	assert.Contains(t, refused.reason, appendFileTool)
	assert.Empty(t, e.pending(t))

	res, err := write("Добави в списък.txt мляко", "хляб\nсирене\nдомати\nмляко")
	require.NoError(t, err)
	assert.Equal(t, "pending_approval", res["status"], "the old text is in the new one: he decides")
	_, err = store.Create(e.userID, "ред.txt", "хляб, сирене")
	require.NoError(t, err)
	res, err = e.callFile(t, turn("Добави в ред.txt мляко"), writeFileTool, map[string]interface{}{"name": "ред.txt", "content": "хляб, сирене, мляко"})
	require.NoError(t, err)
	assert.Equal(t, "pending_approval", res["status"], "the line is only longer")
	res, err = write("Презапиши списък.txt само с мляко", "мляко")
	require.NoError(t, err)
	assert.Equal(t, "pending_approval", res["status"], "he asked for it")
}

func TestAddingToAFileThatIsNotThereAsks(t *testing.T) {
	e, store := newFilesToolEnv(t)
	_, err := store.Create(e.userID, "списък.txt", "хляб")
	require.NoError(t, err)
	for name, external := range map[string]bool{"at once": false, "after a page": true} {
		ctx, turn := e.turn("s", false)
		if external {
			turn.markExternal(sourceWebFetch)
		}
		args := map[string]interface{}{"name": "покупки.txt", "content": "хляб"}

		res, err := e.callFile(t, context.WithValue(ctx, currentQueryKey{}, "Добави хляб във файла покупки.txt"), appendFileTool, args)
		require.NoError(t, err, name)
		assert.Equal(t, statusNotFound, res["status"], name)
		assert.Contains(t, res["message"], "Do not use another file", name)
		assert.Contains(t, res["message"], "списък.txt", name)

		res, err = e.callFile(t, context.WithValue(ctx, currentQueryKey{}, "Продължи с бележките"), appendFileTool, args)
		require.NoError(t, err, name)
		assert.Contains(t, res["message"], "Create it with "+writeFileTool, name)
	}
	assert.Empty(t, e.pending(t))
}

// "Запази го като PDF" as the first words of a conversation: "веднага ще го конвертирам… Дай ми само минутка"
// (the live check of 2026-12-23), or something made up kept as the text.
func TestItIsNothingInAnEmptyConversation(t *testing.T) {
	said := func(message string, before ...openai.ChatCompletionMessage) []openai.ChatCompletionMessage {
		return append(before, openai.ChatCompletionMessage{Role: openai.ChatMessageRoleUser, Content: message})
	}
	for _, m := range []string{
		"Запази го като PDF", "Запиши го във файл", "Направи го на Word", "Искам го в PDF", "Дай ми го в пдф.", "запази това във файл, моля!",
		"Моля те, запиши го във файл", "Можеш ли да ми го запишеш във файл?", "Искам да го запазиш като отчет.docx", "Запиши го в план.md",
		"Запази го в папката", "Запази го като PDF файл", "Save it as a PDF", "Can you save this to a file?",
	} {
		assert.True(t, keepsNothing(m, said(m), nil), m)
		assert.True(t, keepsNothing(m+"\n\n"+nothingToKeep, said(m), nil), "read without its own note")
		assert.False(t, keepsNothing(m, said(m), []string{"договор.pdf"}), "the attached file is „it“")
		answered := openai.ChatCompletionMessage{Role: openai.ChatMessageRoleAssistant, Content: "Ето три съвета."}
		assert.False(t, keepsNothing(m, said(m, answered), nil), "the answer before is „it“")
		mine := openai.ChatCompletionMessage{Role: openai.ChatMessageRoleUser, Content: "Здравей"}
		assert.True(t, keepsNothing(m, said(m, mine), nil), "she has written nothing yet")
		mine.Content = strings.Repeat("Дълъг текст, който той прати. ", 5)
		assert.False(t, keepsNothing(m, said(m, mine), nil), "his own text is „it“")
	}
	for _, m := range []string{
		"Направи ми Word документ с план за седмицата", // the message says all of it
		"Запиши го във файл хляб и мляко",
		"Запиши това във файл: хляб, мляко",
		"Имам среща в петък. Запиши го във файл",
		"Изтрий го от папката",
		"Какво е това във файла?",
		"Прочети го във файла",
		"Запомни го",
		"",
	} {
		assert.False(t, keepsNothing(m, said(m), nil), m)
	}
}

func TestSheIsToldThatThereIsNothingToKeep(t *testing.T) {
	const message = "Запази го като PDF"
	e := newAttachmentEnv(t)
	store, err := userfiles.Open(t.TempDir(), userfiles.Limits{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	e.reg.WithFiles(store)
	o := orchestratorWith(t, e, answeringModel())
	o.groups = []toolGroup{filesGroup()}
	storeTurnMessages(t, e, "s", [2]string{"user", message})
	prep, err := o.prepareTurn(context.Background(), e.userID, ChatRequest{SessionID: "s", Content: message}, false)
	require.NoError(t, err)
	last := prep.messages[len(prep.messages)-1].Content
	assert.Contains(t, last, nothingToKeep)
	assert.NotContains(t, last, otherKindNoteStart, "one of the two")
	assert.Empty(t, firstToolOf(prep.turn, prep.tools, message), "no tool is asked for")
}
