package claims

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestDoneVerb(t *testing.T) {
	for _, s := range []string{"успях", "Преструктурирах файла", "аз обнових го", "направих го.", "започнах да чета"} {
		assert.True(t, doneVerb.MatchString(s), s)
	}
	for _, s := range []string{"не мога", "ще го направя", "файлът е готов", "то е", "ах!", "мях"} {
		assert.False(t, doneVerb.MatchString(s), s)
	}
}
