package codeanswers

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/attachments"
	"go-monolith/internal/llm"
	"go-monolith/internal/paperwork"
	"go-monolith/internal/userfiles"
)

// wishModel reads every message as the wish it is told, and the text of a document as the lines first to last.
type wishModel struct {
	llm.MockLLM
	wish        paperWish
	first, last int
	err         error
	asked       []openai.ChatCompletionRequest
}

func (m *wishModel) ChatWithJSONSchema(_ context.Context, req openai.ChatCompletionRequest, schema interface{}) (openai.ChatCompletionResponse, error) {
	m.asked = append(m.asked, req)
	if _, err := llm.SchemaJSON(schema); err != nil {
		return openai.ChatCompletionResponse{}, err
	}
	b, _ := json.Marshal(m.wish)
	if strings.Contains(string(schema.(json.RawMessage)), `"first"`) {
		b, _ = json.Marshal(map[string]int{"first": m.first, "last": m.last})
	}
	return openai.ChatCompletionResponse{Choices: []openai.ChatCompletionChoice{{Message: openai.ChatCompletionMessage{Content: string(b)}}}}, m.err
}

// paperMill writes what it is asked for and keeps it.
type paperMill struct {
	parts   []paperwork.Part
	texts   []string
	to      string
	limit   int64
	made    paperwork.Made
	err     error
	mailed  string
	letter  []string
	copied  []string
	busy    bool
	address string
	subject string
}

func (m *paperMill) Make(_ context.Context, parts []paperwork.Part, to string, maxBytes int64) (paperwork.Made, error) {
	m.parts, m.to, m.limit, m.texts = parts, to, maxBytes, nil
	for _, p := range parts {
		b, err := os.ReadFile(p.File)
		if err != nil {
			return paperwork.Made{}, err
		}
		m.texts = append(m.texts, string(b))
	}
	if m.err != nil {
		return paperwork.Made{}, m.err
	}
	return m.made, os.WriteFile(to, []byte("made"), 0o600)
}

func (m *paperMill) Mail(_ context.Context, files []string, address, subject string) (paperwork.Made, error) {
	m.letter = nil
	for _, file := range files {
		m.letter = append(m.letter, filepath.Base(file))
	}
	m.mailed, m.address, m.subject = m.letter[0], address, subject
	return paperwork.Made{Copied: true}, m.err
}

func (m *paperMill) Copy(_ context.Context, files []string) (paperwork.Made, error) {
	m.copied = nil
	for _, file := range files {
		m.copied = append(m.copied, filepath.Base(file))
	}
	return paperwork.Made{Copied: !m.busy}, m.err
}

const recipeAnswer = "Ето рецептата, слънце:\n\n# Таратор\n- краставица\n- кисело мляко\n\nИскаш ли копър?"

// paperRoom is a person with a contract among the documents and a plan in the folder.
func paperRoom(t *testing.T, wish paperWish) (*Answers, *paperMill, *wishModel, uuid.UUID) {
	t.Helper()
	store, err := userfiles.Open(t.TempDir(), userfiles.Limits{})
	require.NoError(t, err)
	t.Cleanup(func() { store.Close() })
	user := uuid.New()
	_, path, err := store.NewDocument(user, "Договор за наем", ".pdf")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, []byte("contract"), 0o600))
	_, err = store.Create(user, "план.md", "# План")
	require.NoError(t, err)
	mill := &paperMill{made: paperwork.Made{Pages: 2, Bytes: 3 << 19}}
	model := &wishModel{wish: wish, first: 3, last: 5}
	files, err := store.List(user)
	require.NoError(t, err)
	return &Answers{LLM: model, Papers: &PaperDesk{Maker: mill, Files: store}, Tools: &folderAndLibrary{files: files}}, mill, model, user
}

func askPaper(a *Answers, user uuid.UUID, attached attachedFiles, before, message string) string {
	return a.paper(context.Background(), Input{UserID: user, SessionID: "s", Message: message, History: answerThen(before, message)}, attached)
}

func TestTheWordsOfAnAnswerBecomeADocument(t *testing.T) {
	a, mill, model, user := paperRoom(t, paperWish{What: "files", Files: "1", To: "pdf", Turn: "no", Name: "Рецепта за таратор"})

	out := askPaper(a, user, nil, recipeAnswer, "Направи го на PDF")

	assert.Equal(t, []string{"# Таратор\n- краставица\n- кисело мляко"}, mill.texts, "without what she says around it")
	assert.Equal(t, "Рецепта за таратор.pdf", filepath.Base(mill.to))
	assert.Contains(t, out, "✅ Готово: „Рецепта за таратор.pdf“ (2 страници, 1,5 MB).\nТук е: "+mill.to)
	assert.Empty(t, mill.mailed)
	assert.Contains(t, model.asked[0].Messages[0].Content, "1. (no name) (the words of the answer before the message)\n2. Договор за наем.pdf (a document)\n3. план.md (a file of the assistant)\n")

	model.first, model.last = 9, 40
	askPaper(a, user, nil, recipeAnswer, "Направи го на PDF")
	assert.Equal(t, []string{recipeAnswer}, mill.texts, "lines that are not there: all of it")
	assert.Equal(t, "Рецепта за таратор 2.pdf", filepath.Base(mill.to), "nothing is written over")
}

func TestPagesOfADocument(t *testing.T) {
	a, mill, _, user := paperRoom(t, paperWish{What: "files", Files: "2", To: "same", Without: "стр. 3 – 4", Turn: "left", Turned: "all"})

	out := askPaper(a, user, nil, recipeAnswer, "Махни страници 3-4 от договора и го завърти наляво")

	require.Len(t, mill.parts, 1)
	assert.Equal(t, paperwork.Part{File: mill.parts[0].File, Without: "3-4", Turn: 3}, mill.parts[0])
	assert.Equal(t, "Договор за наем 2.pdf", filepath.Base(mill.to))
	assert.Contains(t, out, "Оригиналът си остава, както беше.")
}

func TestALetterIsOpenedAndNotSent(t *testing.T) {
	a, mill, _, user := paperRoom(t, paperWish{What: "files", Files: "2", To: "same", Turn: "no"})

	out := askPaper(a, user, nil, recipeAnswer, "Прати договора по имейл на ivan@example.com")

	assert.Empty(t, mill.to, "it is a PDF already")
	assert.Equal(t, []string{"Договор за наем.pdf", "ivan@example.com", "Договор за наем"}, []string{mill.mailed, mill.address, mill.subject})
	assert.Contains(t, out, "Ctrl+V")
	assert.NotContains(t, strings.ToLower(out), "изпратих")

	a, mill, _, user = paperRoom(t, paperWish{What: "files", Files: "3", To: "same", Turn: "no"})
	out = askPaper(a, user, nil, recipeAnswer, "Прати плана по мейл")
	assert.Equal(t, "план.pdf", mill.mailed, "a text goes as a PDF")
	assert.Contains(t, out, "До кого е, попълни ти.")

	mill.err = errors.New("no browser")
	a.LLM.(*wishModel).wish.Files = "2"
	assert.Contains(t, askPaper(a, user, nil, recipeAnswer, "Прати договора по мейл"), "Писмото не успях да отворя")
}

func TestSeveralFilesBecomeOnePDF(t *testing.T) {
	a, mill, _, user := paperRoom(t, paperWish{What: "files", Files: "3, 2", To: "word", Turn: "no", Name: "Слей плана"})
	out := askPaper(a, user, nil, recipeAnswer, "Слей плана и договора в един Word и ми напомни утре в 9 да го прочета")
	assert.Equal(t, []string{"# План", "contract"}, mill.texts)
	assert.Equal(t, "план и Договор за наем.pdf", filepath.Base(mill.to))
	assert.Contains(t, out, "само в PDF")
	assert.Contains(t, out, "напомни утре в 9 да го прочета“ — ми го прати отделно")

	a, mill, _, user = paperRoom(t, paperWish{What: "files", Files: "3,2", To: "pdf", Keep: "1", Turn: "no"})
	assert.Contains(t, askPaper(a, user, nil, recipeAnswer, "Слей първата страница на плана с договора в PDF"), "едно по едно")
	assert.Empty(t, mill.to)
}

func TestAnAttachedDocumentIsWorkedOnWhileItIsKept(t *testing.T) {
	id := uuid.New()
	attached := attachedList{{Info: attachments.Info{ID: id, Name: "Оферта.pdf"}, Content: "text"}, {Info: attachments.Info{ID: uuid.New(), Name: "бележки.txt"}, Content: "мои"}}
	a, mill, _, user := paperRoom(t, paperWish{What: "files", Files: "2", To: "word", Turn: "no"})

	assert.Contains(t, askPaper(a, user, attached, recipeAnswer, "Направи офертата на Word"), "Закачи го пак")
	require.NoError(t, a.Papers.Files.KeepOriginal(user, id, "Оферта.pdf", []byte("offer")))
	assert.Contains(t, askPaper(a, user, attached, recipeAnswer, "Направи офертата на Word"), "„Оферта.docx“")
	assert.Equal(t, []string{"offer"}, mill.texts)

	a.LLM.(*wishModel).wish.Files = "3"
	askPaper(a, user, attached, recipeAnswer, "Направи бележките на Word")
	assert.Equal(t, []string{"мои"}, mill.texts)
}

func TestItIsTheDocumentThatWasJustMade(t *testing.T) {
	a, mill, model, user := paperRoom(t, paperWish{What: "files", Files: "1", To: "same", Turn: "right"})
	assert.Empty(t, askPaper(a, user, nil, recipeAnswer, "Завърти го надясно"))
	assert.Empty(t, model.asked, "nothing here is a document")
	askPaper(a, user, nil, "✅ Готово: „Договор за наем.pdf“ (2 страници, 1 MB).", "Завърти го надясно")
	require.Len(t, mill.parts, 1)
	assert.Equal(t, 1, mill.parts[0].Turn)
	mill.to = ""
	askPaper(a, user, nil, "Направих ти документа „Договор за наем.pdf“, той е в папка „Документи“.", "Завърти го надясно")
	assert.NotEmpty(t, mill.to, "the model made it and names it")
	assert.Equal(t, []string{"contract"}, mill.texts)
}

func TestTheYesToAFileMakesTheDocumentThatWasAskedWithIt(t *testing.T) {
	a, mill, _, user := paperRoom(t, paperWish{})
	a.PaperKind = func(message string) string {
		if strings.Contains(message, "pdf") {
			return ".pdf"
		}
		return ""
	}
	for _, c := range []struct{ asked, reply, want string }{
		{"Напиши план и го запази като pdf", "да", "план.pdf"},
		{"Напиши план и го запази", "да", ""},
		{"Напиши план и го запази като pdf", "не", ""},
	} {
		mill.to = ""
		a.Proposals = &fakeDesk{waiting: map[int64]string{12: "Нов файл „план.md“"}, file: "план.md"}
		history := append([]openai.ChatCompletionMessage{said("user", "запази го като pdf"), said("assistant", "Добре."), said("user", c.asked)}, proposed(c.reply)[1:]...)
		out := a.proposalYesAnswer(context.Background(), user, "s", c.reply, history)
		if c.want == "" {
			assert.Empty(t, mill.to, c)
			assert.NotContains(t, out, "Готово")
			continue
		}
		assert.Equal(t, c.want, filepath.Base(mill.to))
		assert.Contains(t, out, "✅ Запазено: Нов файл „план.md“\n\n✅ Готово: „план.pdf“")
	}
}

func TestWhatIsNoDocumentGoesToTheModel(t *testing.T) {
	for name, wish := range map[string]paperWish{"still to be written": {What: "new", Files: "0"}, "of the words": {What: "new", Files: "1"}, "something else": {What: "none", Files: "2"}, "no number": {What: "files", Files: "0"}} {
		a, mill, _, user := paperRoom(t, wish)
		assert.Empty(t, askPaper(a, user, nil, recipeAnswer, "Направи ми Word документ с план за гаража"), name)
		assert.Empty(t, mill.to, name)
	}
	a, _, model, user := paperRoom(t, paperWish{What: "files", Files: "1"})
	assert.Empty(t, askPaper(a, user, nil, recipeAnswer, "Как си?"))
	assert.Empty(t, model.asked, "the model is not asked of every message")
	a.Papers = nil
	assert.Empty(t, askPaper(a, user, nil, recipeAnswer, "Направи го на PDF"), "off")

	a, _, _, user = paperRoom(t, paperWish{What: "missing"})
	out := askPaper(a, user, nil, recipeAnswer, "Направи застраховката на PDF")
	assert.Contains(t, out, "Не намирам такъв документ")
	assert.Contains(t, out, a.Papers.Files.DocumentsPath(user))
}

func TestARefusedDocumentIsSaidPlainly(t *testing.T) {
	a, mill, _, user := paperRoom(t, paperWish{What: "files", Files: "2", To: "word", Turn: "no"})
	mill.err = &paperwork.Refusal{Why: paperwork.WhyPassword, Message: "x"}
	assert.Contains(t, askPaper(a, user, nil, recipeAnswer, "Направи договора на Word"), "Не ми я пиши тук")
	mill.err = &paperwork.Refusal{Why: "pages", Message: "Документът има 2 страници."}
	assert.Contains(t, askPaper(a, user, nil, recipeAnswer, "Направи договора на Word"), "Документът има 2 страници. Нищо не е променено.")
	mill.err = errors.New("fell")
	assert.Equal(t, paperFailed, askPaper(a, user, nil, recipeAnswer, "Направи договора на Word"))
}

func TestPaperMeant(t *testing.T) {
	things := []paperSource{{name: "(no name)", where: paperText}, {name: "Мотивационно писмо.docx", where: paperDocument}, {name: "План.pdf", where: paperDocument}, {name: "План.md", where: paperFile}, {name: "скан.pdf", where: paperAttached}}
	for _, c := range []struct {
		message, before string
		picked, want    int
	}{
		{"Запази я като Word", recipeAnswer, 1, 0},
		{"Направи писмото на PDF", recipeAnswer, 1, 1},
		{"Прати го по имейл", "✅ Готово: „План.pdf“ (2 страници).", 3, 2},
		{"Направи го на PDF", "Записах го в „План.md“.", 0, 3},
		{"Махни страница 2", recipeAnswer, 4, 4},
	} {
		assert.Equal(t, things[c.want:c.want+1], paperMeant(c.message, c.before, things, things[c.picked:c.picked+1]), c.message)
	}
}

func TestPagesSaid(t *testing.T) {
	for said, want := range map[string]string{"": "", "all": "", "2": "2", "стр. 1 – 3, 5": "1-3,5", "last": "last", "last 2": "last 2", "3-last": "3-", "2-": "2-"} {
		pages, ok := pagesSaid(said)
		assert.True(t, ok, said)
		assert.Equal(t, want, pages, said)
	}
	for _, said := range []string{"second last", "even", "none", ","} {
		_, ok := pagesSaid(said)
		assert.False(t, ok, said)
	}
}

func TestThePagesThatGoDecideWhatStays(t *testing.T) {
	a, mill, model, user := paperRoom(t, paperWish{What: "files", Files: "2", To: "same", Keep: "1,3", Without: "2", Turn: "no"})
	askPaper(a, user, nil, recipeAnswer, "Махни страница 2 от договора")
	assert.Equal(t, "|2", mill.parts[0].Pages+"|"+mill.parts[0].Without)
	askPaper(a, user, nil, recipeAnswer, "Остави страници 1 и 3 от договора без 2")
	assert.Equal(t, "1,3|2", mill.parts[0].Pages+"|"+mill.parts[0].Without)

	mill.to, model.wish.Without = "", "even"
	assert.Contains(t, askPaper(a, user, nil, recipeAnswer, "Махни четните страници от договора"), "Напиши ми ги с номера")
	assert.Empty(t, mill.to, "never a copy that is said to be changed")
}

func TestAFileIsCopiedUnderTheNameThePersonKnows(t *testing.T) {
	id := uuid.New()
	attached := attachedList{{Info: attachments.Info{ID: id, Name: "Оферта.PDF"}, Content: "text"}}
	a, mill, model, user := paperRoom(t, paperWish{What: "files", Files: "2", To: "same", Turn: "no"})
	require.NoError(t, a.Papers.Files.KeepOriginal(user, id, "Оферта.PDF", []byte("offer")))

	out := askPaper(a, user, attached, recipeAnswer, "Копирай ми офертата")
	assert.Equal(t, []string{"Оферта.pdf"}, mill.copied, "not the number it is kept under")
	assert.Contains(t, out, "📋 Копирах „Оферта.PDF“")
	assert.Contains(t, out, "Ctrl+V или десен бутон")
	assert.Empty(t, mill.to, "as it is")
	assert.Empty(t, mill.mailed)
	assert.Contains(t, model.asked[0].Messages[0].Content, "копирай ми го")

	mill.copied = nil
	askPaper(a, user, attached, out, "Копирай го пак")
	assert.Equal(t, []string{"Оферта.pdf"}, mill.copied)

	model.wish.To = "word"
	out = askPaper(a, user, attached, recipeAnswer, "Копирай ми офертата като Word")
	assert.Equal(t, []string{"Оферта.docx"}, mill.copied)
	assert.Contains(t, out, "✅ Готово: „Оферта.docx“")

	mill.busy, model.wish.To = true, "same"
	out = askPaper(a, user, attached, recipeAnswer, "Копирай ми офертата")
	assert.Contains(t, out, "Не успях да копирам „Оферта.PDF“")
	assert.NotContains(t, out, "📋")
}

func TestWhatIsNoFileIsNotCopied(t *testing.T) {
	a, mill, model, user := paperRoom(t, paperWish{What: "files", Files: "2", To: "same", Turn: "no"})
	for _, m := range []string{"Копирай ми го", "Копирай рецептата", "Копирай договора в нов файл", "Как да копирам договора?"} {
		assert.Empty(t, askPaper(a, user, nil, recipeAnswer, m), m)
	}
	assert.Empty(t, model.asked)
	assert.Empty(t, mill.copied)
}

func TestSmallerThan(t *testing.T) {
	assert.EqualValues(t, 5<<20, smallerThan("смали го под 5 MB", 40<<20))
	assert.EqualValues(t, 300<<10, smallerThan("до 300 кб", 40<<20))
	assert.EqualValues(t, 2<<20, smallerThan("смали го", 4<<20))
	assert.EqualValues(t, mailPictures, smallerThan("смали го", 90<<20))
}

// inChat asks as askPaper does, in a turn of the Telegram bot; papers are the names of the files that go there.
func inChat(a *Answers, user uuid.UUID, attached attachedFiles, before, message string) (answer string, papers []string) {
	ctx, taken := WithPaperTray(context.Background())
	answer = a.paper(ctx, Input{UserID: user, SessionID: "tg-1", Message: message, History: answerThen(before, message)}, attached)
	for _, p := range taken() {
		papers = append(papers, p.Name)
	}
	return answer, papers
}

func TestInTelegramTheDocumentGoesToTheChat(t *testing.T) {
	a, _, model, user := paperRoom(t, paperWish{What: "files", Files: "1", To: "pdf", Turn: "no", Name: "Таратор"})
	out, papers := inChat(a, user, nil, recipeAnswer, "Направи го на PDF")
	assert.Contains(t, out, "✅ Готово: „Таратор.pdf“")
	assert.Equal(t, []string{"Таратор.pdf"}, papers)
	assert.NotContains(t, model.asked[0].Messages[0].Content, "прати ми го", "the words it was measured with")

	out, papers = inChat(a, user, nil, recipeAnswer, "Прати ми го като PDF")
	assert.Equal(t, []string{"Таратор 2.pdf"}, papers, "once")
	assert.NotContains(t, out, "📎")

	a, mill, model, user := paperRoom(t, paperWish{What: "files", Files: "2", To: "same", Turn: "no"})
	out, papers = inChat(a, user, nil, recipeAnswer, "Прати ми договора")
	assert.Equal(t, "📎 Пращам ти „Договор за наем.pdf“ в Telegram.", out)
	assert.Equal(t, []string{"Договор за наем.pdf"}, papers)
	assert.Contains(t, model.asked[0].Messages[0].Content, "прати ми го")

	model.wish.Files = "3"
	_, papers = inChat(a, user, nil, recipeAnswer, "Прати ми плана")
	assert.Equal(t, []string{"план.md"}, papers, "a text goes as it is")
	assert.Empty(t, mill.to)
	model.wish.To = "pdf"
	_, papers = inChat(a, user, nil, recipeAnswer, "Прати ми плана на PDF")
	assert.Equal(t, []string{"план.pdf"}, papers)

	model.wish = paperWish{What: "files", Files: "1", To: "same", Turn: "no"}
	_, papers = inChat(a, user, nil, "✅ Готово: „Договор за наем.pdf“ (2 страници, 1 MB).", "Прати ми го")
	assert.Equal(t, []string{"Договор за наем.pdf"}, papers)
	_, papers = inChat(a, user, nil, "📎 Пращам ти „Договор за наем.pdf“ в Telegram.", "Прати ми го пак")
	assert.Equal(t, []string{"Договор за наем.pdf"}, papers)
}

func TestAnAttachedDocumentGoesBackAsItIs(t *testing.T) {
	id := uuid.New()
	attached := attachedList{{Info: attachments.Info{ID: id, Name: "снимка.jpg"}, Content: "text"}}
	a, mill, _, user := paperRoom(t, paperWish{What: "files", Files: "2", To: "same", Turn: "no"})
	require.NoError(t, a.Papers.Files.KeepOriginal(user, id, "снимка.jpg", []byte("picture")))
	_, papers := inChat(a, user, attached, recipeAnswer, "Прати ми снимката като файл")
	assert.Equal(t, []string{"снимка.jpg"}, papers)
	assert.Empty(t, mill.to, "not made into a PDF")
}

func TestWhatIsNoFileIsNotSent(t *testing.T) {
	a, _, model, user := paperRoom(t, paperWish{What: "files", Files: "2", To: "same", Turn: "no"})
	for _, m := range []string{"Прати ми виц", "Прати ми го", "Прати ми целувка"} {
		out, papers := inChat(a, user, nil, recipeAnswer, m)
		assert.Empty(t, out, m)
		assert.Empty(t, papers, m)
	}
	assert.Empty(t, model.asked)
}

func TestFromTheAppItIsSentOnlyWhenTelegramIsNamed(t *testing.T) {
	a, _, model, user := paperRoom(t, paperWish{What: "files", Files: "2", To: "same", Turn: "no"})
	assert.Empty(t, askPaper(a, user, nil, recipeAnswer, "Прати ми договора"))
	assert.Empty(t, model.asked)
	out := askPaper(a, user, nil, recipeAnswer, "Прати ми договора в Telegram")
	assert.Contains(t, out, "нямам връзка")
	assert.Contains(t, out, a.Papers.Files.DocumentsPath(user))

	var sent []string
	var fails error
	a.Papers.ToChat = func(_ context.Context, to uuid.UUID, name, path string) error {
		assert.Equal(t, user, to)
		assert.FileExists(t, path)
		sent = append(sent, name)
		return fails
	}
	assert.Equal(t, "📎 Пратих ти „Договор за наем.pdf“ в Telegram.", askPaper(a, user, nil, recipeAnswer, "Прати ми договора в Telegram"))
	model.wish.To = "word"
	out = askPaper(a, user, nil, recipeAnswer, "Прати ми договора на Word в Телеграм")
	assert.Contains(t, out, "✅ Готово: „Договор за наем.docx“")
	assert.Contains(t, out, "📎 Пратих ти „Договор за наем.docx“ в Telegram.")
	assert.Equal(t, []string{"Договор за наем.pdf", "Договор за наем.docx"}, sent)

	fails, model.wish.To = ErrPaperTooBig, "same"
	out = askPaper(a, user, nil, recipeAnswer, "Прати ми договора в Telegram")
	assert.Contains(t, out, "над 50 MB")
	assert.NotContains(t, out, "Пратих")
}

func TestSeveralFilesAreSentEachByItself(t *testing.T) {
	const before = "✅ Готово: „Договор за наем.pdf“ (2 страници, 1 MB)."
	wish := paperWish{What: "files", Files: "1,2", To: "same", Turn: "no"}

	a, mill, _, user := paperRoom(t, wish) // the two are as new as each other: either may be the first
	out, papers := inChat(a, user, nil, before, "Изпрати ги по емайл")
	assert.ElementsMatch(t, []string{"Договор за наем.pdf", "план.pdf"}, mill.letter, "a text goes as a PDF")
	assert.Contains(t, mill.subject, " и ")
	assert.Contains(t, out, "✅ Готово: „план.pdf“")
	assert.Contains(t, out, "Копирани са „")
	assert.Equal(t, []string{"план.pdf"}, papers, "what is made in a turn of the bot goes there too")

	a, mill, _, user = paperRoom(t, wish)
	out, papers = inChat(a, user, nil, before, "Прати ми ги")
	assert.ElementsMatch(t, []string{"Договор за наем.pdf", "план.md"}, papers)
	assert.Empty(t, mill.to, "nothing is put together")
	assert.Contains(t, out, "📎 Пращам ти „Договор за наем.pdf“ в Telegram.")
	assert.Contains(t, out, "📎 Пращам ти „план.md“ в Telegram.")

	_, papers = inChat(a, user, nil, before, "Слей ги и ми ги прати")
	require.Len(t, papers, 1)
	assert.Contains(t, papers[0], " и ")

	wish.To = "word"
	a, _, _, user = paperRoom(t, wish)
	out, papers = inChat(a, user, nil, before, "Прати ми ги на Word")
	assert.ElementsMatch(t, []string{"Договор за наем.docx", "план.docx"}, papers, "each once")
	assert.NotContains(t, out, "📎")

	a, mill, _, user = paperRoom(t, wish)
	mill.err = errors.New("fell")
	out, papers = inChat(a, user, nil, before, "Прати ми ги на Word")
	assert.Empty(t, papers)
	assert.Contains(t, out, "„Договор за наем.pdf“: Не успях")
	assert.Contains(t, out, "„план.md“: Не успях")
}

func TestTheSubjectOfALetterSaysEachNameOnce(t *testing.T) {
	files := []ChatPaper{{Name: "сметки.pdf"}, {Name: "сметки.docx"}, {Name: "план.pdf"}, {Name: "писмо.pdf"}}
	assert.Equal(t, "сметки", mailSubject(files[:2]))
	assert.Equal(t, "сметки и план", mailSubject(files[:3]))
	assert.Equal(t, "сметки и още", mailSubject(files))
}

func TestThemAreTheFilesOfTheAnswerBefore(t *testing.T) {
	things := []paperSource{{name: "(no name)", where: paperText}, {name: "Договор 2.pdf", where: paperDocument}, {name: "Договор.pdf", where: paperDocument}, {name: "План.docx", where: paperDocument}}
	const before = "📎 Пращам ти „Договор.pdf“ в Telegram.\n📎 Пращам ти „План.docx“ в Telegram."
	assert.Equal(t, things[2:], paperMeant("Изпрати ги по емайл", before, things, things[1:]))
	assert.Equal(t, things[1:], paperMeant("Изпрати ги по емайл", "📎 Пращам ти „Договор.pdf“ в Telegram.", things, things[1:]), "one file is not them")
	assert.Empty(t, paperMeant("Изпрати ги по емайл", before, things, nil), "nothing was asked for")
	assert.Equal(t, things[1:3], paperMeant("Изпрати ги, но без плана", before, things, things[1:3]), "a file is named")
}
