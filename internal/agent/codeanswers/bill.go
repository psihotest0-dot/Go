package codeanswers

import (
	"context"
	"log/slog"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/bills"
	"go-monolith/metrics"
)

// Bills (the owner, 2026-11-24): an uploaded bill is read by the server (bills.Service.Read, from
// POST /v1/bills or a document sent to the Telegram bot) and said back with the question whether to
// keep it. The person's "да" in the chat keeps it, with the reminder of its due day; "не" drops
// it; "платих …" marks a kept bill paid; a bill with no document that comes every month or year
// ("запиши, че всеки месец на 5-ти плащам 20 € на …") is a standing bill, and "къде са сметките?"
// is answered with the database they are in. The code answers all of it. Always on since P129 (2026-12-11).

// billPaidWords: "платих тока", "преведох на зъболекаря", "платена е".
var billPaidWords = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:платих|изплатих|преведох|платена\s+е|платено\s+е|i\s+paid)(?:[^\p{L}]|$)`)

// billPaidMaxRunes: "платих сметката за тока днес" is short; a longer message tells more.
const billPaidMaxRunes = 100

// billAnswer is the answer of the code to a message about a bill, "" when the model answers it.
func (a *Answers) billAnswer(ctx context.Context, userID uuid.UUID, session, message string, history []openai.ChatCompletionMessage) string {
	if a.Bills == nil {
		return ""
	}
	message = strings.TrimSpace(message)
	proposed, err := a.Bills.Proposed(ctx, userID, session)
	if err != nil {
		slog.WarnContext(ctx, "could not read the proposed bill; the model answers", "err", err)
		return ""
	}
	// "Срокът е 15.09.2027", "сумата е 87 €", "седмица по-рано", "изтегля се автоматично, да": the
	// answer changes the proposal (bills/correction.go).
	correction, corrects := bills.ReadCorrection(message)
	if proposed != nil && corrects {
		return a.Bills.CorrectBill(ctx, userID, session, *proposed, correction)
	}
	if proposed != nil {
		switch {
		case asks.IsYes(message):
			return a.Bills.Keep(ctx, userID, session, *proposed)
		case asks.IsNo(message):
			a.dropBill(ctx, userID, session)
			metrics.Bills.WithLabelValues("declined").Inc()
			return "Добре, не записвам сметката."
		case isNoise(message):
			return StillWaiting
		case vaguelyEarlier.MatchString(message):
			return howMuchEarlier
		case bills.AsksOfWaiting(message):
			// "А колко е ДДС-то?": the model answers from its text, and the bill goes on waiting
			// (note_waiting_bill.go).
			return ""
		default:
			// Something else: the bill is not left to be kept by a later "да".
			a.dropBill(ctx, userID, session)
			metrics.Bills.WithLabelValues("declined").Inc()
		}
	}
	// A standing bill ("всеки месец на 28-ми … 12 €", bills/standing.go) that waits for its yes.
	standing, err := a.Bills.ProposedStanding(ctx, userID, session)
	if err != nil {
		slog.WarnContext(ctx, "could not read the proposed standing bill; the model answers", "err", err)
		return ""
	}
	if standing != nil && corrects {
		return a.Bills.CorrectStanding(ctx, userID, session, *standing, correction)
	}
	if standing != nil {
		switch {
		case asks.IsYes(message):
			return a.Bills.KeepStanding(ctx, userID, session, *standing)
		case asks.IsNo(message):
			_ = a.Bills.DropStanding(ctx, userID, session)
			metrics.Bills.WithLabelValues("standing_declined").Inc()
			return "Добре, не записвам постоянната сметка."
		case isNoise(message):
			return StillWaiting
		case vaguelyEarlier.MatchString(message):
			return howMuchEarlier
		default:
			_ = a.Bills.DropStanding(ctx, userID, session)
			metrics.Bills.WithLabelValues("standing_declined").Inc()
		}
	}
	// "Махни постоянната сметка за …", then a new one: the code reads them, not the model, which
	// on 2026-11-25 wrote such a bill into a text file of its own.
	if text, handled := a.Bills.RemoveStanding(ctx, userID, message); handled {
		return text
	}
	if text, handled := a.Bills.ProposeStanding(ctx, userID, session, message); handled {
		return text
	}
	// "14 евро" after the code said the request lacked the amount: the two together.
	if earlier := incompleteStandingRequest(history); earlier != "" {
		if text, handled := a.Bills.CompleteStanding(ctx, userID, session, earlier, message); handled {
			return text
		}
	}
	// A question about the bills (a sum, the unpaid ones, a comparison) before "платих": "колко
	// платих за ток тази година?" is a question, "платих тока" is not.
	if text, handled := a.Bills.Answer(ctx, userID, message); handled {
		return text
	}
	if utf8.RuneCountInString(message) <= billPaidMaxRunes && billPaidWords.MatchString(message) {
		if text, handled := a.Bills.MarkPaid(ctx, userID, message); handled {
			return text
		}
	}
	return ""
}

// StillWaiting is the answer to a word that is neither yes nor no while a bill waits for one, and the line
// under the answer to a question about that bill.
const StillWaiting = "Сметката по-горе още чака — кажи „да“, за да я запиша, или „не“."

// howMuchEarlier answers "малко по-рано" after a proposal of a bill or a reminder (vaguelyEarlier):
// the proposal waits.
const howMuchEarlier = "С колко по-рано? Напиши например „една седмица по-рано“ или „3 дни по-рано“ — предложението по-горе още чака, нищо не е записано."

// noiseMaxRunes: "Бе", "хм", "ок?" (2026-11-25, 18:31: "Бе" before "Не" dropped the bill, and the
// "Не" then went to the model) are no answer to the proposal, and do not drop it.
const noiseMaxRunes = 3

// isNoise tells whether a message is a word too short to be about anything.
func isNoise(message string) bool {
	m := strings.TrimSpace(message)
	return m != "" && utf8.RuneCountInString(m) <= noiseMaxRunes && !asks.IsYes(m) && !asks.IsNo(m)
}

// incompleteStandingRequest is the person's request the code last answered as incomplete
// (bills.StandingIncomplete), "" when the last answer was another.
func incompleteStandingRequest(history []openai.ChatCompletionMessage) string {
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Role != openai.ChatMessageRoleAssistant {
			continue
		}
		if !strings.HasPrefix(strings.TrimSpace(history[i].Content), bills.StandingIncomplete) {
			return ""
		}
		for j := i - 1; j >= 0; j-- {
			if history[j].Role == openai.ChatMessageRoleUser {
				return history[j].Content
			}
		}
		return ""
	}
	return ""
}
