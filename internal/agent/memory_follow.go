package agent

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"go-monolith/internal/db"
	"go-monolith/internal/jobs"
)

// What comes right after "Запомни, че …" (P179, package G, 2026-12-22). "И че мразя мляко в него" was
// answered with a joke about milk and nothing was saved, 3 times of 3; "Не, сбърках, без мед го пия" was
// answered "Коригирам веднага" and the memory stayed "с мед", 3 of 3. The request is in the message
// before, so remember_force.go does not see it. Now the code sees that a memory was saved in the turn
// before (its record, tool_log.go) and that the message adds to it or corrects it: create_memory is
// required, with the memory next to the message, and a corrected fact takes the place of the wrong one.

const (
	// memoryFollowMaxRunes: such a message is a sentence.
	memoryFollowMaxRunes = 160
	// memoryFollowNoteStart opens the note; withoutClosingNote finds it by it, memoryFollowNoteEnd ends it.
	memoryFollowNoteStart = "[Note for the answer, not from the user: a moment ago you saved in your memory: „"
	memoryFollowNoteEnd   = " In your answer say in one short sentence what you have in mind now, and nothing about tools.]"
)

var (
	// addsToMemory: one more fact of the same request - "И че мразя мляко в него", "Също и че се
	// прибирам към 15", "и това, че …", "and that …".
	addsToMemory = regexp.MustCompile(`(?i)^\P{L}*(?:(?:а|и|също|също\s+така|освен\s+това|още|плюс|добави|and|also|plus)[\s,]+){1,3}(?:и\s+)?(?:това,?\s+)?(?:че|that)(?:[^\p{L}]|$)`)
	// saysWrong: what was said is taken back - "сбърках", "грешка", "исках да кажа".
	saysWrong = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:сбърках|обърках|грешка|грешно|сгреших|объркал\s+съм|не\s+(?:е\s+)?така|имах\s+предвид|исках\s+да\s+кажа|поправка|корекция|my\s+mistake|i\s+meant|i\s+was\s+wrong|that['’]?s\s+wrong)(?:[^\p{L}]|$)`)
	// opensOtherwise: a message that may correct what was said: with a word of the memory in it.
	opensOtherwise = regexp.MustCompile(`(?i)^\P{L}*(?:ами\s+|а\s+|о\s+)?(?:не|всъщност|чакай|извинявай|извинявам\s+се|пардон|сори|sorry|no|actually|wait)(?:[^\p{L}]|$)`)
	// takesNothingBack: "не, няма нужда", "не, благодаря" - no other fact.
	takesNothingBack = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:няма\s+нужда|няма\s+проблем|не\s+е\s+нужно|благодаря|мерси|остави|добре\s+е|точно\s+така|всичко\s+е|не\s+ми\s+напомняй|thanks|thank\s+you|no\s+need)(?:[^\p{L}]|$)`)
	// savedBefore is the record of a memory saved in the turn before.
	savedBefore = savedMemory
)

// memoryFollow is a message that goes on with, or corrects, the memory saved in the turn before.
type memoryFollow struct {
	old db.Memory
	fix bool
	// person is his name when the message speaks of someone else without naming them ("И че живее в
	// Пловдив"); "" when it does not, or the name is not known.
	person string
}

// followsMemory tells whether a message adds to a memory just saved (fix false) or corrects it.
func followsMemory(message, memory string) (follows, fix bool) {
	message = strings.TrimSpace(message)
	if utf8.RuneCountInString(message) > memoryFollowMaxRunes || strings.Contains(message, "?") || asksToRemember(message) || takesNothingBack.MatchString(message) {
		return false, false
	}
	if addsToMemory.MatchString(message) {
		return true, false
	}
	if m := saysWrong.FindStringIndex(message); m != nil {
		// "Грешка, Сеат е": something is said besides the taking back.
		rest := opensOtherwise.ReplaceAllString(message[:m[0]], " ") + " " + message[m[1]:]
		return len(strings.FieldsFunc(rest, notLetterOrDigit)) > 0, true
	}
	if opensOtherwise.MatchString(message) {
		return sharedWords(message, memoryWords(memory)) > 0, true
	}
	return false, false
}

func notLetterOrDigit(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }

// memoryFollowOf reads whether the message goes on with the memory of the turn before; nil when not, or
// when that memory is not found.
func (o *Orchestrator) memoryFollowOf(ctx context.Context, userID uuid.UUID, message string, c chatContext) *memoryFollow {
	last := len(c.History) - 1
	if c.LastAnswer == nil || !savedBefore.MatchString(c.LastAnswer.ToolLog.String) || last < 0 || len(c.HistoryAt) != len(c.History) {
		return nil
	}
	message = strings.TrimSpace(withoutClosingNote(message))
	if follows, _ := followsMemory(message, message); !follows {
		return nil // cheap: most messages are neither
	}
	// The memory was saved between the message before and her answer to it.
	var since time.Time
	for i := last - 1; i >= 0; i-- {
		if c.History[i].Role == "user" {
			since = c.HistoryAt[i]
			break
		}
	}
	if since.IsZero() {
		return nil
	}
	old, err := o.db.Queries.LastChatMemory(ctx, db.LastChatMemoryParams{UserID: userID, Since: since})
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		slog.WarnContext(ctx, "could not read the memory saved a moment ago", "err", err)
		return nil
	}
	follows, fix := followsMemory(message, old.Content)
	if !follows {
		return nil
	}
	follow := &memoryFollow{old: old, fix: fix}
	if !fix && ofSomeoneElse(message) {
		follow.person = jobs.PersonName(ctx, o.db, userID)
	}
	return follow
}

var (
	// afterThat is what follows "и че", without the small words before the verb.
	afterThat = regexp.MustCompile(`(?i)(?:^|[^\p{L}])че\s+(?:(?:се|си|не|вече|още|също|много|ще|го|я|му|ѝ)\s+)*(\p{L}+)`)
	// thirdPerson is a verb in the third person: "живее", "мрази", "има", "е". In the first person it ends
	// otherwise ("живея", "мразя", "имам", "пиша").
	thirdPerson = regexp.MustCompile(`(?i)(?:е|и|ва|ча|да|ка|ра|на|ла|ма)$`)
	// hisOwn: a thing of his is named ("и че жена ми работи в болница"), so nobody is left unsaid.
	hisOwn = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:ми|мой|моя|моят|моята|моето|моите|мои|аз|съм)(?:[^\p{L}]|$)`)
)

// ofSomeoneElse tells whether a message goes on about the one the memory is about, who is not himself.
func ofSomeoneElse(message string) bool {
	verb := afterThat.FindStringSubmatch(message)
	return verb != nil && thirdPerson.MatchString(verb[1]) && !hisOwn.MatchString(message)
}

// strays tells whether a fact that goes on with a memory about someone else was written about him: after
// "Сестрата на Ивайло се казва Мария" the message "И че живее в Пловдив" was saved as "Ивайло живее в
// Пловдив", in 2 of 9 answers, also with the note that says whose it is (2026-12-23, cn3).
func (f *memoryFollow) strays(content string) bool {
	if f == nil || f.person == "" {
		return false
	}
	his := jobs.ForgetWords(f.person)
	words := slices.DeleteFunc(jobs.ForgetWords(f.old.Content), func(w string) bool { return archiveStopWords[w] || slices.Contains(his, w) })
	return len(words) > 0 && sharedWords(content, words) == 0
}

// whose returns, once in a turn, the answer to a fact that strays; the second one is taken as it is.
func (t *turnState) whose(content string) error {
	if !t.followedMemory().strays(content) {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.askedWhose {
		return nil
	}
	t.askedWhose = true
	return &toolArgumentError{tool: createMemoryTool, reason: "his message is about the one of the memory „" + t.memoryFollow.old.Content +
		"“, not about himself: call it again with the name of that one in the sentence"}
}

// note is what stands next to such a message.
func (f memoryFollow) note() string {
	what := "With this message he adds one more fact to it. Save that fact now with create_memory"
	if f.fix {
		what = "With this message he corrects it: it is wrong. Save the right fact now with create_memory, whole, as it should stand in place of the wrong one (the wrong one is removed then)"
	}
	return memoryFollowNoteStart + strings.NewReplacer("[", "", "]", "", "\n", " ").Replace(f.old.Content) + "“. " + what +
		": one full sentence in the language of the memory above that is understood by itself, with the name of the person or the thing it is about, never „he“, „it“ or „there“ for something said before. " +
		"A message that names no one („и че живее в …“) is about the one the memory above is about; what he says with „I“ („мразя“, „тръгвам“) " +
		"is about him and stands in the third person („мрази“, „тръгва“)." +
		memoryFollowNoteEnd
}

// withoutMemoryFollowNote is content without the note.
func withoutMemoryFollowNote(content string) string {
	return withoutNoteBetween(content, "\n\n"+memoryFollowNoteStart, memoryFollowNoteEnd)
}

func (t *turnState) setMemoryFollow(f *memoryFollow) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.memoryFollow = f
}

// followedMemory is the memory the message goes on with, nil for any other message.
func (t *turnState) followedMemory() *memoryFollow {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.memoryFollow
}

// errSameMemory is the answer to a corrected fact that is the wrong one again.
var errSameMemory error = &toolArgumentError{tool: createMemoryTool, reason: "this is the fact he said is wrong: call it again with the corrected one"}

// errNothingToRemember answers create_memory in a turn that only asks about what he told her before:
// "Кога ти казах, че обичам месо с грах?" was saved as one more memory of it (2026-12-22, in a new
// conversation).
var errNothingToRemember error = &toolArgumentError{tool: createMemoryTool, reason: "he only asks what he told you before and says nothing new to save: answer him from the note next to his message"}

// setOnlyAsks notes that the message only asks about what was said or is known.
func (t *turnState) setOnlyAsks(message string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.onlyAsks = strings.HasSuffix(strings.TrimSpace(message), "?") && !asksToRemember(message) && (asksWhenSaid(message) || asksOfHimself(message))
}

// onlyAsksOfThePast tells whether the message has nothing to save (setOnlyAsks).
func (t *turnState) onlyAsksOfThePast() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.onlyAsks
}

// replaceCorrected removes the memory a new one was saved in place of.
func (r *DefaultToolRegistry) replaceCorrected(ctx context.Context, userID uuid.UUID, saved db.Memory) error {
	follow := turnFrom(ctx).followedMemory()
	if follow == nil || !follow.fix {
		return nil
	}
	if saved.ID == follow.old.ID {
		return errSameMemory
	}
	if _, err := r.db.Queries.DeleteMemory(ctx, db.DeleteMemoryParams{ID: follow.old.ID, UserID: userID}); err != nil {
		return fmt.Errorf("the corrected fact is saved, but the wrong memory could not be removed: %w", err)
	}
	slog.InfoContext(ctx, "a memory was corrected", "old", follow.old.ID, "new", saved.ID)
	return nil
}
