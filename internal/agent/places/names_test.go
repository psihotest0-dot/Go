package places

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTheNamesOfATextInAQuestion(t *testing.T) {
	const novel = `“Is not that rather a large thing to expect us to begin upon?” said Filby, an argumentative person. “I object,” said Filby.
	Then little Weena ran with me, and poor Weena cried. He spoke of Morlocks and of the Morlocks again. Once he met Philip there. The Machine stood. Rivers ran. Rivers ran. Rivers ran.`
	const contract = "между Иван Петров и фирмата, като Петров се задължава. Договор за работа, този Договор важи."
	for question, want := range map[string][]string{
		"Кой е Филби?":                   {"Filby"},
		"кой е филби":                    {"Filby"},
		"Филби кой е?":                   {"Filby"},
		"Какво прави Уина накрая?":       {"Weena"},
		"Какво казва за реките Риверс?":  nil, // a capital only at the start of a sentence
		"the philips I know":             nil,
		"Кой е Филип?":                   nil, // once is not enough to be a name of the text
		"Какво мислиш за моя шеф?":       nil,
		"Who is Filby?":                  {"Filby"},
		"what did you say about a filby": nil,
		"Какво си намислил за вечеря?":   nil,
		"": nil,
	} {
		assert.Equal(t, want, NamesIn(question, novel), question)
	}
	assert.Equal(t, []string{"Петров"}, NamesIn("Какво трябва да направи Петров?", contract))
	assert.Empty(t, NamesIn("дай ми договор за наем", contract), "a word with a capital letter in the text is no name in the question")
	assert.Empty(t, NamesIn("Какво стана с Иванова?", contract))
}

func TestHowANameSounds(t *testing.T) {
	for cyrillic, latin := range map[string]string{"Филби": "Filby", "Морлок": "Morlock", "Джийн": "Djin", "Шекспир": "Shekspir", "Филип": "Philip", "Томас": "Thomas", "Хитклиф": "Hitcliff", "Уелс": "Wells", "Луис": "Louis"} {
		assert.True(t, sameName(cyrillic, latin), "%s %s: %s %s", cyrillic, latin, sound(cyrillic), sound(latin))
	}
	for cyrillic, latin := range map[string]string{"Филип": "Filby", "Мария": "Morlock", "кола": "Cora", "Питър": "Weena", "Анна": "Ann"} {
		assert.False(t, sameName(cyrillic, latin), "%s %s", cyrillic, latin)
	}
	assert.True(t, oneApart("filbi", "filb") && oneApart("filbi", "filvi") && oneApart("ab", "ab") && !oneApart("abc", "a") && !oneApart("filbi", "falbo"))
}
