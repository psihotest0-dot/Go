package codeanswers

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/db"
	"go-monolith/internal/letters"
	"go-monolith/internal/reminders"
)

// letterBox keeps one letter and remembers the ones that were sent.
type letterBox struct {
	waits  *letters.Letter
	last   int64
	taken  bool
	sent   []letters.Letter
	failed error
}

func (b *letterBox) Propose(_ context.Context, _ uuid.UUID, _ string, l letters.Letter) (letters.Letter, error) {
	b.last++
	l.ID = b.last
	b.waits, b.taken = &l, false
	return l, nil
}

func (b *letterBox) Proposed(context.Context, uuid.UUID, string) (*letters.Letter, error) {
	if b.waits == nil || b.taken {
		return nil, nil
	}
	l := *b.waits
	return &l, nil
}

func (b *letterBox) Drop(context.Context, uuid.UUID, int64) error { b.waits = nil; return nil }

func (b *letterBox) Take(_ context.Context, _ uuid.UUID, id int64) (bool, error) {
	if b.waits == nil || b.taken || b.waits.ID != id {
		return false, nil
	}
	b.taken = true
	return true, nil
}

func (b *letterBox) Finish(_ context.Context, _ uuid.UUID, _ int64, status string) error {
	b.taken = status != letters.Waits
	return nil
}

func (b *letterBox) send(_ context.Context, l letters.Letter) error {
	if b.failed != nil {
		return b.failed
	}
	b.sent = append(b.sent, l)
	return nil
}

// letterModel answers the question about a document with wish, and the one about a letter with words.
type letterModel struct {
	*wishModel
	words letterWords
	read  []string
}

func (m *letterModel) ChatWithJSONSchema(ctx context.Context, req openai.ChatCompletionRequest, schema any) (openai.ChatCompletionResponse, error) {
	if !strings.Contains(fmt.Sprintf("%s", schema), `"ask"`) {
		return m.wishModel.ChatWithJSONSchema(ctx, req, schema)
	}
	m.read = append(m.read, req.Messages[0].Content)
	content, err := json.Marshal(m.words)
	return openai.ChatCompletionResponse{Choices: []openai.ChatCompletionChoice{{Message: openai.ChatCompletionMessage{Content: string(content)}}}}, err
}

// letterTalk is a conversation in which each message follows the answer before it, as in the agent.
type letterTalk struct {
	a     *Answers
	box   *letterBox
	model *letterModel
	mill  *paperMill
	user  uuid.UUID
	said  string
}

func newLetterTalk(t *testing.T, wish paperWish) *letterTalk {
	t.Helper()
	a, mill, model, user := paperRoom(t, wish)
	c := &letterTalk{a: a, box: &letterBox{}, model: &letterModel{wishModel: model}, mill: mill, user: user, said: "Добро утро."}
	a.LLM = c.model
	a.Letters = &LetterDesk{Store: c.box, Send: c.box.send, From: "me@example.com"}
	return c
}

func (c *letterTalk) says(message string) string {
	in := Input{UserID: c.user, SessionID: "tg-1", Message: message, History: answerThen(c.said, message), Last: &db.Message{Content: c.said}}
	out := c.a.letterAnswer(context.Background(), in)
	if out == "" {
		out = c.a.paper(context.Background(), in, nil)
	}
	if out != "" {
		c.said = out
	}
	return out
}

func oneContract() paperWish { return paperWish{What: "files", Files: "2", To: "same", Turn: "no"} }

func TestALetterGoesOnlyAfterAYesUnderIt(t *testing.T) {
	c := newLetterTalk(t, oneContract())
	shown := c.says("Прати договора по емайл на ivan@example.com")
	assert.Contains(t, shown, "До: ivan@example.com\nТема: Договор за наем\nФайлове: „Договор за наем.pdf“")
	assert.Contains(t, shown, "Здравейте,\n\nизпращам Ви „Договор за наем.pdf“.")
	assert.Regexp(t, regexp.MustCompile(`✉️ Писмо 1 чака: напиши „да“[^\n]*$`), shown)
	assert.Empty(t, c.box.sent)
	assert.Empty(t, c.mill.mailed, "no browser")
	assert.Empty(t, c.model.read, "no model for what is not said")

	assert.Equal(t, "✅ Писмото е пратено до ivan@example.com с „Договор за наем.pdf“. Стои и в „Изпратени“ в Gmail.", c.says("Да, прати го"))
	require.Len(t, c.box.sent, 1)
	c.said = shown
	assert.Contains(t, c.says("да"), "вече не чака")
	assert.Len(t, c.box.sent, 1, "once")

	c.says("Прати договора по имейл на ivan@example.com")
	c.said = "Навън е слънчево."
	assert.Empty(t, c.says("да"), "a yes to something else")
	assert.Len(t, c.box.sent, 1)
}

func TestANoDropsTheLetter(t *testing.T) {
	for _, no := range []string{"не", "Не го пращай", "откажи", "недей"} {
		c := newLetterTalk(t, oneContract())
		shown := c.says("Прати договора на ivan@example.com")
		assert.Equal(t, "🗑 Добре, не го пращам.", c.says(no), no)
		c.said = shown
		c.says("да")
		assert.Empty(t, c.box.sent, no)
	}
}

func TestAnAddressOnlyFromThePerson(t *testing.T) {
	c := newLetterTalk(t, oneContract())
	shown := c.says("Прати договора по имейл на Иван")
	assert.Contains(t, shown, "До: (няма адрес)")
	assert.Contains(t, shown, "✉️ Писмо 1 чака адрес")
	assert.Contains(t, c.says("да"), "Още не знам до кого е")
	assert.Empty(t, c.box.sent)
	assert.Contains(t, c.says("ivan@example.com"), "До: ivan@example.com\n")
	assert.Contains(t, c.says("Сбърках, адресът е ivo@example.com"), "До: ivo@example.com\n")
	assert.Contains(t, c.says("и на maria@example.com"), "До: ivo@example.com, maria@example.com\n")
	assert.Contains(t, c.says("на мен"), "До: me@example.com\n")
	assert.Empty(t, c.model.read)
	c.says("да")
	require.Len(t, c.box.sent, 1)
	assert.Equal(t, "me@example.com", c.box.sent[0].To)

	c = newLetterTalk(t, oneContract())
	assert.Contains(t, c.says("Прати ми договора по имейл"), "До: me@example.com\n")
}

func TestTheLetterIsChangedAndShownAgain(t *testing.T) {
	c := newLetterTalk(t, oneContract())
	c.says("Прати договора на ivan@example.com")
	c.model.words = letterWords{Ask: "letter", Subject: "Наемът", Text: "Здравей, Иване,\n\nето го."}
	shown := c.says("Смени темата на „Наемът“ и го напиши по-кратко")
	assert.Contains(t, shown, "Тема: Наемът\n")
	assert.Contains(t, shown, "ето го.")
	assert.Contains(t, shown, "✉️ Писмо 2 чака")
	assert.Contains(t, c.model.read[0], "Subject: Договор за наем")
	assert.Contains(t, c.says("махни договора"), "Тема: Наемът\n\nЗдравей")
	assert.Contains(t, c.says("Добави и договора"), "Файлове: „Договор за наем.pdf“")

	c.model.words = letterWords{Ask: "other"}
	before := c.box.last
	assert.Empty(t, c.says("Напиши ми виц"))
	assert.Empty(t, c.says("Колко е часът?"))
	assert.Equal(t, before, c.box.last, "the letter is as it was")
}

func TestALetterOfWordsAlone(t *testing.T) {
	c := newLetterTalk(t, paperWish{What: "new", Files: "0", To: "same", Turn: "no"})
	c.model.words = letterWords{Ask: "letter", Subject: "Закъснение", Text: "Здравейте,\n\nще закъснея."}
	shown := c.says("Напиши имейл на ivan@example.com, че ще закъснея")
	assert.Contains(t, shown, "До: ivan@example.com\nТема: Закъснение\n\nЗдравейте,\n\nще закъснея.\n\n✉️ Писмо 1 чака")
	c.says("да")
	require.Len(t, c.box.sent, 1)
	assert.Empty(t, c.box.sent[0].Files)

	// The words of the answer before are the text, without its marks; the address is from the message before it.
	c = newLetterTalk(t, paperWish{What: "files", Files: "1", To: "same", Turn: "no"})
	c.said = "Ето го:\n\n**Тема:** Молба за отпуск\n\nЗдравейте,\n\nмоля за **два** дни.\n\nДа сменя ли нещо?"
	c.model.first, c.model.last = 3, 7
	shown = c.says("Прати го по имейл")
	assert.Contains(t, shown, "Тема: Молба за отпуск\n\nЗдравейте,\n\nмоля за два дни.\n\n✉️")
	assert.Empty(t, c.mill.to, "no PDF is made of it")
	c.said = "Ето го:\n\n**Тема:** Молба за отпуск\n\nЗдравейте,\n\nмоля за **два** дни.\n\nДа сменя ли нещо?"
	c.model.wish.To = "pdf"
	assert.Contains(t, c.says("Прати го по имейл като PDF"), "Файлове: „")
}

// 2027-01-01: "това" was taken for the attached photo, and without one for the answer before.
func TestTheThisOfALetterIsOfItsText(t *testing.T) {
	c := newLetterTalk(t, paperWish{What: "files", Files: "1", To: "same", Turn: "no"})
	c.model.words = letterWords{Ask: "letter", Subject: "Проба", Text: "Това е проба."}
	assert.Contains(t, c.says("Прати ми мейл че това е проба"), "До: me@example.com\nТема: Проба\n\nТова е проба.\n\n✉️")

	things := []paperSource{{name: "(no name)", where: paperText}, {name: "Договор за наем.pdf", where: paperDocument}}
	for message, want := range map[string]bool{
		"Прати ми мейл че това е проба":                            true,
		"Изпрати имейл на ivan@example.com, че ще закъснея":        true,
		"Прати го на ivan@example.com и кажи, че това е проба":     false,
		"Прати договора на ivan@example.com, че го чака":           false,
		"Прати мейл на ivan@example.com, че му пращам договора":    false,
		"Прати мейл на ivan@example.com, че документите са готови": false,
		"Прати ми го по мейл":                                      false,
	} {
		assert.Equal(t, want, onlySays(message, things), message)
	}
}

func TestAFileNamedInAnOrderForALetterIsInIt(t *testing.T) {
	for _, what := range []string{"new", "none"} {
		c := newLetterTalk(t, paperWish{What: what, Files: "0", To: "same", Turn: "no"})
		c.model.words = letterWords{Ask: "letter", Subject: "Петък", Text: "Ще го подпиша в петък."}
		shown := c.says("Прати договора за наем на ivan@example.com и му кажи, че ще го подпиша в петък")
		assert.Contains(t, shown, "Тема: Договор за наем\nФайлове: „Договор за наем.pdf“")
		assert.Contains(t, shown, "Ще го подпиша в петък.")
	}
	c := newLetterTalk(t, paperWish{What: "new", Files: "0", To: "same", Turn: "no"})
	c.model.words = letterWords{Ask: "letter", Subject: "Договорът", Text: "Кога ще подпишем договора?"}
	assert.NotContains(t, c.says("Напиши имейл на ivan@example.com и питай кога ще подпишем договора"), "Файлове")
}

func TestInGmailTheLetterIsOnlyOpened(t *testing.T) {
	c := newLetterTalk(t, paperWish{What: "files", Files: "2", To: "same", Turn: "no"})
	out := c.says("Отвори договора в Gmail")
	assert.Equal(t, []string{"Договор за наем.pdf"}, c.mill.letter)
	assert.Contains(t, out, "До кого е, попълни ти.")
	assert.Nil(t, c.box.waits, "no letter of hers")

	c.said = "Добро утро."
	c.says("Прати договора на ivan@example.com")
	require.NotNil(t, c.box.waits)
	c.mill.letter = nil
	c.model.wish.Files = "1" // after an answer about a letter its words are no thing to choose
	out = c.says("Отвори го в Gmail")
	assert.Equal(t, []string{"Договор за наем.pdf"}, c.mill.letter)
	assert.Equal(t, "ivan@example.com", c.mill.address)
	assert.Contains(t, out, "Текстът на писмото не се пренася")
	c.says("да")
	assert.Empty(t, c.box.sent, "a yes after it sends nothing")
}

func TestALetterThatDidNotGo(t *testing.T) {
	for _, one := range []struct {
		err   error
		says  string
		waits bool
	}{
		{letters.ErrPassword, "MAIL_APP_PASSWORD", true},
		{letters.ErrAddress, "Адресът не беше приет", true},
		{letters.ErrChanged, "изтрит или променен", true},
		{fmt.Errorf("no net"), "прекъсна", true},
		{fmt.Errorf("%w: broken", letters.ErrUnsure), "не знам дали писмото е тръгнало", false},
	} {
		c := newLetterTalk(t, oneContract())
		c.says("Прати договора на ivan@example.com")
		c.box.failed = one.err
		out := c.says("да")
		assert.Contains(t, out, one.says)
		assert.NotContains(t, out, "✅")
		c.box.failed = nil
		c.says("да")
		assert.Len(t, c.box.sent, map[bool]int{true: 1, false: 0}[one.waits], "%v", one.err)
	}
}

func TestAYesAfterAReminderAsksForTheLetterAgain(t *testing.T) {
	c := newLetterTalk(t, oneContract())
	shown := c.says("Прати договора на ivan@example.com")
	in := Input{UserID: c.user, SessionID: "tg-1", Message: "да", Last: &db.Message{Content: shown}, History: []openai.ChatCompletionMessage{
		{Role: openai.ChatMessageRoleAssistant, Content: shown},
		{Role: openai.ChatMessageRoleAssistant, Content: "⏰ Напомняне: хапчето\n" + ToolLogNoteHead + reminders.SentLog},
		{Role: openai.ChatMessageRoleUser, Content: "да"},
	}}
	out := c.a.letterAnswer(context.Background(), in)
	assert.Contains(t, out, "питам пак")
	assert.Contains(t, out, "✉️ Писмо 1 чака")
	assert.Empty(t, c.box.sent)
}

func TestTheLineOfALetterIsNotShownToTheModel(t *testing.T) {
	l := letters.Letter{ID: 4, To: "ivan@example.com", Subject: "а", Body: "б"}
	assert.NotContains(t, WithoutLetterLine(letterShown(l)), "чака")
	l.To = ""
	assert.NotContains(t, WithoutLetterLine(letterShown(l)), "чака")
}

func TestTheFileThatIsNamedByMoreWords(t *testing.T) {
	plan, business, contract, other := paperSource{name: "план.md"}, paperSource{name: "Бизнес план пекарна.docx"}, paperSource{name: "Договор за наем.pdf"}, paperSource{name: "бележки.md"}
	all := []paperSource{plan, business, contract, other}
	assert.Equal(t, []paperSource{business, contract, other}, closestNamed("Прати бизнес плана", all), "what the message does not name was picked for another reason")
	assert.Equal(t, []paperSource{plan, contract}, closestNamed("плана и договора за наем", []paperSource{plan, contract}))
	assert.Equal(t, all, closestNamed("прати ги", all))
}
