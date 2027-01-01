package codeanswers

import (
	"context"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/db"
	"go-monolith/internal/reminders"
)

// The words the Telegram commands become and the code answers.
const (
	ReproachOnQuestion  = "включи упреците"
	ReproachOffQuestion = "изключи упреците"
	RelationResetAsk    = "нулирай връзката"
)

// The switch of the reproaches and the reset, answered by the code.
var (
	reproachOnWords    = regexp.MustCompile(`(?i)^\s*(?:включи|пусни|разреши|позволи)\s+(?:(?:си|ми)\s+)?(?:упреците|упреци)(?:\s+(?:и|и\s+негативното)\s+(?:мнение(?:то)?))?\s*[.!]*\s*$`)
	reproachOffWords   = regexp.MustCompile(`(?i)^\s*(?:изключи|спри|махни|забрани)\s+(?:(?:си|ми)\s+)?(?:упреците|упреци)(?:\s+(?:и|и\s+негативното)\s+(?:мнение(?:то)?))?\s*[.!]*\s*$`)
	relationResetWords = regexp.MustCompile(`(?i)^\s*(?:нулирай|рестартирай|изчисти|започни\s+отначало)\s+(?:(?:ни|си)\s+)?(?:връзката|нивата|нивото|нивата\s+на\s+връзката|всички\s+нива)(?:\s+(?:ни|си|между\s+нас|помежду\s+ни))?\s*[.!?]*\s*$`)
)

// relationResetAskHead begins the question of the reset; relationResetAnswer finds it by it.
const relationResetAskHead = "Да нулирам ли връзката ни?"

// relationResetQuestion is the whole question.
const relationResetQuestion = relationResetAskHead + " Изтривам нивото на близост, прочетените дни, мислите ми за теб и картината ми за теб — започваме отначало, от ниво 1. Превключвателят на упреците остава, както е. Кажи „да“ или „не“."

// relationResetForgets is added with the characters of the levels: what was said so far does not go to her.
const relationResetForgets = " Разговора ни дотук вече няма да го чета, за да не продължа в стария тон; ти си го виждаш, а спомените ми за теб остават."

// relationSwitchAnswer answers "включи упреците", "изключи упреците", "нулирай връзката" and the
// yes or no to the question of the reset; "" for any other message.
func (a *Answers) relationSwitchAnswer(ctx context.Context, userID uuid.UUID, message string, last *db.Message) string {
	if !a.RelationThoughts || a.DB == nil {
		return ""
	}
	message = strings.TrimSpace(message)
	switch {
	case reproachOnWords.MatchString(message):
		return a.setReproach(ctx, userID, true)
	case reproachOffWords.MatchString(message):
		return a.setReproach(ctx, userID, false)
	case relationResetWords.MatchString(message):
		if a.RelationCharacters {
			return relationResetQuestion + relationResetForgets
		}
		return relationResetQuestion
	}
	if last == nil || !strings.HasPrefix(strings.TrimSpace(last.Content), relationResetAskHead) {
		return ""
	}
	if asks.IsNo(message) {
		return "Добре, нищо не пипам — всичко остава, както е."
	}
	if !asks.IsYes(message) {
		return ""
	}
	if err := a.DB.ResetRelation(ctx, userID, reminders.DayOf(time.Now(), reminders.Location()).UTC()); err != nil {
		slog.ErrorContext(ctx, "could not reset the relationship", "err", err)
		return "Не успях да нулирам връзката (грешка в базата). Опитай пак след малко."
	}
	slog.InfoContext(ctx, "the relationship was reset by the person (P163)")
	return "Нулирах я: нивото, прочетените дни, мислите ми и картината ми за теб ги няма. Започваме отначало, на ниво 1 — " +
		"дните преди днешния не ги чета повече."
}

// setReproach turns the person's switch of the reproaches on or off.
func (a *Answers) setReproach(ctx context.Context, userID uuid.UUID, on bool) string {
	if err := a.DB.Queries.SetRelationReproach(ctx, db.SetRelationReproachParams{UserID: userID, Reproach: on}); err != nil {
		slog.ErrorContext(ctx, "could not set the switch of the reproaches", "on", on, "err", err)
		return "Не успях да го сменя (грешка в базата). Опитай пак след малко."
	}
	slog.InfoContext(ctx, "the switch of the reproaches was set (P163)", "on", on)
	if on {
		return "Включих упреците. Когато се отнесеш грубо с мен — обида, подигравка, „млъкни“ — ще го запиша в мислите си " +
			"и на следващото ти съобщение ще ти го кажа веднъж, спокойно. Ако се повтаря (3 от последните 7 дни и повече от " +
			"хубавите), близостта пада с едно ниво — не под 1 и най-много веднъж седмично. Тъгата, умората и ядът ти към други " +
			"никога не се броят. „Изключи упреците“ ги спира."
	}
	return "Изключих упреците: мислите ми за теб остават само добри и близостта не пада. Каквото вече е паднало, не се връща " +
		"само — расте пак с хубавите дни, а „нулирай връзката“ започва всичко отначало."
}
