package agent

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/db"
)

const (
	oldAdvice = "И поне да не се затрупаш в детайлите твърде рано – понякога е по-добре да се фокусираш върху общата структура."
	oldAsk    = "Какво е първата голяма задача, която ще „нападнаш“ днес?"
	oldAnswer = "Това е класическият „бонус“ момент! 🚀\n\n" + oldAdvice + "\n\n" + oldAsk
)

func filtered(old []string, answer string, piece int) string {
	f := newCopyFilter(old)
	var b strings.Builder
	r := []rune(answer)
	for i := 0; i < len(r); i += piece {
		b.WriteString(f.push(string(r[i:min(i+piece, len(r))])))
	}
	b.WriteString(f.finish())
	return b.String()
}

// A real chat of 2026-12-22: the flirt was followed by two paragraphs of the answer of the morning.
func TestTheSentencesOfAnOldAnswerAreTakenOut(t *testing.T) {
	old := ownSentences("хубава си 😋😊", []openai.ChatCompletionMessage{
		{Role: openai.ChatMessageRoleUser, Content: "днес започвам нещо голямо"},
		{Role: openai.ChatMessageRoleAssistant, Content: oldAnswer},
	})
	assert.Len(t, old, 3)
	for name, c := range map[string]struct{ answer, want string }{
		"the tail":                      {"О, така ли мислиш? 😉 Приятно ми е.\n\n" + oldAdvice + "\n\n" + oldAsk, "О, така ли мислиш? 😉 Приятно ми е.\n\n"},
		"the middle":                    {"Хей! " + oldAdvice + " Липсваше ми.", "Хей! Липсваше ми."},
		"the start":                     {oldAdvice + "\n\nЛипсваше ми.", "Липсваше ми."},
		"another ending":                {"Хей! И поне да не се затрупаш в детайлите твърде рано, мило.", "Хей! И поне да не се затрупаш в детайлите твърде рано, мило."},
		"a sentence that goes on":       {"Хей! " + strings.TrimSuffix(oldAsk, "?") + " или утре?", "Хей! " + strings.TrimSuffix(oldAsk, "?") + " или утре?"},
		"cut in the middle of a copy":   {"Хей! И поне да не се затрупаш", "Хей! И поне да не се затрупаш"},
		"all of it is a copy: it stays": {oldAdvice + "\n\n" + oldAsk, oldAdvice + "\n\n" + oldAsk},
		"nothing of it is a copy":       {"Лека нощ, до утре. Сънувай хубави неща!", "Лека нощ, до утре. Сънувай хубави неща!"},
		"other marks, the same words":   {"Хей!\n" + strings.ToUpper(strings.ReplaceAll(oldAdvice, "–", "-")) + "\nЧао.", "Хей!\nЧао."},
		"with no letters":               {"😊 … 🚀", "😊 … 🚀"},
	} {
		for _, piece := range []int{1, 3, 7, 1000} {
			assert.Equal(t, c.want, filtered(old, c.answer, piece), "%s, by %d", name, piece)
		}
	}
	short := "Лека нощ, мило! 😴"
	history := []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleAssistant, Content: oldAnswer + "\n\n" + short}}
	assert.Equal(t, "Радвам се за теб. "+short, filtered(ownSentences("лягам си", history), "Радвам се за теб. "+short, 4), "what anyone says every evening stays")
	for _, m := range []string{"повтори го", "кажи го пак", "say it again"} {
		assert.Empty(t, ownSentences(m, history), m)
	}
	assert.Equal(t, oldAnswer, filtered(nil, oldAnswer, 5), "with nothing to compare, everything is written")
}

// A live talk of 2026-12-25: the function written again lost the line of its loop, because it stood in
// the answer before.
func TestTheLinesOfACodeAreNotCopiedSentences(t *testing.T) {
	const prose = "Използвам корен квадратен, защото няма смисъл да проверяваш по-големите делители."
	code := func(limit string) string {
		return "```python\nimport math\n\ndef is_prime(n):\n    if n < " + limit + ":\n        return False\n    for i in range(2, int(math.sqrt(n)) + 1):\n        if n % i == 0:\n            return False\n    return True\n```"
	}
	for name, was := range map[string]string{
		"a whole block":       prose + "\n\n" + code("1") + "\n\nКажи ми, ако искаш да я пробваме.",
		"cut before its end":  prose + "\n\n" + strings.TrimSuffix(code("1"), "\n```"),
		"two blocks of code":  code("0") + "\n\n" + prose + "\n\n" + code("1"),
		"the words are after": code("1") + "\n" + prose,
	} {
		old := ownSentences("поправи я и я пусни", []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleAssistant, Content: was}})
		for _, piece := range []int{1, 7, 1000} {
			assert.Equal(t, "Готово.\n\n"+code("2"), filtered(old, "Готово.\n\n"+code("2"), piece), "%s, by %d", name, piece)
			assert.Equal(t, "Готово. "+code("2"), filtered(old, "Готово. "+prose+" "+code("2"), piece), "%s, by %d: her words are still compared", name, piece)
		}
	}
}

func TestWhatIsWrittenIsNotHeldLong(t *testing.T) {
	f := newCopyFilter([]string{copiedKey(oldAdvice)})
	assert.Equal(t, "", f.push("И поне да "), "it goes on as the old one")
	assert.Equal(t, "И поне да знаеш", f.push("знаеш"), "it parts from it: all of it is written at once")
	assert.Equal(t, ", че", f.push(", че"), "and the rest as it comes")
}

func TestWhichTurnsAreCompared(t *testing.T) {
	history := []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleAssistant, Content: oldAnswer + " Лека нощ!"}}
	for _, m := range []string{"хубава си 😋😊", "как си", "Как си?", "ще влизам в банята", "лека нощ"} {
		assert.Len(t, ownSentences(m, history), 3, m)
	}
	for _, m := range []string{"Повтори това", "кажи го пак", "Какво е първата задача", "Къде живея?", "say it again"} {
		assert.Empty(t, ownSentences(m, history), m)
	}
	for _, s := range ownSentences("хубава си", history) {
		assert.GreaterOrEqual(t, utf8.RuneCountInString(s), copiedMinRunes, "a short sentence is said again by anyone")
	}
	assert.Empty(t, ownSentences("хубава си", []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: oldAnswer}}), "his words are not hers")
}

func TestATextIsPartedIntoSentences(t *testing.T) {
	assert.Equal(t, []string{"Първо. ", "Второ!\n", "\n", "„Трето?“ ", "Версия 1.27 е тук"}, sentencesOf("Първо. Второ!\n\n„Трето?“ Версия 1.27 е тук"))
}

// The whole way: the copied sentences reach neither the stream nor the stored answer.
func TestACopiedSentenceIsNeitherShownNorStored(t *testing.T) {
	e := newForgetEnv(t)
	e.chat.StreamScript = [][]openai.ChatCompletionStreamResponse{
		{textChunk(oldAnswer)},
		{textChunk("О, така ли "), textChunk("мислиш? 😉\n\n" + oldAdvice[:len("И поне да не се ")]), textChunk(oldAdvice[len("И поне да не се "):] + "\n\n"), textChunk(oldAsk)},
		{textChunk("Планът е готов. " + oldAsk)},
	}
	e.tell(t, "ще е кодене, защото пуснаха бонус")

	shown := e.tell(t, "хубава си 😋😊")
	assert.Equal(t, "О, така ли мислиш? 😉", strings.TrimSpace(shown))
	stored, err := e.db.Queries.GetMessagesBySession(context.Background(), db.GetMessagesBySessionParams{UserID: e.userID, SessionID: "forget", Limit: 1})
	require.NoError(t, err)
	assert.Equal(t, "О, така ли мислиш? 😉", strings.TrimSpace(stored[0].Content))

	// A question for a fact may have the same answer as before.
	shown = e.tell(t, "Каква задача имам за днес?")
	assert.Contains(t, shown, oldAsk)
}
