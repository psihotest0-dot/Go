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
