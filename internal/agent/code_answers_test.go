package agent

import (
	"context"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/attachments"
	"go-monolith/internal/bills"
	"go-monolith/internal/codeproject"
	"go-monolith/internal/coderun"
	"go-monolith/internal/db"
	"go-monolith/internal/future"
	"go-monolith/internal/jobs"
	"go-monolith/internal/llm"
	"go-monolith/internal/proposals"
	"go-monolith/internal/retrieval"
	"go-monolith/internal/taskplan"
)

type noWaker struct{}

func (noWaker) Wake() {}

// What is on in the orchestrator is on for the answers of the code: a field nobody fills here would
// put an answer off without a word.
func TestTheAnswersOfTheCodeGetAllThatIsOn(t *testing.T) {
	o := &Orchestrator{
		db: &db.Database{}, retrieval: &retrieval.RetrievalService{}, llmClient: &llm.MockLLM{}, tools: &DefaultToolRegistry{proposals: &proposals.Service{}},
		attachments: &attachments.Service{}, bot: &fakeBotReporter{}, bills: &bills.Service{}, future: &future.Store{},
		booksRerank: fixedScores{},
		runPlans:    &taskplan.Store{}, runner: noWaker{}, paid: &llm.MockLLM{}, version: &db.CodeVersion{},
		distillation: func(context.Context, uuid.UUID, time.Time) ([]jobs.DistillationFile, error) { return nil, nil }, codeRuns: &coderun.Runner{},
		projects: &codeproject.Store{}, projectModel: &llm.MockLLM{}, papers: &codeanswers.PaperDesk{}, letters: &codeanswers.LetterDesk{},
	}
	o.WithFileTools().WithDiary().WithRelationThoughts().WithBooksLift().WithRulesLookup("Österreich").WithMemoryRaise().WithThinkAhead().WithToneNotes().WithRelationLevels().WithRelationCharacters().WithReminders(nil, nil, nil)
	on := reflect.ValueOf(*o.codeAnswers())
	for i := range on.NumField() {
		// These need the turn: prepareTurn gives them (TestASummaryOfABookIsProposedWithoutTheButton, code_project_test.go).
		if name := on.Type().Field(i).Name; !slices.Contains([]string{"BookSummary", "CodeOfTalk", "PastedCode", "StaysHome", "PaidAnswered"}, name) {
			assert.False(t, on.Field(i).IsZero(), name)
		}
	}

	off := reflect.ValueOf(*(&Orchestrator{}).codeAnswers())
	for i := range off.NumField() {
		if name := off.Type().Field(i).Name; name != "Say" {
			assert.True(t, off.Field(i).IsZero(), name)
		}
	}
}

func TestWhatAnAnswerOfTheCodeSaysMeanwhileReachesThePerson(t *testing.T) {
	ctx, _, rec := statusStream(true)
	(&Orchestrator{}).codeAnswers().Say(ctx, "Търся източниците: 1 от 2…")
	assert.Equal(t, []string{"Търся източниците: 1 от 2…"}, statusesIn(t, rec.Body.String()))
}

// The notes next to the message of the turn are for the model: the answers of the code read the
// person's words.
func TestTheAnswersOfTheCodeReadWhatThePersonWrote(t *testing.T) {
	user := func(text string) openai.ChatCompletionMessage {
		return openai.ChatCompletionMessage{Role: openai.ChatMessageRoleUser, Content: text}
	}
	her := openai.ChatCompletionMessage{Role: openai.ChatMessageRoleAssistant, Content: "Добре."}
	history := []openai.ChatCompletionMessage{user("здравей"), her, user("какво можеш?" + closingNoteStatement)}

	got := asWritten(history)
	assert.Equal(t, []openai.ChatCompletionMessage{user("здравей"), her, user("какво можеш?")}, got)
	assert.Equal(t, "какво можеш?"+closingNoteStatement, history[2].Content, "the history of the turn keeps its note")
	assert.Equal(t, history[:2], asWritten(history[:2]))
	assert.Empty(t, asWritten(nil))
}
