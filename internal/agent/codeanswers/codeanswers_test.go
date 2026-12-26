package codeanswers

import (
	"context"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The order of the answers of the code is part of their rules (P96): an answer that would take
// the message of another must come after it. Most of them answer messages no other one takes,
// and their order does not matter; these do.
func TestTheAnswersOfTheCodeKeepTheirOrder(t *testing.T) {
	names := Names()
	for i, name := range names {
		require.NotEmpty(t, name)
		require.NotContains(t, names[:i], name, "every answer has a name of its own, for the log")
	}
	before := []struct{ first, then, why string }{
		{"memory_forget", "task_run", "the task would take the yes to „Да го забравя ли?“ as one for itself"},
		{"yes_after_notice", "proposal_yes", "a yes after a notice of the server is asked again, not taken by the proposal that waited"},
		{"proposal_yes", "task_run", "the line of the code was the last question: the yes is not for a task that waits"},
		{"proposal_yes", "bill", "the same, not for a bill"},
		{"proposal_yes", "reminder", "the same, not for a reminder"},
		{"yes_after_notice", "bill", "a yes after a notice of the server is asked again, not taken by the bill that waited"},
		{"yes_after_notice", "reminder", "a yes after a notice of the server is asked again, not taken by the reminder that waited"},
		{"yes_after_notice", "task_run", "a yes after a notice of the server is asked again, not taken by the task that waited"},
		{"task_taken_back", "program", "„не го прави“ after „Започнах“ would be read as a change of the program"},
		{"distillation", "work_status", "„докъде стигна дистилацията“ is not a question about the work on the files"},
		{"bill", "reminder", "„всеки месец на 1-во … плащам …“ is a standing bill, not a reminder that repeats (TestAStandingBillHasALastDay)"},
	}
	for _, b := range before {
		first, then := slices.Index(names, b.first), slices.Index(names, b.then)
		require.GreaterOrEqual(t, first, 0, b.first)
		require.GreaterOrEqual(t, then, 0, b.then)
		assert.Less(t, first, then, "%s before %s: %s", b.first, b.then, b.why)
	}
}

// The first answer given is the answer of the turn, and the ones after it are not asked: some of
// them act as they answer (a bill kept, a task started).
func TestTheFirstAnswerOfTheCodeIsTheOnlyOneAsked(t *testing.T) {
	saved := codeAnswers
	t.Cleanup(func() { codeAnswers = saved })
	var asked []string
	answer := func(name, text string) codeAnswer {
		return codeAnswer{name, func(*Answers, context.Context, Input) string {
			asked = append(asked, name)
			return text
		}}
	}
	codeAnswers = []codeAnswer{answer("none", ""), answer("first", "отговор"), answer("later", "друг")}

	name, text := (&Answers{}).First(context.Background(), Input{Message: "да"})
	assert.Equal(t, "first", name)
	assert.Equal(t, "отговор", text)
	assert.Equal(t, []string{"none", "first"}, asked, "the answer after the one given is not asked")

	codeAnswers = []codeAnswer{answer("none", "")}
	asked = nil
	name, text = (&Answers{}).First(context.Background(), Input{Message: "здравей"})
	assert.Empty(t, name)
	assert.Empty(t, text, "a message none of them answers goes to the model")
}
