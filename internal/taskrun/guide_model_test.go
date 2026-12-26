package taskrun

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

	"go-monolith/internal/taskplan"
)

const guideFile = "изграждане на OCR система - справочник.md"

func guidePages() *fakePages {
	return &fakePages{pages: map[string][2]string{
		"https://a.example/tesseract": {"Tesseract OCR tutorial", tesseractPage},
		"https://b.example/easyocr":   {"EasyOCR in Python", "EasyOCR supports 80 languages and runs on PyTorch."},
	}}
}

const easyNotes = "- EasyOCR поддържа 80 езика.\n- Работи с PyTorch."

// GUIDE_LLM=deepseek: the notes and the summary are the paid model's, and the local one is not asked.
func TestAGuideIsWrittenByThePaidModel(t *testing.T) {
	e := newEnv(t)
	paid := &scriptedLLM{answers: []string{tesseractNotes, easyNotes, "- Tesseract 5 чете 100 езика (1).\n- EasyOCR поддържа 80 езика (2)."}}
	e.runner.WithPages(guidePages()).WithGuideModel(paid)
	e.startResearch(t, "s", "https://a.example/tesseract", "https://b.example/easyocr")
	e.walk(t)

	assert.Equal(t, taskplan.PlanDone, e.plan(t, "s").Status)
	assert.Empty(t, e.llm.requests, "the local model writes nothing")
	assert.Len(t, paid.requests, 3, "two pages and the summary")
	text := e.read(t, guideFile)
	assert.Contains(t, text, "- Tesseract 5 чете 100 езика.")
	assert.Contains(t, text, "- EasyOCR поддържа 80 езика.")
}

// The paid model out of reach (the limit of the day) or silent: the local one writes, the guide is whole.
func TestTheLocalModelWritesTheGuideWhenThePaidOneDoesNot(t *testing.T) {
	for name, paid := range map[string]*scriptedLLM{
		"refused": {err: errors.New("the daily limit is reached")}, "silent": {answers: []string{"", "", ""}},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, tesseractNotes, easyNotes)
			e.runner.WithPages(guidePages()).WithGuideModel(paid)
			e.startResearch(t, "s", "https://a.example/tesseract", "https://b.example/easyocr")
			e.walk(t)

			for _, s := range e.plan(t, "s").Steps {
				assert.Equal(t, taskplan.StepDone, s.Status)
			}
			assert.NotEmpty(t, paid.requests)
			assert.Contains(t, e.read(t, guideFile), "- EasyOCR поддържа 80 езика.")
		})
	}
}

// BOOK_LLM=deepseek: every part and the summary of a book are the paid model's, and only they.
func TestABookIsSummarisedByThePaidModel(t *testing.T) {
	e := newEnv(t)
	local := withBook(e)
	doc := e.bookDocument(t, "Computer_Science.pdf", summaries(25)...)
	paid := &bookLLM{parts: bookPartAnswer, group: bookGroupAnswer, final: bookFinalAnswer}
	assert.False(t, e.runner.PaidBooks())
	e.runner.WithBookModel(paid)
	assert.True(t, e.runner.PaidBooks())
	e.start(t, KindBook, "book", doc)
	e.walk(t)

	assert.Equal(t, taskplan.PlanDone, e.plan(t, "book").Status)
	assert.Len(t, paid.asked(recipes[KindBook].instructions), 3)
	assert.Len(t, paid.asked(bookFinalPrompt), 1)
	assert.Empty(t, local.asked(recipes[KindBook].instructions))
	assert.Empty(t, local.asked(bookFinalPrompt))
}

// The price in the proposal grows with the book, and the most is above the usual.
func TestThePriceOfABook(t *testing.T) {
	small, smallMost := BookDollars(3)
	big, bigMost := BookDollars(65)
	assert.Less(t, small, 0.01)
	assert.InDelta(t, 0.12, big, 0.02)
	assert.Greater(t, smallMost, small)
	assert.Greater(t, bigMost, 2*big)
}

// Only a guide: what is written from the person's own documents stays with the local model.
func TestTheOtherTasksStayWithTheLocalModel(t *testing.T) {
	e := newEnv(t, "местният")
	paid := &scriptedLLM{answers: []string{"платеният"}}
	e.runner.WithGuideModel(paid)
	answer, err := e.runner.ask(context.Background(), nil)
	assert.NoError(t, err)
	assert.Equal(t, "местният", answer)
	assert.Empty(t, paid.requests)
	answer, err = e.runner.ask(asGuide(context.Background()), nil)
	assert.NoError(t, err)
	assert.Equal(t, "платеният", answer)
}
