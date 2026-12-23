package asks

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTheStartOfAText(t *testing.T) {
	for _, m := range []string{"Цитирай ми първото изречение на книгата.", "как започва?", "Как започва историята?", "с какво започва договорът", "какво пише в началото", "какво има в началото на файла?",
		"дай ми първите три изречения", "първият абзац", "what is the first sentence?", "how does the book begin?", "read me its opening lines"} {
		assert.True(t, ForTheStart(m), m)
	}
	for _, m := range []string{"прочети я от началото до края", "прочети я от началото на книгата до края", "в началото на годината бях там", "започвам нова работа", "първата глава", "първия път като те видях", "как започваш деня си", "кой е първи?"} {
		assert.False(t, ForTheStart(m), m)
	}
}
