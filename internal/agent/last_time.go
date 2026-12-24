package agent

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"

	"go-monolith/internal/db"
	"go-monolith/internal/pastday"
	"go-monolith/metrics"
)

// "За какво говорихме миналия път?" names no subject, no day and no talk. It was given the newest archived
// conversations, and since 12.12 the two talk in two open ones: "the last time" was one of weeks before. Now it
// is the last sitting before the one of now, in whichever conversation it was: messages with no pause of
// timeGapNoteAfter between them. Only a question that names the archive still gets the list of it.

const (
	// lastTimeRows is how many of the newest messages the sittings are looked for in.
	lastTimeRows = 400
	// lastTimeEnough: a last sitting shorter than so many messages goes with the ones before it, at most
	// lastTimeSittings in all: "Какво пише тука?" under a photo is hardly what he asks about.
	lastTimeEnough   = 6
	lastTimeSittings = 3
)

// namesTheArchive: he asks about the archived conversations themselves.
var namesTheArchive = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:архив\p{L}*|стар(?:ия|ият|ите|и)|archived?|old)(?:[^\p{L}]|$)`)

// lastTimeNote is the note for a question about the last time they talked.
func (o *Orchestrator) lastTimeNote(ctx context.Context, ask pastAsk) string {
	newest, err := o.db.Queries.LatestSpokenMessages(ctx, db.LatestSpokenMessagesParams{
		UserID: ask.userID, Before: ask.now, Place: anyTalk, Current: ask.session, RowLimit: lastTimeRows,
	})
	if err != nil {
		slog.WarnContext(ctx, "could not read the last time they talked", "err", err)
		metrics.ArchiveRecall.WithLabelValues("error").Inc()
		return ""
	}
	sittings := earlierSittings(newest, ask)
	if len(sittings) == 0 {
		metrics.ArchiveRecall.WithLabelValues("empty").Inc()
		return archiveNoteStart + ". The code looked: there is none before this one. Say so plainly. What is in this conversation " +
			"above you may use; never invent an earlier conversation or what was said in it." + archiveSearchDone + "]"
	}
	metrics.ArchiveRecall.WithLabelValues("latest").Inc()
	var b strings.Builder
	fmt.Fprintf(&b, "%s without naming a subject. Now it is %s. The last time the two of you talked before this conversation was %s. "+
		"The code read what was said then:\n%s", archiveNoteStart, pastday.Name(ask.now, ask.now, ask.loc),
		sittingName(sittings[0], ask), dayLines(sittings[0], ask, true))
	if len(sittings) > 1 {
		b.WriteString("\nThat was short. The times before it, the newest first:\n")
		for _, s := range sittings[1:] {
			fmt.Fprintf(&b, "\n%s:\n%s", sittingName(s, ask), dayLines(s, ask, true))
		}
	}
	b.WriteString("\nAnswer from these lines alone: when that last time was, where, and what you talked about - the few things that matter, " +
		"in your own words, as one who was there, not the whole list and not the hours. What is in this conversation above is the talk of now " +
		"and not the last time. Never invent what was said." + archiveSearchDone + "]")
	return b.String()
}

// sittingName is the day and the hours of a sitting: without them a talk of two in the afternoon was told as one
// of "вчера вечерта", with the short one that came after it.
func sittingName(s []db.ListSpokenMessagesRow, ask pastAsk) string {
	from, to := s[0].CreatedAt.In(ask.loc), s[len(s)-1].CreatedAt.In(ask.loc)
	return fmt.Sprintf("%s, from %s to %s", pastday.Name(from, ask.now, ask.loc), from.Format("15:04"), to.Format("15:04"))
}

// earlierSittings are the sittings before the one of now, the newest first and each in the order it was said.
// The one of now are the messages of this conversation that lead to the question without a pause: a talk in
// Telegram that ended a minute ago is the last time for a question asked in the app.
func earlierSittings(newest []db.LatestSpokenMessagesRow, ask pastAsk) [][]db.ListSpokenMessagesRow {
	var before []db.ListSpokenMessagesRow
	next, now := ask.now, true
	for _, r := range newest {
		if r.SessionID == ask.session && now {
			if now = next.Sub(r.CreatedAt) < timeGapNoteAfter; now {
				next = r.CreatedAt
				continue
			}
		}
		before = append(before, db.ListSpokenMessagesRow(r))
	}
	var out [][]db.ListSpokenMessagesRow
	n := 0
	for i, r := range before {
		if i == 0 || before[i-1].CreatedAt.Sub(r.CreatedAt) >= timeGapNoteAfter {
			if n >= lastTimeEnough || len(out) == lastTimeSittings {
				break
			}
			out = append(out, nil)
		}
		out[len(out)-1] = append(out[len(out)-1], r)
		n++
	}
	for _, s := range out {
		slices.Reverse(s)
	}
	return out
}
