package codeanswers

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"go-monolith/internal/db"
	"go-monolith/internal/retrieval"
	"go-monolith/internal/textutil"
)

// "Какви книги имам?" and "какви спомени имаш за мен?" (P130): the overview of the person's own
// things is answered by the code from the tables, as the reminders and the diary are. The model got
// the names of all the books from list_documents (~200 of them, thousands of tokens) and retold a
// few; for the memories it searched a handful and the person could not see the rest ("не успявам да
// видя записаните спомени…", 2026-10-30). A question about a topic ("какви книги имаш за
// медицина?", "имаш ли книгата …?", "какво помниш за ваканцията?") stays with the model and its
// tools: it needs the search.

// ownThingsAskMaxRunes: a longer message carries more than the question (the longest real one, of
// 2026-10-30, has 85).
const ownThingsAskMaxRunes = 120

var (
	// libraryOverviewAsk: what the library holds, as a whole.
	libraryOverviewAsk = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:` +
		// Books only: "какви файлове имаш?" is about her own folder (the files tool).
		`(?:какви|кои|колко)\s+(?:книги|книжки)\s+(?:имам|имаш|имаме|разполагаш|(?:има|са)\s+в(?:ъв)?\s+(?:библиотеката|базата))|` +
		`с\s+(?:какво|какви\s+(?:книги|данни|материали))\s+разполагаш|` +
		`какво\s+(?:има|имаш|имам)\s+в(?:ъв)?\s+(?:библиотеката|базата|твоята\s+база)|` +
		`покажи(?:\s+ми)?\s+(?:книгите|библиотеката)|` +
		`what\s+books\s+do\s+(?:i|you|we)\s+have|what(?:'s|\s+is)\s+in\s+(?:my|the|your)\s+library` +
		`)(?:[^\p{L}]|$)`)
	// memoryOverviewAsk: what she remembers about the person, as a whole.
	memoryOverviewAsk = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:` +
		`(?:какви|кои|колко)\s+(?:записани\s+)?спомени|` +
		`покажи(?:\s+ми)?\s+(?:всички\s+)?(?:записаните\s+|твоите\s+|си\s+)?спомени\p{L}*|` +
		`какво\s+(?:помниш|знаеш|си\s+запомнила|си\s+записала)\s+за\s+мен|` +
		`what\s+do\s+you\s+(?:remember|know)\s+about\s+me|(?:list|show)\s+(?:me\s+)?(?:my|your|the)\s+memories` +
		`)(?:[^\p{L}]|$)`)
	// ownThingsTopic: the question names a topic ("… за медицина", "… по психология", "about X"):
	// the search answers it. "за мен", "за теб" are no topic.
	ownThingsTopic = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:за|по|от|относно|about|on)\s+(\p{L}+)`)
)

// ownThingsNoTopic are the words after "за/по/от" that are no topic.
var ownThingsNoTopic = map[string]bool{
	"мен": true, "теб": true, "нас": true, "себе": true, "me": true, "you": true, "us": true,
	"сега": true, "момента": true, "днес": true, "now": true,
}

// namesTopic tells whether the message asks about a topic, not about the whole.
func namesTopic(m string) bool {
	for _, match := range ownThingsTopic.FindAllStringSubmatch(m, -1) {
		if !ownThingsNoTopic[strings.ToLower(match[1])] {
			return true
		}
	}
	return false
}

// ownThingsAsk is the message cut to what the detectors read, "" when it is too long.
func ownThingsAsk(message string) string {
	m := strings.TrimSpace(message)
	if utf8.RuneCountInString(m) > ownThingsAskMaxRunes {
		return ""
	}
	return m
}

// asksLibraryOverview tells whether the message asks what the library holds, as a whole.
func asksLibraryOverview(message string) bool {
	m := ownThingsAsk(message)
	return m != "" && libraryOverviewAsk.MatchString(m) && !namesTopic(m)
}

// asksMemoryOverview tells whether the message asks what she remembers about the person, as a whole.
func asksMemoryOverview(message string) bool {
	m := ownThingsAsk(message)
	return m != "" && memoryOverviewAsk.MatchString(m) && !namesTopic(m)
}

// categoryNames are the categories of the books as the answer names them (config.FileCategories).
var categoryNames = map[string]string{
	"programming": "Програмиране", "medicine": "Медицина", "economics": "Икономика", "law": "Право",
	"psychology": "Психология", "literature": "Литература", "philosophy": "Философия",
	"self_help": "Личностно развитие", "history": "История", "general": "Общи",
}

// libraryOverviewNewest is how many of the newest books the overview names.
const libraryOverviewNewest = 5

// libraryOverviewAnswer is the answer of the code to "какви книги имам?", or "".
func (a *Answers) libraryOverviewAnswer(ctx context.Context, userID uuid.UUID, message string) string {
	if a.DB == nil || !asksLibraryOverview(message) {
		return ""
	}
	files, err := a.DB.Queries.GetIngestedFiles(ctx, userID)
	if err != nil {
		slog.ErrorContext(ctx, "could not read the library for the overview", "err", err)
		return "" // the model answers with its tool
	}
	return libraryOverviewText(files, a.bookNames(ctx, userID))
}

// libraryOverviewText is the overview of the library: the books by category with their count, the
// newest ones by name, those still being read, those with a part that could not be read. files come newest first (GetIngestedFiles).
func libraryOverviewText(files []db.IngestedFile, names retrieval.BookNames) string {
	if len(files) == 0 {
		return "Библиотеката ти още е празна. Качи книга или документ (във Flet: таба „Файлове“) или ми прати линк с „добави в библиотеката“."
	}
	counts := map[string]int{}
	waiting := 0
	for _, f := range files {
		counts[f.Category]++
		if f.Status != "completed" {
			waiting++
		}
	}
	cats := make([]string, 0, len(counts))
	for c := range counts {
		cats = append(cats, c)
	}
	sort.Slice(cats, func(i, j int) bool {
		if counts[cats[i]] != counts[cats[j]] {
			return counts[cats[i]] > counts[cats[j]]
		}
		return cats[i] < cats[j]
	})

	var b strings.Builder
	fmt.Fprintf(&b, "В библиотеката ти има %d %s:\n", len(files), plural(len(files), "книга или документ", "книги и документа"))
	for _, c := range cats {
		name := categoryNames[c]
		if name == "" {
			name = c
		}
		fmt.Fprintf(&b, "• %s — %d\n", name, counts[c])
	}
	b.WriteString("\nПоследно добавени:\n")
	for i, f := range files {
		if i == libraryOverviewNewest {
			break
		}
		line := fmt.Sprintf("%d. %s", i+1, names.ForPerson(f.FileName))
		if f.CreatedAt.Valid {
			line += " (" + f.CreatedAt.Time.Format("02.01.2006") + ")"
		}
		b.WriteString(line + "\n")
	}
	if waiting > 0 {
		fmt.Fprintf(&b, "\n%d от тях още %s.\n", waiting,
			plural(waiting, "се обработва или не е прочетен докрай", "се обработват или не са прочетени докрай"))
	}
	b.WriteString(unreadBooksText(files, names))
	b.WriteString("\nПитай „Кои книги имам по психология?“, „Кои книги са на български?“ или „Имаш ли книга на …?“ — изброявам ги всичките.")
	return b.String()
}

// unreadBooksMax is how many of the books with an unread part the overview names.
const unreadBooksMax = 5

// unreadBooksText names the ready books of which a part could not be read (ingest.Unread), and the
// part; "" when there are none.
func unreadBooksText(files []db.IngestedFile, names retrieval.BookNames) string {
	var b strings.Builder
	n := 0
	for _, f := range files {
		if f.Status != "completed" || f.UnreadParts == "" {
			continue
		}
		if n++; n <= unreadBooksMax {
			fmt.Fprintf(&b, "• %s — %s\n", names.ForPerson(f.FileName), f.UnreadParts)
		}
	}
	if n == 0 {
		return ""
	}
	if n > unreadBooksMax {
		fmt.Fprintf(&b, "… и още %d — виждат се в таба „Файлове“ във Flet.\n", n-unreadBooksMax)
	}
	return "\nНепрочетени части (не ги намирам, като търся):\n" + b.String()
}

// memoryOverviewMax is how many memories the overview lists; memoryOverviewRunes cuts one.
const (
	memoryOverviewMax   = 25
	memoryOverviewRunes = 220
)

// memoryOverviewAnswer is the answer of the code to "какви спомени имаш за мен?", or "".
func (a *Answers) memoryOverviewAnswer(ctx context.Context, userID uuid.UUID, message string) string {
	if a.DB == nil || !asksMemoryOverview(message) {
		return ""
	}
	mems, err := a.DB.Queries.GetMemories(ctx, db.GetMemoriesParams{UserID: userID, Status: sql.NullString{String: "active", Valid: true}})
	if err != nil {
		slog.ErrorContext(ctx, "could not read the memories for the overview", "err", err)
		return ""
	}
	return memoryOverviewText(mems)
}

// memoryOverviewText lists the memories, the most important first and of the same importance the
// newest first (mems come newest first, GetMemories).
func memoryOverviewText(mems []db.Memory) string {
	if len(mems) == 0 {
		return "Още нямам записани спомени за теб. Кажи „Запомни, че …“ и ще го запиша."
	}
	sorted := make([]db.Memory, len(mems))
	copy(sorted, mems)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Importance > sorted[j].Importance })

	var b strings.Builder
	if len(mems) == 1 {
		b.WriteString("Помня за теб 1 нещо:\n")
	} else {
		fmt.Fprintf(&b, "Помня за теб %d неща (най-важните първо):\n", len(mems))
	}
	for i, m := range sorted {
		if i == memoryOverviewMax {
			fmt.Fprintf(&b, "… и още %d — всички са в таба „Памет“ във Flet.\n", len(sorted)-memoryOverviewMax)
			break
		}
		fmt.Fprintf(&b, "%d. %s\n", i+1, textutil.Fit(strings.Join(strings.Fields(m.Content), " "), memoryOverviewRunes))
	}
	b.WriteString("\nВъв Flet ги виждаш и поправяш в таба „Памет“; „Забрави, че …“ изтрива един.")
	return b.String()
}

// MaxListedNameRunes bounds one name: the names come from uploaded files.
const MaxListedNameRunes = 150
