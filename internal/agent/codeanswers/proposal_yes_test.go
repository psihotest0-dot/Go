package codeanswers

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"

	"go-monolith/internal/proposals"
	"go-monolith/internal/reminders"
)

// fakeDesk holds the proposals that wait and what was decided.
type fakeDesk struct {
	waiting            map[int64]string
	approved, rejected []int64
	err                error
	// file is the file the proposals write, "" for none.
	file string
}

func (d *fakeDesk) Pending(context.Context, uuid.UUID) ([]proposals.Proposal, error) {
	var out []proposals.Proposal
	for id, s := range d.waiting {
		out = append(out, proposals.Proposal{ID: id, Summary: s})
	}
	return out, d.err
}

func (d *fakeDesk) decide(id int64, list *[]int64) (proposals.Proposal, error) {
	if d.err != nil {
		return proposals.Proposal{}, d.err
	}
	s, ok := d.waiting[id]
	if !ok {
		return proposals.Proposal{}, proposals.ErrNotPending
	}
	delete(d.waiting, id)
	*list = append(*list, id)
	return proposals.Proposal{ID: id, Summary: s, FileName: d.file}, nil
}

func (d *fakeDesk) Approve(_ context.Context, _ uuid.UUID, id int64) (proposals.Proposal, error) {
	return d.decide(id, &d.approved)
}

func (d *fakeDesk) Reject(_ context.Context, _ uuid.UUID, id int64) (proposals.Proposal, error) {
	return d.decide(id, &d.rejected)
}

func newDesk() *fakeDesk {
	return &fakeDesk{waiting: map[int64]string{12: "Правило „език“: отговаряй кратко"}}
}

func one(id int64) []proposals.Proposal { return []proposals.Proposal{{ID: id}} }

// proposed is an answer with the line of the code under it, then the message.
func proposed(message string) []openai.ChatCompletionMessage {
	return answerThen("Предлагам да си запиша това правило.\n\n"+ConfirmLine(one(12)), message)
}

func decideWith(d *fakeDesk, message string, history []openai.ChatCompletionMessage) string {
	a := &Answers{Proposals: d}
	return a.proposalYesAnswer(context.Background(), uuid.New(), "s", message, history)
}

func TestAYesKeepsTheProposalOfTheAnswerBefore(t *testing.T) {
	for _, m := range []string{"да", "Да!", "ок", "да, запиши го", "Потвърждавам", "запази го", "одобрявам", "yes", "save it", "да, запази правилото"} {
		d := newDesk()
		assert.Equal(t, "✅ Запазено: Правило „език“: отговаряй кратко", decideWith(d, m, proposed(m)), m)
		assert.Equal(t, []int64{12}, d.approved, m)
	}
	for _, m := range []string{"не", "Не, благодаря", "не искам", "откажи го", "недей", "no"} {
		d := newDesk()
		assert.Contains(t, decideWith(d, m, proposed(m)), "не го запазвам", m)
		assert.Equal(t, []int64{12}, d.rejected, m)
		assert.Empty(t, d.approved, m)
	}
}

func TestAnythingElseLeavesTheProposalWaiting(t *testing.T) {
	for _, m := range []string{"да, но по-кратко", "не искам повече съвети за сън", "какво точно ще запишеш?", "да ти кажа нещо", "запази ми място"} {
		d := newDesk()
		assert.Empty(t, decideWith(d, m, proposed(m)), m)
		assert.Len(t, d.waiting, 1, m)
	}
	// The yes of another question.
	d := newDesk()
	later := append(proposed("а какво мислиш за времето?"),
		said(openai.ChatMessageRoleAssistant, "Хубаво е. Искаш ли да излезем?"), said(openai.ChatMessageRoleUser, "да"))
	assert.Empty(t, decideWith(d, "да", later))
	assert.Empty(t, decideWith(d, "да", answerThen("Да го запиша ли?", "да")), "the words of the model leave no proposal")
	assert.Empty(t, d.approved)
	assert.Empty(t, (&Answers{}).proposalYesAnswer(context.Background(), uuid.New(), "s", "да", proposed("да")), "without a desk")
}

func TestSeveralProposalsAreLeftToTheButtons(t *testing.T) {
	d := newDesk()
	history := answerThen("Предлагам две.\n\n"+ConfirmLine([]proposals.Proposal{{ID: 12}, {ID: 13}}), "да")
	assert.Contains(t, decideWith(d, "да", history), "Реши всяко с бутоните")
	assert.Empty(t, d.approved)
}

func TestTheRefusalsOfAProposalAreSaid(t *testing.T) {
	d := newDesk()
	d.waiting = nil
	assert.Equal(t, "Това предложение вече е решено.", decideWith(d, "да", proposed("да")))
	d.err = proposals.ErrTooManyRules
	assert.Contains(t, decideWith(d, "да", proposed("да")), "глобални правила")
	d.err = &proposals.ApplyError{Reason: "Файлът вече го няма."}
	assert.Equal(t, "Файлът вече го няма.", decideWith(d, "да", proposed("да")))
	d.err = errors.New("db")
	assert.Contains(t, decideWith(d, "да", proposed("да")), "нищо не е променено")
}

// A reminder that came between the proposal and the yes: the code asks again, and the next yes is for it.
func TestAYesAfterANoticeIsAskedAgainAndThenKept(t *testing.T) {
	d := newDesk()
	a := &Answers{Proposals: d}
	history := append(proposed("x")[:2],
		said(openai.ChatMessageRoleAssistant, "⏰ Напомняне: вода"+HistoryToolNote(reminders.SentLog)), said(openai.ChatMessageRoleUser, "да"))

	name, text := a.First(context.Background(), Input{UserID: uuid.New(), SessionID: "s", Message: "да", History: history})
	assert.Equal(t, "yes_after_notice", name)
	assert.Contains(t, text, "Той още чака")
	assert.Empty(t, d.approved)

	history = append(history, said(openai.ChatMessageRoleAssistant, text), said(openai.ChatMessageRoleUser, "да"))
	name, text = a.First(context.Background(), Input{UserID: uuid.New(), SessionID: "s", Message: "да", History: history})
	assert.Equal(t, "proposal_yes", name)
	assert.Contains(t, text, "Запазено")
}

// Another proposal that waits is not the one the yes is for.
func TestSavedWaitsKnowsWhichProposal(t *testing.T) {
	waits := func(d *fakeDesk) bool {
		saved, err := (&Answers{Proposals: d}).savedWaits(context.Background(), uuid.New(), proposed("да"))
		assert.NoError(t, err)
		return saved
	}
	assert.True(t, waits(newDesk()))
	assert.False(t, waits(&fakeDesk{waiting: map[int64]string{99: "друго"}}))
}

func TestTheConfirmLine(t *testing.T) {
	assert.Empty(t, ConfirmLine(nil))
	for _, line := range []string{ConfirmLine(one(7)), ConfirmLine([]proposals.Proposal{{ID: 1}, {ID: 2}})} {
		assert.Equal(t, "Отговор.", WithoutConfirmLine("Отговор.\n\n"+line))
		assert.False(t, AwaitsYes("Отговор.\n\n"+line), "the card has its own buttons")
	}
	assert.Equal(t, "Отговор.[запис]", WithoutConfirmLine("Отговор.\n\n"+ConfirmLine(one(7))+"[запис]"))
}
