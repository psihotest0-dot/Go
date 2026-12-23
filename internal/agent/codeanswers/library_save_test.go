package codeanswers

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/api"
	"go-monolith/internal/attachments"
	"go-monolith/internal/llm"
	"go-monolith/internal/proposals"
	"go-monolith/internal/userfiles"
)

// folderAndLibrary are the tools of a turn: the files of the folder and a library that records.
type folderAndLibrary struct {
	files   []userfiles.Info
	off     bool
	added   api.AddedFile
	err     error
	entered []string
}

func (f *folderAndLibrary) ListUserFiles(uuid.UUID) ([]userfiles.Info, error) { return f.files, nil }
func (f *folderAndLibrary) CanFillLibrary() bool                              { return !f.off }

func (f *folderAndLibrary) FileToLibrary(_ context.Context, _ uuid.UUID, name string) (api.AddedFile, error) {
	return f.enter(name)
}

func (f *folderAndLibrary) TextToLibrary(_ context.Context, _ uuid.UUID, name, text string) (api.AddedFile, error) {
	return f.enter(name + "=" + text)
}

func (f *folderAndLibrary) enter(what string) (api.AddedFile, error) {
	if f.err != nil {
		return api.AddedFile{}, f.err
	}
	f.entered = append(f.entered, what)
	return f.added, nil
}

// picksModel is a model that picks the files it is told, and keeps what it was asked.
type picksModel struct {
	llm.MockLLM
	files string
	other string
	err   error
	asked openai.ChatCompletionRequest
	calls int
}

func (m *picksModel) ChatWithJSONSchema(_ context.Context, req openai.ChatCompletionRequest, schema interface{}) (openai.ChatCompletionResponse, error) {
	m.calls++
	m.asked = req
	if _, err := llm.SchemaJSON(schema); err != nil {
		return openai.ChatCompletionResponse{}, err
	}
	b, _ := json.Marshal(map[string]string{"files": m.files, "other": cmp.Or(m.other, "no")})
	return openai.ChatCompletionResponse{Choices: []openai.ChatCompletionChoice{{Message: openai.ChatCompletionMessage{Content: string(b)}}}}, m.err
}

type attachedList []attachments.File

func (l attachedList) List(context.Context, uuid.UUID, string) ([]attachments.Info, error) {
	out := make([]attachments.Info, len(l))
	for i, f := range l {
		out[i] = f.Info
	}
	return out, nil
}

func (l attachedList) Find(_ context.Context, _ uuid.UUID, _, name string) (attachments.File, error) {
	for _, f := range l {
		if f.Name == name {
			return f, nil
		}
	}
	return attachments.File{}, attachments.ErrNotFound
}

var savedAt = time.Date(2026, 12, 23, 18, 0, 0, 0, time.UTC)

func newFolder() *folderAndLibrary {
	return &folderAndLibrary{files: []userfiles.Info{
		{Name: "бюджет за ремонта.csv", Modified: savedAt.Add(-2 * time.Hour)},
		{Name: "План за градината.md", Modified: savedAt},
		{Name: "Кекс на баба.md", Modified: savedAt.Add(-time.Hour)},
	}}
}

func saveIn(a *Answers, before, message string) string {
	return a.librarySaveAnswer(context.Background(), Input{UserID: uuid.New(), SessionID: "s", Message: message, History: answerThen(before, message)})
}

func TestAFileOfTheFolderGoesIntoTheLibraryByTheChat(t *testing.T) {
	tools, model := newFolder(), &picksModel{files: "1"}
	a := &Answers{Tools: tools, LLM: model}

	out := saveIn(a, "Обнових „План за градината.md“.", "Запази го в библиотеката")

	assert.Equal(t, []string{"План за градината.md"}, tools.entered, "the newest file is number 1")
	assert.Contains(t, out, "✅ „План за градината.md“ е в библиотеката")
	assert.Contains(t, out, "остава и в папката ми")
	require.Len(t, model.asked.Messages, 3)
	assert.Contains(t, model.asked.Messages[0].Content, "1. План за градината.md\n2. Кекс на баба.md\n3. бюджет за ремонта.csv\n")
	assert.Equal(t, "Обнових „План за градината.md“.", model.asked.Messages[1].Content, "what „го“ is about")
	assert.Equal(t, "Запази го в библиотеката", model.asked.Messages[2].Content)
}

func TestSeveralFilesGoTogetherAndEachOnce(t *testing.T) {
	tools := newFolder()
	a := &Answers{Tools: tools, LLM: &picksModel{files: "3, 1, 3, 9, 0"}}

	out := saveIn(a, "", "Сложи бюджета и плана в библиотеката")

	assert.Equal(t, []string{"бюджет за ремонта.csv", "План за градината.md"}, tools.entered)
	assert.Equal(t, 2, strings.Count(out, "✅"))
}

func TestNothingGoesInWhenNoFileIsMeant(t *testing.T) {
	for name, model := range map[string]*picksModel{
		"none of them": {files: "0"}, "no number": {files: ""}, "not in the list": {files: "7"}, "the model is away": {files: "1", err: errors.New("away")},
		"the words of the answer": {files: "0", other: "words"},
	} {
		tools := newFolder()
		assert.Empty(t, saveIn(&Answers{Tools: tools, LLM: model}, "Ето рецептата.", "Запази я в библиотеката"), name)
		assert.Empty(t, tools.entered, name)
		assert.Equal(t, 1, model.calls, name)
	}
}

func TestTheModelIsNotAskedForOtherMessages(t *testing.T) {
	long := "Запази го в библиотеката " + strings.Repeat("и още нещо ", 20)
	for _, message := range []string{"", long, "Какво има в библиотеката?", "Добави в библиотеката https://example.org/a.pdf", "Запази го",
		"Направи файл с пет факта за Сатурн и го сложи в библиотеката"} {
		tools, model := newFolder(), &picksModel{files: "1"}
		assert.Empty(t, saveIn(&Answers{Tools: tools, LLM: model}, "", message), message)
		assert.Zero(t, model.calls, message)
	}
	model := &picksModel{files: "1"}
	off := newFolder()
	off.off = true
	assert.Empty(t, saveIn(&Answers{Tools: off, LLM: model}, "", "Запази го в библиотеката"), "no library")
	assert.Empty(t, saveIn(&Answers{LLM: model}, "", "Запази го в библиотеката"), "no tools")
	assert.Zero(t, model.calls)
}

func TestWhatTheLibrarySaysIsTold(t *testing.T) {
	for name, c := range map[string]struct {
		added api.AddedFile
		err   error
		want  string
		not   string
	}{
		"the same text":            {added: api.AddedFile{Name: "План за градината.md", Duplicate: true}, want: "„План за градината.md“ вече е в библиотеката, със същия текст.", not: "✅"},
		"the same, another name":   {added: api.AddedFile{Name: "План.md", Duplicate: true}, want: "има същия текст под името „План.md“", not: "✅"},
		"an older text is there":   {added: api.AddedFile{Name: "План (23.12.2026).md", Earlier: "План.md"}, want: "✅ „План (23.12.2026).md“ е в библиотеката – обработва се и след минута-две можеш да питаш за него. Там има и по-стар „План.md“", not: "папката ми"},
		"too large":                {err: fmt.Errorf("x: %w", api.ErrAddTooLarge), want: "Не успях да сложа „План за градината.md“ в библиотеката: файлът е по-голям", not: "✅"},
		"empty":                    {err: api.ErrAddEmpty, want: "файлът е празен", not: "✅"},
		"deleted in the meantime":  {err: userfiles.ErrNotFound, want: "няма го вече в папката", not: "✅"},
		"a failure of the server ": {err: errors.New("disk full"), want: "грешка на сървъра", not: "disk"},
	} {
		tools := newFolder()
		tools.added, tools.err = c.added, c.err
		out := saveIn(&Answers{Tools: tools, LLM: &picksModel{files: "1"}}, "", "Запази плана в библиотеката")
		assert.Contains(t, out, c.want, name)
		assert.NotContains(t, out, c.not, name)
	}
}

// fileDesk is a desk with one new file that waits.
type fileDesk struct {
	fakeDesk
	file string
}

func (d *fileDesk) Pending(context.Context, uuid.UUID) ([]proposals.Proposal, error) {
	if len(d.waiting) == 0 {
		return nil, nil
	}
	return []proposals.Proposal{{ID: 7, FileName: "друг файл.md"}, {ID: 12, FileName: d.file}}, nil
}

func TestToAskForANewFileInTheLibraryIsTheYesForIt(t *testing.T) {
	before := "Подготвих файла.\n\n" + ConfirmLine(one(12))
	tools, model, desk := newFolder(), &picksModel{files: "1"}, &fileDesk{fakeDesk: *newDesk(), file: "Сатурн.md"}
	a := &Answers{Tools: tools, LLM: model, Proposals: desk}

	out := saveIn(a, before, "Запази го в библиотеката")

	assert.Equal(t, []int64{12}, desk.approved)
	assert.Equal(t, []string{"Сатурн.md"}, tools.entered)
	assert.Contains(t, out, "Записах „Сатурн.md“ в папката си. ✅ „Сатурн.md“ е в библиотеката")
	assert.Contains(t, model.asked.Messages[0].Content, "1. Сатурн.md (new, from the answer before the message)\n2. План за градината.md\n")
	assert.Equal(t, "Подготвих файла.", model.asked.Messages[1].Content, "without the line of the code")

	// Another file is meant: the new one keeps waiting.
	tools, desk = newFolder(), &fileDesk{fakeDesk: *newDesk(), file: "Сатурн.md"}
	saveIn(&Answers{Tools: tools, LLM: &picksModel{files: "4"}, Proposals: desk}, before, "Запази бюджета в библиотеката")
	assert.Empty(t, desk.approved)
	assert.Equal(t, []string{"бюджет за ремонта.csv"}, tools.entered)

	// A rule that waits is no file, and a file that could not be saved does not go in.
	tools, model = newFolder(), &picksModel{files: "1"}
	saveIn(&Answers{Tools: tools, LLM: model, Proposals: &fileDesk{fakeDesk: *newDesk()}}, before, "Запази го в библиотеката")
	assert.Equal(t, []string{"План за градината.md"}, tools.entered)
	tools, desk = newFolder(), &fileDesk{fakeDesk: fakeDesk{waiting: map[int64]string{12: "x"}, err: proposals.ErrExpired}, file: "Сатурн.md"}
	assert.Contains(t, saveIn(&Answers{Tools: tools, LLM: &picksModel{files: "1"}, Proposals: desk}, before, "Запази го в библиотеката"), "изтекло")
	assert.Empty(t, tools.entered)

	// A new text for a file that is there is one line of the list, the first.
	model = &picksModel{files: "0"}
	saveIn(&Answers{Tools: newFolder(), LLM: model, Proposals: &fileDesk{fakeDesk: *newDesk(), file: "План за градината.md"}}, before, "Запази го в библиотеката")
	assert.Equal(t, 1, strings.Count(model.asked.Messages[0].Content, "План за градината.md"))
}

func TestAnAttachedTextGoesInAndAnAttachedDocumentIsSentToTheTab(t *testing.T) {
	attached := attachedList{{Info: attachments.Info{Name: "main.py"}, Content: "print(1)"}, {Info: attachments.Info{Name: "договор.PDF"}, Content: "текст"}}
	tools, model := newFolder(), &picksModel{files: "4,5"}
	message := "Сложи прикачените файлове в библиотеката"

	out := (&Answers{Tools: tools, LLM: model}).librarySave(context.Background(), Input{SessionID: "s", Message: message, History: answerThen("", message)}, attached)

	assert.Equal(t, []string{"main.py=print(1)"}, tools.entered)
	assert.Contains(t, out, "✅ „main.py“ е в библиотеката")
	assert.NotContains(t, out, "папката ми")
	assert.Contains(t, out, "„договор.PDF“ е само закачен за този разговор")
	assert.Contains(t, model.asked.Messages[0].Content, "4. main.py (attached to the conversation by the person)\n")

	// What is only attached is not named as a file of the folder.
	message = "Сложи списъка с гостите в библиотеката"
	out = (&Answers{Tools: newFolder(), LLM: &picksModel{files: "0", other: "file"}}).librarySave(context.Background(), Input{SessionID: "s", Message: message, History: answerThen("", message)}, attached)
	assert.Contains(t, out, "• Кекс на баба.md")
	assert.NotContains(t, out, "main.py")
}

func TestWhatIsNotThereIsSaid(t *testing.T) {
	tools := newFolder()
	assert.Equal(t, noBookText, saveIn(&Answers{Tools: tools, LLM: &picksModel{files: "0", other: "book"}}, "", "Добави „Дон Кихот“ в библиотеката"))

	out := saveIn(&Answers{Tools: tools, LLM: &picksModel{files: "0", other: "file"}}, "", "Запази в библиотеката файла „пътуване.md“")
	assert.Contains(t, out, "Нямам такъв файл в папката си")
	assert.Contains(t, out, "• План за градината.md\n• Кекс на баба.md\n• бюджет за ремонта.csv")

	model := &picksModel{files: "0", other: "file"}
	assert.Contains(t, saveIn(&Answers{Tools: &folderAndLibrary{}, LLM: model}, "", "Сложи бележката в библиотеката"), "папката ми е празна")
	assert.Contains(t, model.asked.Messages[0].Content, "Files:\n(none)\n")
	assert.Empty(t, tools.entered)
}

func TestTheOtherHalfOfTheMessageIsNamed(t *testing.T) {
	tools := newFolder()
	out := saveIn(&Answers{Tools: tools, LLM: &picksModel{files: "2"}}, "", "Сложи кекса в библиотеката и ми напомни утре в 9 да го направя")
	assert.Equal(t, []string{"Кекс на баба.md"}, tools.entered)
	assert.Contains(t, out, "Другото — „ми напомни утре в 9 да го направя“ — ми го прати отделно")
	assert.Contains(t, saveIn(&Answers{Tools: tools, LLM: &picksModel{files: "0", other: "book"}}, "", "Добави „Дон Кихот“ в библиотеката и ми напомни утре да го чета"),
		"„ми напомни утре да го чета“")

	for message, want := range map[string]string{
		"Напомни ми утре в 9 да звънна на мама и сложи бележката в библиотеката": "Напомни ми утре в 9 да звънна на мама",
		"Сложи плана в библиотеката ми. После ми кажи кога се сее лукът":         "ми кажи кога се сее лукът",
		"Сложи плана при книгите ми, виж дали е наред с датите":                  "виж дали е наред с датите",
		"Сложи плана и бюджета в библиотеката":                                   "",
		"Запази го в библиотеката при другите книги":                             "",
		"Запази го в библиотеката и ми кажи":                                     "",
		"Запази го в библиотеката и виж пак":                                     "",
		"Запази в библиотеката плана и бюджета за ремонта":                       "",
		"добави и бележката в библиотеката, за да я намирам после":               "",
	} {
		assert.Equal(t, want, besidesLibrary(message), message)
	}
}

func TestHowAFileGoesIntoTheLibrary(t *testing.T) {
	tools, model := newFolder(), &picksModel{files: "1"}
	a := &Answers{Tools: tools, LLM: model}
	assert.Equal(t, howIntoLibraryText, saveIn(a, "", "Как да сложа твой файл в библиотеката?"))
	assert.Zero(t, model.calls)
	assert.Empty(t, tools.entered)
}
