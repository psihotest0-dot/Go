package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent/passport"
	"go-monolith/internal/attachments"
)

// shopFile is a program the prompt does not show: vip_discount at line 101, save_report at 203.
func shopFile() string {
	var b strings.Builder
	line := 0
	add := func(text string) { line++; b.WriteString(text + "\n") }
	for line < 100 {
		add(fmt.Sprintf("step_%03d = %d  # a line that only fills the file", line+1, line+1))
	}
	add("def vip_discount(price):")
	add("    return price * 0.7")
	for line < 201 {
		add(fmt.Sprintf("step_%03d = %d  # a line that only fills the file", line+1, line+1))
	}
	add("# Writes the rows.")
	add("def save_report(rows):")
	add("    with open('report.json', 'w') as f:")
	add("        json.dump(rows, f)")
	for line < 400 {
		add(fmt.Sprintf("step_%03d = %d  # a line that only fills the file", line+1, line+1))
	}
	add("print(save_report([]))")
	return b.String()
}

func TestPlaceNames(t *testing.T) {
	attached := []string{"shop.py", "normalize_price.py"}
	words := func(message string) []string {
		var out []string
		for _, n := range placeNames(message, attached) {
			out = append(out, n.word)
		}
		return out
	}
	for message, want := range map[string][]string{
		"А save_report къде записва?":                               {"save_report"},
		"Каква е разликата между loadItems и `prices`?":             {"loadItems", "prices"},
		"what does main() do in shop.py?":                           {"main"},
		"On which line is parse_date defined in the attached file?": {"parse_date"},
		"Как се смята отстъпката за vip клиентите?":                 {"vip"},
		"къде е handler42 в този файл":                              {"handler42"},
		"според книгите как да оправя save_report и vip":            {"save_report"}, // the plain word may be the books' own
		"какво прави normalize_price.py":                            nil,             // the file itself
		"какво мислиш за този Python код":                           nil,
		"What do you think about the discount":                      nil, // every word is a Latin one
		"виж https://a.example/save_report":                         nil,
		"запиши save_report във файл бележки.md":                    nil,
		"Къде пише report.json?":                                    nil,
		"Лили, уморих се днес, как си ти?":                          nil,
		strings.Repeat("дълго ", 60) + " а save_report?":            nil,
	} {
		assert.Equal(t, want, words(message), message)
	}
}

func TestUsesAsk(t *testing.T) {
	for _, m := range []string{"Къде се вика save_report?", "А save_report къде се ползва", "кой използва save_report", "where is save_report used?", "what calls save_report"} {
		assert.True(t, usesAsk.MatchString(m), m)
	}
	for _, m := range []string{"Какво използва save_report?", "А save_report къде записва?", "къде е save_report", "what does save_report do"} {
		assert.False(t, usesAsk.MatchString(m), m)
	}
}

func placeArgs(t *testing.T, calls []openai.ToolCall) []map[string]any {
	t.Helper()
	out := make([]map[string]any, len(calls))
	for i, c := range calls {
		require.Equal(t, readAttachmentTool, c.Function.Name)
		require.NoError(t, json.Unmarshal([]byte(c.Function.Arguments), &out[i]))
	}
	return out
}

func TestPlaceCalls(t *testing.T) {
	shop := attachments.File{Info: attachments.Info{Name: "shop.py"}, Content: shopFile()}
	other := attachments.File{Info: attachments.Info{Name: "main.py"}, Content: "x = 1\nsave_report(rows)\n"}
	hidden := []string{"main.py", "shop.py"}
	calls := func(files []attachments.File, hidden []string, names ...placeName) []map[string]any {
		return placeArgs(t, placeCalls(names, false, files, hidden))
	}
	report, vip := placeName{word: "save_report"}, placeName{word: "vip", plain: true}

	assert.Equal(t, []map[string]any{
		{"name": "shop.py", "find": "save_report"},
		{"name": "shop.py", "start_line": 200.0, "max_lines": 60.0},
	}, calls([]attachments.File{other, shop}, hidden, report), "the file that defines it, from the comment above")
	assert.Equal(t, []map[string]any{{"name": "shop.py", "start_line": 98.0, "max_lines": 60.0}},
		calls([]attachments.File{shop}, hidden, vip), "one line has it: no list of lines")
	assert.Equal(t, []map[string]any{{"name": "main.py", "start_line": 1.0, "max_lines": 60.0}},
		calls([]attachments.File{other}, hidden, report), "used, not defined: the lines above it too")
	assert.Len(t, calls([]attachments.File{shop}, hidden, vip, report, placeName{word: "step_001"}), 3, "two places at most")

	where := func(name placeName) []map[string]any {
		return placeArgs(t, placeCalls([]placeName{name}, true, []attachments.File{shop}, hidden))
	}
	assert.Equal(t, 381.0, where(report)[1]["start_line"], "where it is used: line 401 and what is above it")
	assert.Equal(t, []map[string]any{{"name": "shop.py", "find": "vip_discount"}, {"name": "shop.py", "start_line": 98.0, "max_lines": 60.0}},
		where(placeName{word: "vip_discount"}), "never used: the list shows its one line")

	assert.Empty(t, calls([]attachments.File{shop}, nil, report), "the prompt shows the file")
	assert.Empty(t, calls([]attachments.File{{Info: attachments.Info{Name: "a.py"}, Content: "def save_report(r):"}, other}, []string{"main.py"}, report), "defined in the file the prompt shows")
	assert.Empty(t, calls([]attachments.File{shop}, hidden, placeName{word: "save_rep"}), "a part of a name is another name")
	assert.Empty(t, calls([]attachments.File{shop}, hidden, placeName{word: "line", plain: true}), "a word on every line is no place")
}

func TestThePlaceIsReadBeforeTheModelIsAsked(t *testing.T) {
	e := newAttachmentEnv(t)
	e.attach(t, e.userID, "place", "shop.py", shopFile())
	model := analysisModel(t, docTopic{})
	sendMessage(t, analysisOrchestrator(t, e, model), e.userID, "place", "А save_report къде записва?")

	require.NotEmpty(t, model.Requests)
	sent := model.Requests[0]
	assert.Nil(t, sent.ToolChoice, "nothing is forced after the place")
	var read strings.Builder
	for _, m := range sent.Messages {
		if m.Role == openai.ChatMessageRoleTool {
			read.WriteString(m.Content)
		}
	}
	assert.Contains(t, read.String(), "report.json")
	assert.Contains(t, read.String(), "\"line\":401", "where else it is used")

	// A check of one place is not a reading of the whole file in parts.
	e.attach(t, e.userID, "place2", "huge.go", bigFile())
	model = analysisModel(t, docTopic{})
	sendMessage(t, analysisOrchestrator(t, e, model), e.userID, "place2", "провери handler42 в кода за грешки")
	require.NotEmpty(t, model.Requests)
	assert.Empty(t, model.parts)
	assert.Nil(t, model.Requests[0].ToolChoice)
}

func TestAPlaceIsLookedForOnlyInAnAttachedFile(t *testing.T) {
	e := newAttachmentEnv(t)
	o := orchestratorWith(t, e, answeringModel())
	assert.Empty(t, o.attachmentPlaceCalls(context.Background(), e.userID, "none", "А save_report къде записва?", nil, nil))
	assert.Empty(t, o.attachmentPlaceCalls(context.Background(), e.userID, "none", "А save_report къде записва?", []string{"shop.py"}, []string{"shop.py"}),
		"a file that is gone is no error of the turn")
}

// contractText is a document the prompt does not show: the days of leave are in article 90.
func contractText() string {
	var b strings.Builder
	b.WriteString("ТРУДОВ ДОГОВОР\n")
	for n := 1; n <= 95; n++ {
		text := "Служителят спазва вътрешните правила на предприятието и пази инструмента, а при смяна предава машината почистена и писмено."
		switch n {
		case 90:
			text = "Платеният годишен отпуск е 28 работни дни."
		case 95:
			text = "Подписан в два екземпляра."
		}
		fmt.Fprintf(&b, "Чл. %d. %s\n", n, text)
	}
	return b.String()
}

func TestALongDocumentIsReadWhereTheAnswerIs(t *testing.T) {
	e := newAttachmentEnv(t)
	e.attach(t, e.userID, "s", "dogovor.txt", contractText())
	o := orchestratorWith(t, e, answeringModel())
	names := []string{"dogovor.txt"}
	calls := func(message string) []openai.ToolCall {
		return o.attachmentQuestionCall(context.Background(), e.userID, "s", message, names, names)
	}
	assert.Equal(t, []map[string]any{{"name": "dogovor.txt", "question": "Колко дни отпуск имам?"}}, placeArgs(t, calls("Колко дни отпуск имам?")))
	assert.Equal(t, []map[string]any{{"name": "dogovor.txt", "question": "колко дни е отпускът?"}},
		placeArgs(t, calls("Според dogovor.txt колко дни е отпускът?")), "its name is no word of the question")
	assert.Equal(t, []map[string]any{{"name": "dogovor.txt", "start_line": float64(96 - endOfFileLines + 1)}}, placeArgs(t, calls("Какво пише накрая?")))

	assert.Empty(t, calls("Обобщи файла"), "all of it is read in parts")
	assert.Empty(t, calls("обобщи го"))
	assert.Empty(t, calls("Провери документа за правописни грешки"))
	assert.Len(t, calls("Провери колко дни отпуск имам"), 1, "one thing in it")
	for _, m := range []string{"Как ти се струва?", "как го намираш", "Харесва ли ти?", "How do you like it?"} {
		assert.Empty(t, calls(m), m)
	}
	assert.Empty(t, calls("Провери файла: кои членове имат грешки?"), "the whole file in parts")
	assert.Empty(t, calls("Какво пише в него?"), "no word of it names a place")
	assert.Empty(t, calls("Как от всички книги ще го анализираш, има ли грешки?"), "the road of the button")
	assert.Equal(t, []map[string]any{{"name": "dogovor.txt", "question": "Колко дни отпуск имам?"}},
		placeArgs(t, calls("Колко дни отпуск имам?\n\n"+aboutFileNote("", []promptFile{{Name: names[0], Text: "Отпуск 20 дни"}}))), "our notes are no words of his")
	long := placeArgs(t, calls("Колко дни отпуск имам, "+strings.Repeat("ако работя и в събота ", 12)))
	require.Len(t, long, 1)
	assert.Len(t, []rune(long[0]["question"].(string)), maxFindRunes)
	e.attach(t, e.userID, "short", "dogovor.txt", strings.Repeat(strings.Repeat("дълъг ред ", 400)+"\n", 12))
	assert.Equal(t, 1.0, placeArgs(t, o.attachmentQuestionCall(context.Background(), e.userID, "short", "Какво пише накрая?", names, names))[0]["start_line"],
		"fewer lines than the end takes")
	assert.Empty(t, calls("Запиши в бележки.md колко дни отпуск имам"), "that is a write")
	assert.Empty(t, calls("Колко дни отпуск имам? "+strings.Repeat("Дълъг разказ за работата ми. ", 60)))
	assert.Empty(t, o.attachmentQuestionCall(context.Background(), e.userID, "s", "Колко дни отпуск имам?", nil, names), "the prompt shows the file")
	assert.Empty(t, o.attachmentQuestionCall(context.Background(), e.userID, "s", "Колко дни отпуск имам?", []string{"other.txt"}, names), "another file is the hidden one")
	assert.Empty(t, o.attachmentQuestionCall(context.Background(), e.userID, "none", "Колко дни отпуск имам?", names, names), "a file that is gone is no error of the turn")
}

func TestIsDocument(t *testing.T) {
	for _, name := range []string{"dogovor.txt", "Отчет.PDF", "писмо.docx", "снимка.png.txt", "бележки.md", "ceni.csv", "kniga.epub", "stranica.html"} {
		assert.True(t, isDocument(name), name)
	}
	for _, name := range []string{"main.go", "main.go.txt", "shop.py", "app.js", "config.yaml"} {
		assert.False(t, isDocument(name), name)
	}
}

// The whole turn: the article is before the model when it is first asked, and nothing is forced on it.
func TestTheModelSeesTheArticleOfTheQuestion(t *testing.T) {
	e := newAttachmentEnv(t)
	e.attach(t, e.userID, "s", "dogovor.txt", contractText())
	model := analysisModel(t, docTopic{})
	sendMessage(t, analysisOrchestrator(t, e, model), e.userID, "s", "Според документа колко дни отпуск имам?")
	require.NotEmpty(t, model.Requests)
	assert.Nil(t, model.Requests[0].ToolChoice)
	var read string
	for _, m := range model.Requests[0].Messages {
		if m.Role == openai.ChatMessageRoleTool {
			read += m.Content
		}
	}
	assert.Contains(t, read, "28 работни дни")
	assert.Contains(t, read, "ТРУДОВ ДОГОВОР", "with the beginning: what document it is")
	assert.Contains(t, read, "NOT the whole file")
	assert.NotContains(t, read, "Чл. 40.")

	// A name of a program in a document is a place already: the lines around it are read.
	e.attach(t, e.userID, "spec", "opisanie.txt", strings.Replace(contractText(), "Чл. 50.", "Чл. 50. save_report записва отчета.", 1))
	model = analysisModel(t, docTopic{})
	sendMessage(t, analysisOrchestrator(t, e, model), e.userID, "spec", "Според документа какво прави save_report?")
	require.NotEmpty(t, model.Requests)
	asked := ""
	for _, m := range model.Requests[0].Messages {
		for _, c := range m.ToolCalls {
			asked += c.Function.Arguments
		}
	}
	assert.Contains(t, asked, "start_line")
	assert.NotContains(t, asked, questionArg)

	// A word that asks nothing is not looked for in it.
	model = analysisModel(t, docTopic{})
	sendMessage(t, analysisOrchestrator(t, e, model), e.userID, "s", "жалко")
	require.NotEmpty(t, model.Requests)
	for _, m := range model.Requests[0].Messages {
		assert.NotEqual(t, openai.ChatMessageRoleTool, m.Role)
	}
}

func TestThePartsOfALongDocumentHaveItsBeginningOnce(t *testing.T) {
	e := newAttachmentEnv(t)
	e.attach(t, e.userID, "s", "dogovor.txt", contractText())
	ctx, _ := e.turn("s")
	ctx, way := passport.Start(ctx)
	for question, has := range map[string]string{"Колко дни отпуск имам?": "28 работни дни", "Какъв е този трудов договор?": "Чл. 1."} {
		res, err := e.reg.ExecuteTool(ctx, readAttachmentTool, map[string]interface{}{"name": "dogovor.txt", questionArg: question})
		require.NoError(t, err)
		raw, err := json.Marshal(res)
		require.NoError(t, err)
		assert.Contains(t, string(raw), has, question)
		assert.Equal(t, 1, strings.Count(string(raw), `"content":"ТРУДОВ ДОГОВОР`), question)
	}
	assert.Equal(t, "attachment", way.Steps()[passport.StepPlaces].What)
}
