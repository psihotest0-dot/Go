package codeanswers

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"go-monolith/internal/taskplan"
	"go-monolith/internal/taskrun"
)

func TestWhichMessagesAskForOneWholeDocument(t *testing.T) {
	yes := []string{
		"прочети цялата статия и запиши подробни бележки във файл",
		"извлечи всичко от документа подробно в един файл",
		"прочети изцяло книгата и ми запиши бележки по нея във файл",
		"read the whole paper and save detailed notes to a file",
		"запиши подробни бележки по статията във файл", // detailed notes need the whole text
	}
	no := []string{
		"Запиши цялата статия във файл: https://arxiv.org/abs/1706.03762",            // the page word for word
		"прочети цялата статия и запиши подробни бележки: https://example.org/a.pdf", // a link: still to be added
		"прочети цялата статия и ми кажи за какво е",                                 // no file, no notes
		"запиши кратки бележки по статията във файл",                                 // not the whole
		"прочети целия файл бележки.md",                                              // no document
	}
	for _, m := range yes {
		assert.True(t, wholeOneDocument(m), m)
		assert.Empty(t, taskRunKind(m), "one document is not a task over many: %s", m)
	}
	for _, m := range no {
		assert.False(t, wholeOneDocument(m), m)
	}
}

func TestWhichMessagesAskTheServerForATaskOverManyDocuments(t *testing.T) {
	cases := map[string]string{
		"сега за всеки от добавените източници направи отделен файл с ключовите му факти, за да ги ползвам при стратегии": taskrun.KindKeyFacts,
		"за всяка от статиите запиши във файл основните изводи":                                                           taskrun.KindKeyFacts,
		"направи резюме на всеки от документите в отделен файл":                                                           taskrun.KindSummary,
		"make a file with the key facts for each paper":                                              taskrun.KindKeyFacts,
		"за всеки от източниците обобщи ключовите факти тук в чата":                                  "", // no file: an answer in the chat
		"направи файл с ключовите факти на тази статия":                                              "", // one document
		"за всеки случай запиши във файл ключовите факти":                                            "", // "just in case"
		"за всеки от добавените източници направи отделен файл с превод":                             "", // a recipe the server has not
		"за всеки от добавените източници извлечи всичко подробно в отделен файл":                    taskrun.KindFull,
		"прочети изцяло всяка от добавените статии и запиши подробни бележки във файл":               taskrun.KindFull,
		"за всеки от добавените източници направи отделен файл с подробни бележки по целия документ": taskrun.KindFull,
		"make a file with detailed notes of the whole of each paper":                                 taskrun.KindFull,
	}
	for message, want := range cases {
		assert.Equal(t, want, taskRunKind(message), message)
	}
}

func TestTheStatusOfAWholeDocumentSaysItsParts(t *testing.T) {
	p := &taskplan.Plan{Goal: "подробни бележки", Steps: []taskplan.Step{
		{ID: 1, Text: "a.pdf", Status: taskplan.StepDoing, Parts: 8, PartsDone: 3, File: "a - подробни бележки.md"},
	}}
	text := planStatusText(p)
	assert.Contains(t, text, "прочетени 3 от 8 части")
	assert.Contains(t, text, "a - подробни бележки.md")
}
