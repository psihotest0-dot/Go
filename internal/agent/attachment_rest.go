package agent

import (
	"context"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"

	"go-monolith/internal/attachments"
	"go-monolith/internal/db"
)

// An attached file rests in Telegram (2027-01-01). The conversation there has no end and shows no list of its
// files, so the photo of a notice, asked about once, stayed for the 30 days of attachments.StaleAfter: its
// text was in every prompt and the local model was asked about every message whether it is about it. In eight
// days that was 34 questions, one of them right ("Какво пише тука?", at once) and two wrong ("Сега съм на
// физическото си работно място като шофьор…"), and "Прати ми мейл че това е проба" was taken for an order to
// mail the photo.
//
// So a file older than restsAfter is not seen by a turn of Telegram, unless his message, or one of the last
// before it, speaks of it: by a word for such a thing, by its name or by a word of its beginning. Then the turn
// is as it was before. Nothing is deleted. In the app the files of a conversation are shown and can be taken
// away there, and nothing changes.

const (
	restsAfter = 48 * time.Hour
	// spokenWithin and spokenMessages: "А кога?" goes on with "Какво пишеше на снимката?".
	spokenWithin   = 3 * time.Hour
	spokenMessages = 8
	// fileWordRunes is from how many letters on a word of a file is told from others, fileWordRoot how many of
	// them have to be the same: "квалификацията" is "КВАЛИФИКАЦИЯ".
	fileWordRunes = 7
	fileWordRoot  = 6
)

// attachedThing is a word for something that can be attached.
var attachedThing = regexp.MustCompile(`(?i)(?:^|\P{L})(?:сним(?:к|ч)\p{L}*|сканир\p{L}*|документ\p{L}*|файл\p{L}*|прикачен\p{L}*|закачен\p{L}*|качих|пратих\s+ти|изпратих\s+ти|` +
	`договор\p{L}*|фактур\p{L}*|бележка(?:та)?|бон(?:а|ът)?|рецепта(?:та)?|разписани\p{L}*|ценоразпис\p{L}*|плакат\p{L}*|брошур\p{L}*|листовк\p{L}*|формуляр\p{L}*|писмото|` +
	`pdf|word|docx?|epub|photos?|pictures?|scan\p{L}*|documents?|files?|attach\p{L}*|contract|invoice|receipt|letter)(?:\P{L}|$)`)

// speaksOfAttached tells whether a message may be about one of the files: too much is no harm, the local
// model is then asked as for a new file (attachment_turn.go).
func speaksOfAttached(message string, files []attachments.File) bool {
	if strings.HasPrefix(message, "📎") {
		return false // the record of an upload
	}
	if attachedThing.MatchString(message) {
		return true
	}
	roots := fileWordRoots(message)
	return len(roots) > 0 && slices.ContainsFunc(files, func(f attachments.File) bool {
		start := []rune(f.Content)
		for _, root := range fileWordRoots(f.Name + " " + string(start[:min(len(start), ofFileStartRunes)])) {
			if slices.Contains(roots, root) {
				return true
			}
		}
		return false
	})
}

// fileWordRoots are the beginnings of the long words of a text.
func fileWordRoots(text string) []string {
	var roots []string
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) }) {
		if word := []rune(w); len(word) >= fileWordRunes {
			roots = append(roots, string(word[:fileWordRoot]))
		}
	}
	return roots
}

// restFiles is the context of a turn of Telegram: without the files that rest, when there are such and nobody
// speaks of them. It runs before the message of the turn is stored.
func (o *Orchestrator) restFiles(ctx context.Context, userID uuid.UUID, session, message string) context.Context {
	if o.attachments == nil {
		return ctx
	}
	before := time.Now().Add(-restsAfter)
	list, err := o.attachments.List(ctx, userID, session)
	if err != nil || !slices.ContainsFunc(list, func(f attachments.Info) bool { return f.UpdatedAt.Before(before) }) {
		return ctx // the turn reads them again and says what is wrong
	}
	files, err := o.attachments.Files(ctx, userID, session)
	if err != nil {
		return ctx
	}
	files = slices.DeleteFunc(files, func(f attachments.File) bool { return !f.UpdatedAt.Before(before) })
	if speaksOfAttached(message, files) {
		return ctx
	}
	last, err := o.db.Queries.GetMessagesBySession(ctx, db.GetMessagesBySessionParams{UserID: userID, SessionID: session, Limit: spokenMessages})
	if err != nil {
		slog.WarnContext(ctx, "could not read whether he speaks of an older file; it stays in the turn", "err", err)
		return ctx
	}
	if slices.ContainsFunc(last, func(m db.Message) bool {
		return m.Role == "user" && m.CreatedAt.Valid && time.Since(m.CreatedAt.Time) < spokenWithin && speaksOfAttached(m.Content, files)
	}) {
		return ctx
	}
	slog.InfoContext(ctx, "older attached files rest: nobody speaks of them", "files", len(files))
	return attachments.WithoutResting(ctx, before)
}
