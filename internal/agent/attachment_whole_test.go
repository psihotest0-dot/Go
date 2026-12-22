package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/api"
	"go-monolith/internal/attachments"
	"go-monolith/internal/llm"
)

func TestAsksAboutWholeFile(t *testing.T) {
	require.Less(t, maxInlineAttachmentTokens, wholeFileTurnTokens, "a file the prompt shows is never read in parts")
	names := []string{"main.py", "report(1).txt"}
	for _, m := range []string{
		"какво мислиш за този код",
		"има ли грешки в кода?",
		"прегледай файла",
		"анализирай прикаченият файл",
		"какво прави main.py",
		"какво има в прикачения файл",
		"обясни ми кода",
		"какво мислиш за report(1).txt",
		"what do you think of this code",
		"review the attached file",
		"кои функции има в кода и има ли проблеми с тях",
		"провери методите в този файл",
	} {
		assert.True(t, asksAboutWholeFile(m, names), m)
	}
	for _, m := range []string{
		"какво прави функцията parse в кода",
		"провери ред 40 от кода",
		"къде е handler42 в този файл",
		"какво прави handler42 в кода",
		"напиши файл с бележките",
		"какво мислиш за времето",
		"explain the function main in this code",
		"what does main() do in this code",
		"провери `run` в кода",
	} {
		assert.False(t, asksAboutWholeFile(m, names), m)
	}
}

// sendMessage sends a message without a button and returns what the client got.
func sendMessage(t *testing.T, o *Orchestrator, userID uuid.UUID, session, message string) string {
	t.Helper()
	body, _ := json.Marshal(ChatRequest{SessionID: session, Content: message})
	req := httptest.NewRequest(http.MethodPost, "/chat/stream", bytes.NewReader(body))
	req = req.WithContext(context.WithValue(req.Context(), api.ParsedUserIDKey, userID))
	rec := httptest.NewRecorder()
	o.HandleStreamChat(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	return rec.Body.String()
}

// "Какво мислиш за този код" about a file two readings cannot carry: the note carries it in parts, as
// "Анализ" does, and no reading is forced (the turn of 2026-11-29, 17:21, analysed lines 1-327 of 501).
func TestAQuestionAboutAWholeBigFileReadsItInParts(t *testing.T) {
	e := newAttachmentEnv(t)
	e.attach(t, e.userID, "w1", "huge.go", bigFile())
	model := analysisModel(t, docTopic{})

	out := sendMessage(t, analysisOrchestrator(t, e, model), e.userID, "w1", "какво мислиш за този код")

	require.NotEmpty(t, model.Requests)
	assert.Nil(t, model.Requests[0].ToolChoice, "nothing is forced: the file is in the note")
	assert.Greater(t, len(model.Requests[0].Tools), 1)
	note := lastUserOf(t, model)
	assert.Contains(t, note, `the attached file "huge.go" has 1500 lines, more than this conversation holds at once`)
	assert.Contains(t, note, "Never tell the person to call a tool.")
	assert.Contains(t, note, "<<< huge.go >>>")
	assert.Contains(t, note, "   1| func handler1(")
	assert.Contains(t, note, "Notes on lines ")
	assert.Contains(t, note, "Part 7: handlers that return nil")
	assert.NotContains(t, note, "were not read", "1 500 lines fit in the bigger parts of a big file (P117)")
	assert.NotContains(t, note, "Analyse the whole file", "no recipe of the button")
	assert.NotContains(t, note, "Passages of the person's books", "no books: that is the button")
	require.Len(t, model.parts, analyzeMaxParts-1, "the local model wrote notes on the other parts")
	assert.NotContains(t, out, "прочетох само", "the file was given in parts")

	// The model may still read a place of it; the rounds running out is no news then.
	e.attach(t, e.userID, "w6", "huge.go", bigFile())
	model = analysisModel(t, docTopic{})
	model.StreamScript = [][]openai.ChatCompletionStreamResponse{
		{toolCallChunk(0, "c1", readAttachmentTool, `{"name":"huge.go","start_line":700}`)},
		{toolCallChunk(0, "c2", readAttachmentTool, `{"name":"huge.go","start_line":900}`)},
		{toolCallChunk(0, "c3", readAttachmentTool, `{"name":"huge.go","start_line":1100}`)},
		{textChunk("Кодът е еднообразен.")},
	}
	out = sendMessage(t, analysisOrchestrator(t, e, model), e.userID, "w6", "какво мислиш за този код")
	assert.Contains(t, out, "Кодът е еднообразен.")
	assert.NotContains(t, out, "прочетох само")
}

// midFile is a file the prompt does not show (about 4 600 tokens) that two readings carry.
func midFile() string {
	var b strings.Builder
	for i := 1; i <= 300; i++ {
		fmt.Fprintf(&b, "func h%03d() error { return nil } // %03d\n", i, i)
	}
	return b.String()
}

// A file two readings carry is read with the tool, as before; so is a question about one place of
// a big file that has no name of the file in it (attachment_place_test.go has the ones that do).
func TestAFileTheTurnCanReadIsReadWithTheTool(t *testing.T) {
	e := newAttachmentEnv(t)
	e.attach(t, e.userID, "w2", "mid.go", midFile())
	model := analysisModel(t, docTopic{})
	sendMessage(t, analysisOrchestrator(t, e, model), e.userID, "w2", "какво мислиш за този код")
	require.NotEmpty(t, model.Requests)
	assert.Equal(t, "required", model.Requests[0].ToolChoice)
	assert.Equal(t, []string{readAttachmentTool}, toolNames(model.Requests[0].Tools))
	assert.Empty(t, model.parts, "no part was read")
	assert.NotContains(t, lastUserOf(t, model), "was read in parts")

	e.attach(t, e.userID, "w3", "huge.go", bigFile())
	model = analysisModel(t, docTopic{})
	sendMessage(t, analysisOrchestrator(t, e, model), e.userID, "w3", "на кой ред е първата функция в този файл")
	require.NotEmpty(t, model.Requests)
	assert.Equal(t, "required", model.Requests[0].ToolChoice)
	assert.Empty(t, model.parts)
}

// fiveHundredLines is a file of 501 lines, like analyze.go on 2026-11-29.
func fiveHundredLines() string {
	var b strings.Builder
	for i := 1; i <= 501; i++ {
		fmt.Fprintf(&b, "func handler%03d(payload map[string]any) error { return nil } // %03d\n", i, i)
	}
	return b.String()
}

// A reading cut to fit the window keeps whole lines and says where it stopped; the turn knows how far
// it read.
func TestACutReadingKeepsWholeLines(t *testing.T) {
	e := newAttachmentEnv(t)
	e.attach(t, e.userID, "w4", "analyze.go", fiveHundredLines())
	o := orchestratorWith(t, e, answeringModel())
	ctx, turn := e.turn("w4", false)
	full := e.read(t, ctx, map[string]interface{}{"name": "analyze.go"})
	fullEnd := full["end_line"].(int)

	msgs := o.executeToolCalls(ctx, []openai.ToolCall{{ID: "c1", Type: openai.ToolTypeFunction,
		Function: openai.FunctionCall{Name: readAttachmentTool, Arguments: `{"name":"analyze.go","start_line":5}`}}}, 1200)

	require.Len(t, msgs, 1)
	assert.LessOrEqual(t, estimateTokens(msgs[0].Content), 1200)
	assert.NotContains(t, msgs[0].Content, toolResultTruncatedMarker, "cut at a line, not in the middle of the JSON")
	var got map[string]interface{}
	require.NoError(t, json.Unmarshal([]byte(msgs[0].Content), &got), msgs[0].Content)
	end := int(got["end_line"].(float64))
	assert.Greater(t, end, 5)
	assert.Less(t, end, fullEnd+4)
	assert.EqualValues(t, end+1, got["next_start_line"])
	assert.EqualValues(t, 501, got["total_lines"])
	assert.Contains(t, got["message"], fmt.Sprintf("Only lines 5-%d of the 501 fit", end))
	content := got["content"].(string)
	assert.True(t, strings.HasPrefix(content, "   5| func handler005("), content[:40])
	assert.True(t, strings.HasSuffix(content, fmt.Sprintf("// %03d", end)), "the last line is whole")

	assert.Equal(t, fmt.Sprintf("ℹ️ От „analyze.go“ прочетох само редове 5–%d от 501 — до края не стигнах в този отговор. "+
		"За целия файл натисни „Анализ“: той го чете на части.", end), turn.attachmentReport())

	// No room even for a line: the result is left out, and no line counts as read.
	ctx, turn = e.turn("w4", false)
	msgs = o.executeToolCalls(ctx, []openai.ToolCall{{ID: "c2", Type: openai.ToolTypeFunction,
		Function: openai.FunctionCall{Name: readAttachmentTool, Arguments: `{"name":"analyze.go"}`}}}, 40)
	require.Len(t, msgs, 1)
	assert.LessOrEqual(t, estimateTokens(msgs[0].Content), 40)
	assert.Equal(t, "ℹ️ „analyze.go“ (501 реда) не се събра в разговора и не го прочетох. За целия файл натисни „Анализ“: той го чете на части.",
		turn.attachmentReport())
}

// The rounds ran out with a reading left: the line of the code says which lines the answer rests on.
func TestReadingsLeftWhenTheRoundsRanOutAreSaid(t *testing.T) {
	e := newAttachmentEnv(t)
	content := fiveHundredLines()
	e.attach(t, e.userID, "w5", "analyze.go", content)
	file := attachments.File{Info: attachments.Info{Name: "analyze.go"}, Content: content}
	first := attachments.Read(file, 1, attachments.DefaultReadLines)
	second := attachments.Read(file, first.NextStartLine, attachments.DefaultReadLines)
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
		{toolCallChunk(0, "c1", readAttachmentTool, `{"name":"analyze.go"}`)},
		{toolCallChunk(0, "c2", readAttachmentTool, fmt.Sprintf(`{"name":"analyze.go","start_line":%d}`, first.NextStartLine))},
		{toolCallChunk(0, "c3", readAttachmentTool, fmt.Sprintf(`{"name":"analyze.go","start_line":%d}`, second.NextStartLine))},
		{textChunk("Кодът е подреден.")},
	}}
	o := orchestratorWith(t, e, mock)
	ctx, turn := e.turn("w5", false)
	turn.setHiddenAttachments([]string{"analyze.go"}, false)

	answer, executed, err := o.generateResponse(ctx, []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "къде е handler300 в този файл"}},
		append(o.turnTools(), attachmentToolDefinition()), nil)

	require.NoError(t, err)
	assert.Len(t, executed, 2)
	assert.Equal(t, fmt.Sprintf("Кодът е подреден.\n\nℹ️ От „analyze.go“ прочетох само редове 1–%d от 501 — до края не стигнах в този отговор. "+
		"За целия файл натисни „Анализ“: той го чете на части.", second.EndLine), answer)
}

func TestAttachmentReport(t *testing.T) {
	read := func(cut bool, spans ...[2]int) *turnState {
		_, turn := withTurn(t.Context(), "s", false)
		for _, s := range spans {
			turn.noteAttachmentRead("a.go", s[0], s[1], 501, cut)
		}
		return turn
	}
	assert.Empty(t, read(false, [2]int{1, 200}).attachmentReport(), "the model chose to stop: nothing is said")
	assert.Empty(t, read(true, [2]int{1, 300}, [2]int{301, 501}).attachmentReport(), "all of it was read")
	assert.Contains(t, read(true, [2]int{1, 200}, [2]int{150, 327}).attachmentReport(), "прочетох само редове 1–327 от 501")
	assert.Contains(t, read(true, [2]int{1, 200}, [2]int{300, 300}).attachmentReport(), "прочетох само редове 1–200 и 300 от 501")
	assert.Contains(t, read(true, [2]int{5, 4}).attachmentReport(), "„a.go“ (501 реда) не се събра в разговора и не го прочетох")

	given := read(true, [2]int{1, 200})
	given.setWholeFile("a.go")
	assert.Empty(t, given.attachmentReport(), "the note carried it in parts")
	analysed := read(true, [2]int{1, 200})
	analysed.setMode(ModeAnalyze)
	assert.Empty(t, analysed.attachmentReport(), "the button has the file already")

	_, leftover := withTurn(t.Context(), "s", false)
	leftover.noteAttachmentRead("a.go", 1, 120, 501, false)
	leftover.noteLeftoverReads([]openai.ToolCall{{Function: openai.FunctionCall{Name: readAttachmentTool, Arguments: `{"name":"a.go","start_line":121}`}}})
	assert.Contains(t, leftover.attachmentReport(), "прочетох само редове 1–120 от 501")

	_, other := withTurn(t.Context(), "s", false)
	other.noteAttachmentRead("a.go", 1, 120, 501, false)
	other.noteLeftoverReads([]openai.ToolCall{{Function: openai.FunctionCall{Name: writeFileTool, Arguments: `{"name":"a.go"}`}}})
	assert.Empty(t, other.attachmentReport(), "a call of another tool is no reading")

	var none *turnState
	assert.Empty(t, none.attachmentReport())
}

func TestFitAttachmentReadRefusesWhatIsNoReading(t *testing.T) {
	for _, res := range []interface{}{nil, "text", map[string]interface{}{"matches": []string{}}, map[string]interface{}{"content": "", "start_line": 1, "total_lines": 3}} {
		_, _, ok := fitAttachmentRead(res, 1000)
		assert.False(t, ok, "%v", res)
	}
	reading := map[string]interface{}{"content": "   1| " + strings.Repeat("x", 4000) + "\n   2| y", "start_line": 1, "total_lines": 2, "name": "a"}
	_, _, ok := fitAttachmentRead(reading, 100)
	assert.False(t, ok, "not even one line fits")
}
