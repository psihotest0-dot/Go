package agent

import (
	"context"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/llm"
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
