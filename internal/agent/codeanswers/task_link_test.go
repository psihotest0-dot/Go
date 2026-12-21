package codeanswers

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"

	"go-monolith/internal/taskplan"
	"go-monolith/internal/taskrun"
	"go-monolith/internal/webfetch"
)

func TestLinkTaskKind(t *testing.T) {
	cases := []struct {
		message, kind string
		named         bool
	}{
		// The Flet chat of 2026-11-20, word for word.
		{"искам да пробваш да извлечеш информация от посочените линкове и за всеки да създадеш файл с информация която да се ползва за бъдещо оформяне на стратегии", taskrun.KindKeyFacts, false},
		{"за всеки линк направи файл с ключовите факти", taskrun.KindKeyFacts, true},
		{"за всеки от тези линкове направи файл с резюме", taskrun.KindSummary, true},
		{"за всеки линк запиши цялата статия във файл", taskrun.KindFull, true},
		{"за всеки от тези направи отделен файл с резюме: https://a.example/x.pdf https://b.example/y", taskrun.KindSummary, true},
	}
	for _, c := range cases {
		kind, named := linkTaskKind(c.message)
		assert.Equal(t, c.kind, kind, c.message)
		assert.Equal(t, c.named, named, c.message)
	}
	for _, m := range []string{
		"за всеки от добавените източници направи отделен файл с ключовите му факти", // the documents in the library (task_run.go)
		"за всеки от добавените линкове направи файл с ключовите факти",              // the same, with the links named
		"за всеки линк ми кажи какво е и колко е голям",                              // a question (link_probe.go)
		"добави линковете в библиотеката",                                            // one call of add_to_library
		"за всеки файл в папката направи резюме",                                     // no links
	} {
		kind, _ := linkTaskKind(m)
		assert.Empty(t, kind, m)
	}
}

func TestALinkAlreadyInTheLibraryIsAStepOnItsDocument(t *testing.T) {
	probes := []LinkProbe{{Link: "https://a.example/p.pdf", Title: "Paper", Kind: webfetch.KindPDF, Bytes: 2048, InLibrary: "Paper.pdf", InLibraryID: uuid.New()}}
	text := linkProposalText(taskrun.KindKeyFacts, true, probes, false, 1)
	assert.Contains(t, text, "вече е в библиотеката като „Paper.pdf“ — не го свалям пак")
	assert.Contains(t, text, "Мога да направя файл с ключовите факти за всеки — документите им вече са в библиотеката", "nothing is downloaded")
	assert.NotContains(t, text, "Мога да сваля")
	assert.Contains(t, text, "около минута", "no time for a download and its processing")
	assert.NotContains(t, text, "се сваля")
	assert.NotContains(t, text, "кажи „цялата“", "the recipe was named")
	_ = taskplan.StepPending
}
