package agent

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/db"
	"go-monolith/internal/jobs"
	"go-monolith/metrics"
)

// "Забрави, че …" (plan item P103, 2026-12-05). There was no road for it: the model has tools to
// remember (create_memory) and to search the memories, none to delete one, and a model without the
// tool says "забравих" all the same (as it once said "изтрих го" of a file).
//
// The code answers all of it. It shows the memories whose words match the request and deletes the
// one the person confirms: "да" when it showed one, the numbers or "всички" when it showed several.
// The question itself is the record of what was shown: the answer to it is read against the last
// answer of the conversation (forgetQuestion), so nothing waits in the database and a restart loses
// nothing. A memory is deleted for good, so a memory that only shares a word with the request is
// never deleted without being shown first. The memory job reads such a request without a fact
// (jobs.ForgetRequest).

const (
	// forgetOneHead and forgetManyHead begin the question; forgetQuestion finds it by them.
	forgetOneHead  = "Намерих този спомен:"
	forgetManyHead = "Намерих тези спомени:"
	// forgetListed is the most memories one question shows.
	forgetListed = 5
	// forgetPickMaxRunes: "1 и 3", "2, 4 и 5", "всички".
	forgetPickMaxRunes = 40
)

var (
	// forgetShown is a memory in the question: "„…“", or "N. „…“" when there are several.
	forgetShown = regexp.MustCompile(`(?m)^(?:\d{1,2}\.\s+)?„(.*)“\s*$`)
	// forgetAllWords: "всички", "и двата", "all".
	forgetAllWords = regexp.MustCompile(`(?i)^(?:да,?\s+)?(?:всички\p{L}*|и\s+(?:двата|двете|трите|четирите|петте)|all|both)(?:[\s,!.]|$)`)
	forgetNumber   = regexp.MustCompile(`\d{1,2}`)
	// forgetPickWords are the only words a choice by numbers may have.
	forgetPickWords = regexp.MustCompile(`(?i)^(?:[\d\s,.;!]|и|номер\p{L}*|забрави|изтрий|махни|да)*$`)
	// forgetSaid: "забрави го", "изтрий ги", "махни всички" - a yes to the question. Elsewhere
	// "забрави" alone is a no ("забрави, няма значение": noWords); after "Да го забравя ли?" it is
	// the yes.
	forgetSaid = regexp.MustCompile(`(?i)^(?:да[,\s]+)?(?:забрави|изтрий|махни)(?:\s+(го|ги|я|всички\p{L}*))?[\s!.]*$`)
)

// forgetYes reads a yes to the question: "да", or "забрави го"; all is true for "забрави ги" and
// "забрави всички".
func forgetYes(message string) (yes, all bool) {
	if m := forgetSaid.FindStringSubmatch(strings.TrimSpace(message)); m != nil {
		return true, m[1] == "ги" || strings.HasPrefix(strings.ToLower(m[1]), "всички")
	}
	return asks.IsYes(message), false
}

// memoryForgetAnswer is the answer of the code to a request to forget, or to the answer to its
// question; "" when the model is to answer.
func (o *Orchestrator) memoryForgetAnswer(ctx context.Context, userID uuid.UUID, session, message string, history []openai.ChatCompletionMessage) string {
	message = strings.TrimSpace(withoutClosingNote(message))
	if shown, many, ok := forgetQuestion(history); ok {
		if answer := o.forgetChosen(ctx, userID, message, shown, many); answer != "" {
			return answer
		}
	}
	what, ok := jobs.ForgetRequest(message)
	if !ok {
		return ""
	}
	return o.forgetAsk(ctx, userID, session, what)
}

// forgetQuestion reads the question of the code in the last answer of the conversation: the
// memories it showed, and whether there were several.
func forgetQuestion(history []openai.ChatCompletionMessage) (shown []string, many, ok bool) {
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Role != openai.ChatMessageRoleAssistant {
			continue
		}
		content := history[i].Content
		at, many := strings.Index(content, forgetOneHead), false
		if at < 0 {
			at, many = strings.Index(content, forgetManyHead), true
		}
		if at < 0 {
			return nil, false, false
		}
		for _, m := range forgetShown.FindAllStringSubmatch(content[at:], forgetListed) {
			shown = append(shown, m[1])
		}
		return shown, many, len(shown) > 0
	}
	return nil, false, false
}

// forgetChosen answers the answer to the question: it deletes what the person chose, or keeps
// everything after a no. "" when the message is no answer to it.
func (o *Orchestrator) forgetChosen(ctx context.Context, userID uuid.UUID, message string, shown []string, many bool) string {
	yes, all := forgetYes(message)
	if !yes && asks.IsNo(message) {
		metrics.MemoryForget.WithLabelValues("kept").Inc()
		if many {
			return "Добре, не забравям нищо."
		}
		return "Добре, помня го."
	}
	if !many {
		if yes {
			return o.forget(ctx, userID, shown)
		}
		return ""
	}
	if utf8.RuneCountInString(message) > forgetPickMaxRunes {
		return ""
	}
	if all || forgetAllWords.MatchString(message) {
		return o.forget(ctx, userID, shown)
	}
	numbers := forgetNumber.FindAllString(message, -1)
	if len(numbers) == 0 || !forgetPickWords.MatchString(message) {
		if yes {
			// A yes to several: which of them is not said.
			return "Кои от тях? Кажи номерата им или „всички“.\n\n" + forgetManyQuestion(shown, 0)
		}
		return ""
	}
	var picked []string
	seen := map[int]bool{}
	for _, number := range numbers {
		n, _ := strconv.Atoi(number)
		if n < 1 || n > len(shown) {
			return fmt.Sprintf("Номерата са от 1 до %d.\n\n%s", len(shown), forgetManyQuestion(shown, 0))
		}
		if !seen[n] {
			seen[n] = true
			picked = append(picked, shown[n-1])
		}
	}
	return o.forget(ctx, userID, picked)
}

// forgetAsk shows the memories that match what the person wants forgotten and asks which.
func (o *Orchestrator) forgetAsk(ctx context.Context, userID uuid.UUID, session, what string) string {
	memories, err := o.db.Queries.GetMemories(ctx, db.GetMemoriesParams{UserID: userID})
	if err != nil {
		slog.WarnContext(ctx, "could not read the memories to forget one", "err", err)
		return "Не успях да прочета спомените (грешка в базата). Опитай пак след малко. Нищо не е изтрито."
	}
	matched := matchingMemories(memories, what)
	if len(matched) == 0 {
		metrics.MemoryForget.WithLabelValues("not_found").Inc()
		return fmt.Sprintf("Не намерих спомен за „%s“, нищо не е изтрито. Кажи го с други думи — „Какво помниш за мен?“ показва какво съм запомнила.", what)
	}
	// The yes that follows is for this question, not for a task, a bill or a reminder that waited.
	o.dropOtherProposals(ctx, userID, session, "memory_forget")
	texts := make([]string, 0, len(matched))
	for _, m := range matched {
		texts = append(texts, shownMemory(m.Content))
	}
	if len(texts) == 1 {
		metrics.MemoryForget.WithLabelValues("asked_one").Inc()
		return fmt.Sprintf("%s\n„%s“\n\nДа го забравя ли? Изтрива се завинаги.", forgetOneHead, texts[0])
	}
	metrics.MemoryForget.WithLabelValues("asked_many").Inc()
	more := max(0, len(texts)-forgetListed)
	return forgetManyQuestion(texts[:min(len(texts), forgetListed)], more)
}

// forgetManyQuestion is the question with several memories; more is how many more matched.
func forgetManyQuestion(shown []string, more int) string {
	var b strings.Builder
	b.WriteString(forgetManyHead + "\n")
	for i, text := range shown {
		fmt.Fprintf(&b, "%d. „%s“\n", i+1, text)
	}
	if more > 0 {
		fmt.Fprintf(&b, "(още %d със същите думи — ако търсения го няма, кажи го по-точно)\n", more)
	}
	b.WriteString("\nКои да забравя? Кажи номерата им („1“, „1 и 3“) или „всички“. Изтриват се завинаги.")
	return b.String()
}

// forget deletes the memories shown with these texts. A memory found by its text in the question:
// what the person saw is what is deleted.
func (o *Orchestrator) forget(ctx context.Context, userID uuid.UUID, texts []string) string {
	memories, err := o.db.Queries.GetMemories(ctx, db.GetMemoriesParams{UserID: userID})
	if err != nil {
		slog.WarnContext(ctx, "could not read the memories to forget one", "err", err)
		return "Не успях да прочета спомените (грешка в базата). Опитай пак след малко. Нищо не е изтрито."
	}
	var forgot, gone []string
	for _, text := range texts {
		deleted := false
		for _, m := range memories {
			if shownMemory(m.Content) != text {
				continue
			}
			n, err := o.db.Queries.DeleteMemory(ctx, db.DeleteMemoryParams{ID: m.ID, UserID: userID})
			if err != nil {
				slog.WarnContext(ctx, "could not delete a memory", "memory_id", m.ID, "err", err)
				return "Не успях да изтрия спомена (грешка в базата). Опитай пак след малко."
			}
			deleted = deleted || n > 0
		}
		if deleted {
			forgot = append(forgot, text)
			metrics.MemoryForget.WithLabelValues("forgot").Inc()
			slog.InfoContext(ctx, "a memory was forgotten at the person's request")
		} else {
			gone = append(gone, text)
			metrics.MemoryForget.WithLabelValues("gone").Inc()
		}
	}
	var b strings.Builder
	if len(forgot) > 0 {
		b.WriteString("Забравих ✅\n")
		for _, text := range forgot {
			fmt.Fprintf(&b, "„%s“\n", text)
		}
	}
	if len(gone) > 0 {
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString("Вече ги нямаше в спомените:\n")
		for _, text := range gone {
			fmt.Fprintf(&b, "„%s“\n", text)
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// shownMemory is a memory as the question shows it: on one line.
func shownMemory(content string) string {
	return strings.Join(strings.Fields(content), " ")
}

// matchingMemories are the memories that share the most words with what is to be forgotten
// (jobs.SameWord: "обичам" finds "обича"), in the order of GetMemories (the newest first).
func matchingMemories(memories []db.Memory, what string) []db.Memory {
	want := jobs.ForgetWords(what)
	var best []db.Memory
	bestScore := 0
	for _, m := range memories {
		words := jobs.ForgetWords(m.Content)
		score := 0
		for _, w := range want {
			for _, mw := range words {
				if jobs.SameWord(w, mw) {
					score++
					break
				}
			}
		}
		switch {
		case score == 0:
		case score > bestScore:
			best, bestScore = []db.Memory{m}, score
		case score == bestScore:
			best = append(best, m)
		}
	}
	return best
}
