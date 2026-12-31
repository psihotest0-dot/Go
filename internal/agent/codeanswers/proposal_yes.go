package codeanswers

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"strings"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/proposals"
)

// The yes to a write the model proposed: a rule, a note on how to talk, a file, a page. Until P176
// (2026-12-22) only the buttons decided it: she asked "Да го запиша ли?", he typed "да", and the model
// answered "Записах го" with nothing saved - 3 times of 3 in the review of the tools
// (go-monolith-backups\measurements\p176_tools_2026-12-22). Now the code puts one line under an answer
// that left a proposal (ConfirmLine), with its number, and a yes or a no right after that answer decides
// it, by the same road as the buttons.
//
// The yes is for the line of the code, not for the words of the model: the line names one proposal, and
// what is saved is what its card shows. Several proposals of one answer are left to the buttons.

// ProposalDesk decides the writes the model proposed (*proposals.Service).
type ProposalDesk interface {
	Pending(ctx context.Context, userID uuid.UUID) ([]proposals.Proposal, error)
	Approve(ctx context.Context, userID uuid.UUID, id int64) (proposals.Proposal, error)
	Reject(ctx context.Context, userID uuid.UUID, id int64) (proposals.Proposal, error)
}

// proposalSaved is the kind of these proposals for DropOtherProposals.
const proposalSaved = "saved"

var (
	// confirmLine is the line ConfirmLine makes, at the end of an answer; the first group is the number
	// of the one proposal, empty for several.
	confirmLine = regexp.MustCompile(`\n*📝 (?:Предложение ([0-9]+) чака: напиши „да“, за да го запазя, или „не“\.|Чакат няколко предложения: реши ги с бутоните\.)`)
	// saveYes and saveNo are the whole message, besides asks.IsYes.
	saveYes = regexp.MustCompile(`(?i)^(?:да[\s,.!]+)?(?:потвърждавам|одобрявам|съгласен\s+съм|съгласна\s+съм|(?:потвърди|одобри|запази|запиши|запомни)(?:\s+(?:го|я|ги|това|правилото|файла|страницата|бележката))?|(?:confirm|approve|save)(?:\s+it)?)[\s.!]*$`)
	saveNo  = regexp.MustCompile(`(?i)^(?:не|недей|няма\s+нужда|не\s+искам|отказвам|(?:откажи|отхвърли|забрави)(?:\s+(?:го|я|това))?|no|nope|cancel|reject(?:\s+it)?)(?:[\s,.!]+(?:не|недей|благодаря|мерси|моля|няма\s+нужда|не\s+(?:го|я)\s+(?:запазвай|записвай)|thanks))*[\s.!]*$`)
)

// maxLinesBack bounds the messages looked at for the line: notices of the server may stand between.
const maxLinesBack = 8

// ConfirmLine is the line under an answer that left writes for the person to confirm; "" for none.
func ConfirmLine(made []proposals.Proposal) string {
	switch len(made) {
	case 0:
		return ""
	case 1:
		return fmt.Sprintf("📝 Предложение %d чака: напиши „да“, за да го запазя, или „не“.", made[0].ID)
	}
	return "📝 Чакат няколко предложения: реши ги с бутоните."
}

// WithoutConfirmLine is an answer without that line: the model reads its old answers without it, so
// that it does not write one of its own.
func WithoutConfirmLine(answer string) string { return confirmLine.ReplaceAllString(answer, "") }

// confirmAsked reads the line of the answer the message follows: the number of the proposal, several
// for a line about more than one, ok false for none. The messages the server wrote on its own and its
// question about them (yesAfterServerNotice) may stand between; history ends with the message.
func confirmAsked(history []openai.ChatCompletionMessage) (id int64, several, ok bool) {
	for i, seen := len(history)-2, 0; i >= 0 && seen < maxLinesBack; i, seen = i-1, seen+1 {
		if history[i].Role != openai.ChatMessageRoleAssistant {
			continue
		}
		if m := confirmLine.FindStringSubmatch(history[i].Content); m != nil {
			if m[1] == "" {
				return 0, true, true
			}
			id, err := strconv.ParseInt(m[1], 10, 64)
			return id, false, err == nil
		}
		if !answersServerNotice(append(history[:i+1:i+1], openai.ChatCompletionMessage{Role: openai.ChatMessageRoleUser})) &&
			!strings.Contains(history[i].Content, noticeQuestion) {
			return 0, false, false
		}
	}
	return 0, false, false
}

// savedWaits tells whether the proposal of the last answer with a line still waits.
func (a *Answers) savedWaits(ctx context.Context, userID uuid.UUID, history []openai.ChatCompletionMessage) (bool, error) {
	if a.Proposals == nil {
		return false, nil
	}
	id, several, ok := confirmAsked(history)
	if !ok || several {
		return false, nil
	}
	pending, err := a.Proposals.Pending(ctx, userID)
	if err != nil {
		return false, err
	}
	for _, p := range pending {
		if p.ID == id {
			return true, nil
		}
	}
	return false, nil
}

// proposalYesAnswer decides the proposal of the answer before a yes or a no; "" for a message that is
// neither, or when that answer left none.
func (a *Answers) proposalYesAnswer(ctx context.Context, userID uuid.UUID, session, message string, history []openai.ChatCompletionMessage) string {
	if a.Proposals == nil {
		return ""
	}
	message, short := asks.ShortReply(message)
	yes, no := short && (asks.IsYes(message) || saveYes.MatchString(message)), short && saveNo.MatchString(message)
	if !yes && !no {
		return ""
	}
	id, several, ok := confirmAsked(history)
	if !ok {
		return ""
	}
	if several {
		return "Чакат няколко предложения и не знам за кое е отговорът ти. Реши всяко с бутоните му – още нищо не е записано."
	}
	decide, done := a.Proposals.Approve, "✅ Запазено: "
	if no {
		decide, done = a.Proposals.Reject, "🗑 Добре, не го запазвам: "
	}
	p, err := decide(ctx, userID, id)
	if err != nil {
		text, known := ProposalErrorText(err)
		if !known {
			slog.ErrorContext(ctx, "the yes to a proposal could not be carried out", "proposal_id", id, "session_id", session, "err", err)
		}
		return text
	}
	// The question is answered: an older one of the conversation does not take the next yes.
	a.DropOtherProposals(ctx, userID, session, proposalSaved)
	if no {
		return done + p.Summary
	}
	return done + p.Summary + a.paperOfYes(ctx, userID, history, p.FileName)
}

// ProposalErrorText says in Bulgarian why a proposal could not be decided; known is false for a failure
// of the server.
func ProposalErrorText(err error) (text string, known bool) {
	var applyErr *proposals.ApplyError
	switch {
	case errors.Is(err, proposals.ErrNotFound):
		return "Няма такова предложение.", true
	case errors.Is(err, proposals.ErrNotPending):
		return "Това предложение вече е решено.", true
	case errors.Is(err, proposals.ErrExpired):
		return fmt.Sprintf("Това предложение е изтекло (чакаше повече от %d дни) — помоли ме да го предложа пак.", int(proposals.PendingTTL.Hours()/24)), true
	case errors.Is(err, proposals.ErrTooManyRules):
		return fmt.Sprintf("Вече има %d глобални правила — първо изтрий някое от приложението.", proposals.MaxActiveRules), true
	case errors.Is(err, proposals.ErrTooManyStyleNotes):
		return fmt.Sprintf("Вече има %d бележки „как говорим“ — първо изтрий някоя от приложението.", proposals.MaxStyleNotes), true
	case errors.As(err, &applyErr):
		return applyErr.Reason, true
	}
	return "Възникна грешка и нищо не е променено. Опитай отново.", false
}
