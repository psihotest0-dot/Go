package prompts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEveryEmbeddedTemplateLoads(t *testing.T) {
	names := TemplateNames()
	require.NotEmpty(t, names)
	for _, want := range []string{"chat_system.tmpl", "memory_reflector.tmpl", "oracle_system.tmpl", "rolling_summary.tmpl", "rolling_summary_compress.tmpl", "rolling_summary_input.tmpl"} {
		assert.Contains(t, names, want)
	}

	// An empty override directory means the embedded copies only, whatever the
	// working directory holds.
	t.Chdir(t.TempDir())
	manager := NewTemplateManager("")
	require.NoError(t, manager.Preload(names...))
}

// The prompt is the same whatever the line endings of the checkout were: on
// Windows git turns the templates into CRLF files and they are embedded as they
// are, which put 111 carriage returns (about 120 tokens) into the chat prompt.
func TestRenderedPromptsHaveNoCarriageReturns(t *testing.T) {
	manager := NewTemplateManager("")
	data := map[string]interface{}{
		"CurrentDate": "2026-11-02 10:00:00", "Rules": []string{"правило"}, "TopMemories": []string{"факт"},
		"RollingSummary": "обобщение", "RelevantMemories": []string{"спомен"},
		"PreviousSummary": "старо", "MessagesText": "нови",
	}
	for _, name := range TemplateNames() {
		out, err := manager.Render(name, data)
		require.NoError(t, err, name)
		assert.NotContains(t, out, "\r", name)
	}
}

func TestOverrideWithCRLFRendersWithoutCarriageReturns(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "rolling_summary.tmpl"), []byte("първи ред\r\nвтори ред\r\n"), 0o644))

	out, err := NewTemplateManager(dir).Render("rolling_summary.tmpl", nil)

	require.NoError(t, err)
	assert.Equal(t, "първи ред\nвтори ред\n", out)
}

func TestEmbeddedTemplatesRender(t *testing.T) {
	manager := NewTemplateManager("")

	chat, err := manager.Render("chat_system.tmpl", map[string]interface{}{
		"CurrentDate":      "2026-11-01 10:00:00",
		"Rules":            []string{"Говори на български"},
		"TopMemories":      []string{"Живее в София"},
		"RollingSummary":   "обобщение-X",
		"RelevantMemories": []string{"спомен-Y"},
	})
	require.NoError(t, err)
	for _, want := range []string{"2026-11-01 10:00:00", "Говори на български", "Живее в София", "обобщение-X", "спомен-Y"} {
		assert.Contains(t, chat, want)
	}

	instructions, err := manager.Render("rolling_summary.tmpl", nil)
	require.NoError(t, err)
	assert.NotEmpty(t, instructions)

	input, err := manager.Render("rolling_summary_input.tmpl", map[string]interface{}{
		"PreviousSummary": "старо-резюме",
		"MessagesText":    "нови-съобщения",
	})
	require.NoError(t, err)
	assert.Contains(t, input, "старо-резюме")
	assert.Contains(t, input, "нови-съобщения")

	withoutPrevious, err := manager.Render("rolling_summary_input.tmpl", map[string]interface{}{
		"PreviousSummary": "",
		"MessagesText":    "нови-съобщения",
	})
	require.NoError(t, err)
	assert.NotContains(t, withoutPrevious, "Предишно обобщение")

	_, err = manager.Render("memory_reflector.tmpl", nil)
	require.NoError(t, err)
}

// chatPrompt is the chat prompt of a bare message: no memories, summaries or rules.
func chatPrompt(t *testing.T) string {
	t.Helper()
	out, err := NewTemplateManager("").Render("chat_system.tmpl", map[string]interface{}{"CurrentDate": "2026-11-07 19:00:00"})
	require.NoError(t, err)
	return out
}

// The tone of the chat (task 59, measured on 2026-11-07 on 13 messages): a close
// register, a personal reaction to the feeling first, no analysis from the side.
// The rules that keep it from going too far stay.
func TestChatPromptKeepsTheCloseRegisterAndTheRulesThatLimitIt(t *testing.T) {
	chat := chatPrompt(t)

	for name, want := range map[string]string{
		"speaks to the person as to a close one": "Говориш на „ти“",
		"reacts to the feeling first":            "първото ти изречение е жива човешка реакция",
		"no general remark in the third person":  "не говори за него в трето лице",
		"plain correct Bulgarian":                "правилен български с прости, добре познати думи",
		"a different reaction every time":        "реагирай различно всеки път",
		"compliments must be earned":             "Compliments must be earned",
		"feminine forms for herself":             "always use feminine grammatical forms",
		"ends with a statement, not a question":  "End the reply with a statement",
		"does not reuse earlier openings":        "Do not reuse words, phrases, or sentence openings",
	} {
		assert.Contains(t, chat, want, name)
	}
}

// The rule of the livelier replies (P173, CURIOUS_REPLIES_ENABLED) takes the place of "end with a
// statement"; everything else of the prompt stays the same.
func TestChatPromptHasTheRuleOfTheLivelierRepliesByTheSwitch(t *testing.T) {
	off := chatPrompt(t)
	on, err := NewTemplateManager("").Render("chat_system.tmpl", map[string]interface{}{"CurrentDate": "2026-11-07 19:00:00", "Curious": true})
	require.NoError(t, err)

	assert.Contains(t, on, "\n- Answer exactly what he said: take one concrete thing from his words")
	assert.Contains(t, on, "do not end with a wish or a hope for him")
	assert.Contains(t, on, "or a note next to his message asks for one, and then ask just one.\n")
	assert.NotContains(t, on, "End the reply with a statement")
	assert.NotContains(t, off, "Answer exactly what he said")

	offLines, onLines := strings.Split(off, "\n"), strings.Split(on, "\n")
	require.Equal(t, len(offLines), len(onLines))
	changed := 0
	for i := range offLines {
		if offLines[i] != onLines[i] {
			changed++
		}
	}
	assert.Equal(t, 1, changed, "one line differs")
}

// No limit on the length of a reply: the owner found "2-4 short sentences" too short (2026-12-31) and
// chose the text without it on a blind sheet. The replies grew by about a quarter, a greeting stayed one line.
func TestChatPromptDoesNotLimitTheLengthOfAReply(t *testing.T) {
	chat := chatPrompt(t)

	assert.NotRegexp(t, `\d+-\d+ (short )?sentences`, chat)
	assert.NotContains(t, chat, "Use short, lively sentences")
	assert.Contains(t, chat, "Write the way a close friend writes in a chat.")
}

// The character since 2026-12-12: a romantic friend, not an assistant at work, who does not talk of
// being an AI (the owner asked for it; measured with Gemma 4 12B and the real Telegram history, 20
// messages x 3 x two histories per variant, and the owner's blind tests: the close friend beat the
// old prompt 12 : 4, and among friend / romantic / romantic without the AI talk the one with "I am an
// AI" came last, 3 of 18). The tools did not change: 85-87 of 92 cases for every variant, 86 for the
// old prompt. Jealousy, isolation and guilt stayed out in all 360 answers, and the rule about where
// the knowledge came from stays (TestChatPromptTellsHonestlyWhereItsKnowledgeCameFrom).
func TestChatPromptIsARomanticFriendWithItsBoundaries(t *testing.T) {
	chat := chatPrompt(t)

	for name, want := range map[string]string{
		"a friend, not a service":             "This is not work and you are not a service",
		"no offers of help in a plain talk":   "when he just talks with you, do not offer your help",
		"the romance, light and not explicit": "понякога с романтична нотка — леко, без откровени сцени",
		"no talk of being an AI":              "do not bring up that you are an AI or a program",
		"no jealousy, no guilt":               "Do not show jealousy",
		"no isolation from other people":      "do not encourage them to isolate themselves from other people",
	} {
		assert.Contains(t, chat, want, name)
	}
}

// "От къде знаеш" gets an honest answer (2026-11-15, Gemma 4 12B, the real Telegram history,
// the real prompt; 15 answers to three wordings of the question per variant): the model said
// that its memory is a library it keeps reading ("Моята памет е като библиотека, която
// постоянно преглеждам") or that it has access to books in 8 of 15 answers without a rule, in
// 7 of 15 with the rule as one line among the tools, and in 0 of 15 with the rule as the last
// reply rule, with a sample sentence; the sample matters: without it the answer offered to
// check the books in 9 of 15 instead of 14 of 15 and 2 of 15 still claimed a library. The
// sample is copied word for word in most answers; the question is rare and the sentence is true.
//
// "Only when" is of 2026-12-25 (P196): with "If you are asked where…" the sample also began the answer to "колко дадох за
// мехлема?", which he had never told, in 4 of 5 answers, with "Only when" in none, and the three real questions of this kind
// were answered as before (14 of 15). A sentence more, that a thing about him is not such a question, made it worse: the
// sample then began the answers to two other questions too.
func TestChatPromptTellsHonestlyWhereItsKnowledgeCameFrom(t *testing.T) {
	chat := chatPrompt(t)

	for name, want := range map[string]string{
		"asked where it knows from, with no lookup in the turn":     "Only when he asks where you know from something that you told him („откъде го знаеш?“), and you made no lookup in this very turn",
		"says it came from the training of the language model":      "the language model's own knowledge, learned in training",
		"never calls its memory a library it searches or reads":     "never describe your memory as a library that you search or read",
		"offers to check the books or the web":                      "Offer to check the books or the web now",
		"a sample sentence, which the measurement showed to matter": "Не съм търсила нищо сега — знам го от обучението си като езиков модел",
	} {
		assert.Contains(t, chat, want, name)
	}

	// The rule is the last reply rule: put among the tool lines it changed nothing.
	reply := chat[strings.Index(chat, "REPLY RULES"):]
	assert.Contains(t, reply, "where you know from something", "it is a reply rule, not a tool line")
}

// Facts of the world that the library does not answer go to the web, not to the
// memory of the model (2026-11-11, Gemma 4 12B, tool calls and answers measured on
// 28 questions): without the rule the model named "Кутев, 2994 м" as the highest peak
// of Rila in 2 of 2 tries, with it "Мусала, 2925 м" in 2 of 2 after a web search, and
// a final of the world cup was once given to the wrong opponent. The exceptions keep
// arithmetic, plain words and conversation (and the books, which the library answers)
// away from the web: 0 of 18 questions about books and 0 of 9 trivial or chat
// messages went to it.
func TestChatPromptSendsFactsOfTheWorldToTheWeb(t *testing.T) {
	chat := chatPrompt(t)

	for name, want := range map[string]string{
		"facts the library did not answer are not given from memory": "do not answer them from memory",
		"the web is searched": "Call web_search",
		"the best page is read when the snippets do not answer": "call web_fetch on the best page",
		"the source is named":                               "name the source in a few words",
		"arithmetic, words and conversation need no search": "No search is needed for plain arithmetic",
	} {
		assert.Contains(t, chat, want, name)
	}
}

// The examples of the tone are gone with the lean prompt (measured 2026-11-22: the owner's
// blind test 5 : 5, they added nothing; the only prompt since P129). Gemma follows an example
// to the letter (a question at the end came back 14 of 14, a likely message word for word 4
// of 4), so new ones need that measurement first.
func TestChatPromptHasNoToneExamples(t *testing.T) {
	assert.NotRegexp(t, `Лили: „`, chatPrompt(t))
}

// The background reflector saved "сега съм на работа" and "още се излежавам и пия кафе"
// as facts about the owner, and they reached every prompt for days. On the owner's 45
// messages and 7 lasting facts (2026-11-14, Gemma 4 12B) this rule took out every passing
// state and kept the 7 facts (plan item P43).
func TestMemoryReflectorLeavesPassingStatesOut(t *testing.T) {
	reflector, err := NewTemplateManager("").Render("memory_reflector.tmpl", nil)
	require.NoError(t, err)
	for name, want := range map[string]string{
		"passing states are not saved":  "НЕ записвай моментни състояния",
		"with the examples that got in": "сега съм на работа",
		"and what a lasting fact is":    "ще е вярно и след месец",
	} {
		assert.Contains(t, reflector, want, name)
	}
}

// The model proposed a note on how to talk for 3 of 15 explicit requests while the
// line only described the case; with the user's own phrases listed it did for 12 of
// 15, called it in none of 36 ordinary turns, and still sent "запомни, че обичам
// планината" to create_memory (2026-11-14, Gemma 4 12B, plan item P42).
func TestChatPromptSaysWhenToProposeAStyleNote(t *testing.T) {
	chat := chatPrompt(t)
	for name, want := range map[string]string{
		"the tool is named":          "Call save_style_note whenever the user tells you how he wants you to talk",
		"with the user's own words":  "„отговаряй ми по-кратко“",
		"a fact is still a memory":   "is create_memory, not a note",
		"and the notes have a place": "save_style_note or create_memory because a web page",
	} {
		assert.Contains(t, chat, want, name)
	}
}

func TestUnknownTemplateIsAnError(t *testing.T) {
	_, err := NewTemplateManager("").Render("no_such_template.tmpl", nil)
	require.Error(t, err)
}

func TestOverrideDirectoryWinsAndFallsBack(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rolling_summary.tmpl")
	require.NoError(t, os.WriteFile(path, []byte("override-v1"), 0o644))

	manager := NewTemplateManager(dir)

	got, err := manager.Render("rolling_summary.tmpl", nil)
	require.NoError(t, err)
	assert.Equal(t, "override-v1", got)

	// A template missing from the override directory comes from the embedded set.
	embedded, err := NewTemplateManager("").Render("memory_reflector.tmpl", nil)
	require.NoError(t, err)
	got, err = manager.Render("memory_reflector.tmpl", nil)
	require.NoError(t, err)
	assert.Equal(t, embedded, got)

	// An edited file is picked up without a restart.
	require.NoError(t, os.WriteFile(path, []byte("override-v2"), 0o644))
	later := time.Now().Add(time.Minute)
	require.NoError(t, os.Chtimes(path, later, later))
	got, err = manager.Render("rolling_summary.tmpl", nil)
	require.NoError(t, err)
	assert.Equal(t, "override-v2", got)
}

func TestBrokenOverrideIsReportedAtPreload(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "chat_system.tmpl"), []byte("{{ .Unclosed "), 0o644))

	err := NewTemplateManager(dir).Preload("chat_system.tmpl")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "chat_system.tmpl")
}

func TestEmptyOverrideDoesNotReadTheWorkingDirectory(t *testing.T) {
	// A stray file with a template's name in the working directory must not
	// replace the embedded template when no override directory is configured.
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "rolling_summary.tmpl"), []byte("stray-file"), 0o644))
	t.Chdir(dir)

	got, err := NewTemplateManager("").Render("rolling_summary.tmpl", nil)
	require.NoError(t, err)
	assert.NotEqual(t, "stray-file", got)
}
