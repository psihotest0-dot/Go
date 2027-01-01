package agent

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/agent/passport"
	"go-monolith/internal/userfiles"
)

const lighthouse = "Напиши разказ за фар и го запази"

// The whole way: the note stands alone under the message, write_file is the only tool of the first round,
// and what it writes is in the folder.
func TestAMadeUpTextIsWrittenAtOnce(t *testing.T) {
	for _, c := range []struct {
		message string
		noted   bool
	}{
		{lighthouse, true},
		{"Напиши разказ за мен и го запази", false},
		{"Можеш ли да ми напишеш разказ за фар и да го запазиш?", true},
	} {
		t.Run(c.message, func(t *testing.T) {
			e, model, o := curiousEnv(t, true, "Добре.", "Супер.")
			store, err := userfiles.Open(t.TempDir(), userfiles.Limits{})
			require.NoError(t, err)
			t.Cleanup(func() { _ = store.Close() })
			e.reg.WithFiles(store)
			o.groups = append(o.groups, filesGroup())
			o.WithPassports(nil).WithBooksLift().WithRelationLevels().WithRouteByModel()
			model.StreamScript = [][]openai.ChatCompletionStreamResponse{
				{toolCallChunk(0, "c1", writeFileTool, `{"about": "Кула на брега.", "content": "Фарът светеше.", "name": "разказ.md"}`)}, {textChunk("Записах го.")},
			}

			liftChat(t, o, e, "curious", c.message)

			require.Len(t, model.Requests, 2)
			first := model.Requests[0]
			assert.Equal(t, "required", first.ToolChoice)
			assert.Equal(t, []string{writeFileTool}, toolNames(first.Tools))
			fields := first.Tools[0].Function.Parameters.(map[string]any)["properties"].(map[string]any)
			assert.Equal(t, c.noted, fields["about"] != nil, "about him nothing is asked first")
			last := liftLastUser(t, model)
			assert.Equal(t, c.noted, strings.Contains(last, madeUpNote))
			assert.Equal(t, c.message, strings.TrimSuffix(last, "\n\n"+madeUpNote), "no other note")
			assert.Nil(t, model.Requests[1].ToolChoice)
			text, _, err := store.Text(e.userID, "разказ.md")
			require.NoError(t, err)
			assert.Equal(t, "Фарът светеше.", strings.TrimSpace(text))
			_, rec, _ := passportOf(t, e, "curious")
			assert.Equal(t, c.noted, slices.ContainsFunc(rec.Steps, func(s passport.StepState) bool { return s.ID == passport.StepMadeUp && s.State == passport.Used }))
			assert.False(t, slices.ContainsFunc(rec.Steps, func(s passport.StepState) bool {
				return s.ID == passport.StepRoute && (s.State == passport.Used || s.State == passport.Failed)
			}), "the road is known: the model is not asked for one")
		})
	}
}

// The field comes before the text in the call, and the tool of every other turn stays as it was.
func TestTheFieldForWhatTheTextIsAbout(t *testing.T) {
	tool := madeUpTool(asks.MadeUpOfThing, lighthouse)
	require.Len(t, tool, 1)
	raw, err := json.Marshal(tool[0])
	require.NoError(t, err)
	about, content := strings.Index(string(raw), `"about":{`), strings.Index(string(raw), `"content":{`)
	assert.Positive(t, about)
	assert.Less(t, about, content)
	assert.Equal(t, []string{"about", "name", "content"}, tool[0].Function.Parameters.(map[string]any)["required"])

	for _, plain := range [][]openai.Tool{madeUpTool(asks.MadeUpOfHim, lighthouse), onlyTool(fileToolDefinitions(), writeFileTool)} {
		raw, err = json.Marshal(plain[0])
		require.NoError(t, err)
		assert.NotContains(t, string(raw), `"about"`)
	}
}

// The file has the name he gives it.
func TestTheNameOfTheFileIsHis(t *testing.T) {
	nameOf := func(asked asks.MadeUp, message string) map[string]any {
		return madeUpTool(asked, message)[0].Function.Parameters.(map[string]any)["properties"].(map[string]any)["name"].(map[string]any)
	}
	for _, asked := range []asks.MadeUp{asks.MadeUpOfThing, asks.MadeUpOfHim} {
		assert.Equal(t, []string{"фар.md"}, nameOf(asked, lighthouse+" като фар.md")["enum"])
		free := nameOf(asked, lighthouse)
		assert.Nil(t, free["enum"])
		assert.Equal(t, madeUpName, free["description"])
	}
}

func TestWhenATurnBeginsWithAMadeUpText(t *testing.T) {
	assert.Equal(t, asks.MadeUpOfThing, madeUpFor(lighthouse, lighthouse))
	assert.Equal(t, asks.MadeUpOfThing, madeUpFor(lighthouse+closingNoteQuestion, lighthouse+closingNoteQuestion), "the notes are not his words")
	assert.Equal(t, asks.NoMadeUp, madeUpFor(lighthouse, lighthouse+"\n\n"+nothingToKeep))
	assert.Equal(t, asks.NoMadeUp, madeUpFor(lighthouse, lighthouse+"\n\n"+nothingToAddTo))
	assert.Equal(t, asks.NoMadeUp, madeUpFor("Напиши разказ за фар", ""))
	assert.Equal(t, lighthouse, withoutClosingNote(lighthouse+"\n\n"+madeUpNote))

	turn := &turnState{}
	tools := toolDefinitions()
	assert.Empty(t, firstToolOf(turn, append(tools, filesStubDefinition()), lighthouse))
	turn.setMadeUp(asks.MadeUpOfHim)
	assert.Equal(t, writeFileTool, firstToolOf(turn, append(tools, filesStubDefinition()), lighthouse))
	assert.Empty(t, firstToolOf(turn, onlyTool(tools, "web_search"), lighthouse), "no file tools")

	var none *turnState
	none.setMadeUp(asks.MadeUpOfHim)
	assert.Equal(t, asks.NoMadeUp, none.madeUpAsked())
	assert.False(t, writesMadeUp(none, append(tools, filesStubDefinition())))
}

// A file of the conversation may be what he means: the model has all its tools.
func TestNextToAFileAMadeUpTextIsNotForced(t *testing.T) {
	e := newAttachmentEnv(t)
	store, err := userfiles.Open(t.TempDir(), userfiles.Limits{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	e.reg.WithFiles(store)
	o := orchestratorWith(t, e, answeringModel())
	o.groups = []toolGroup{filesGroup()}
	message := "Напиши разказ по ceni.txt и го запази"
	e.attach(t, e.userID, "s", "ceni.txt", "Фар 12 EUR")
	storeTurnMessages(t, e, "s", [2]string{"user", message})
	prep, err := o.prepareTurn(context.Background(), e.userID, ChatRequest{SessionID: "s", Content: message}, false)
	require.NoError(t, err)
	assert.Equal(t, asks.NoMadeUp, prep.turn.madeUpAsked())
	assert.NotContains(t, prep.messages[len(prep.messages)-1].Content, madeUpNote)
}
