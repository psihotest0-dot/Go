package agent

import (
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/agent/passport"
	"go-monolith/internal/agent/places"
)

// A page longer than the room the turn has for it (P176, package E, 2026-12-22). Its beginning was all the
// model saw: "А какво пише в последния раздел на страницата?" and a question about something in the middle
// of an article were answered with "виждам само началото" - when the answer was honest. Now the message
// says what of the page is shown:
//
//   - a question about something: the beginning, and the parts nearest to the question (places);
//   - a question about the end: the first lines, and the end;
//   - anything else ("прочети я и ми кажи най-важното"): the beginning, as before.
//
// The same holds for a page the model opened itself, after a search: the question is the person's message.

const (
	// pageHeadShare is the part of the room the beginning takes next to the parts found, pageTopShare next
	// to the end: the title and what the page is about.
	pageHeadShare, pageTopShare = 0.4, 0.15
	// pageGap stands for what is left out between two parts.
	pageGap = "\n[…]\n"
)

const (
	// pagePartsNote and pageEndNote tell the model what it sees of a page (pageCutNote: only its beginning).
	pagePartsNote = "\n\n[The page is longer than the room for it. Above are its beginning and the parts nearest to what the user asks; " +
		"[…] stands for what is left out, which you have not seen. If the answer is not above, say that you did not find it in the parts you read, " +
		"not that the page does not have it.]"
	pageEndNote = "\n\n[The page is longer than the room for it. Above are its first lines and its END; " +
		"[…] stands for what is left out between them, which you have not seen.]"
)

// WithPlaceRank lets a reranker find the place of a question in a page that does not fit
// (BOOKS_LIFT_RERANK_MODEL, the model that orders the passages of the books); without it the words do.
func (o *Orchestrator) WithPlaceRank(r places.Ranker) *Orchestrator {
	o.placeRank = r
	return o
}

// fitPage is the result of web_fetch cut to maxTokens by what the message asks, and the note that says
// what is left of the page. ok is false when the beginning is what is shown (fitToolResult).
func (o *Orchestrator) fitPage(ctx context.Context, res interface{}, maxTokens int) (cut, note string, ok bool) {
	wrapper, isMap := res.(map[string]interface{})
	if !isMap {
		return "", "", false
	}
	page, isMap := wrapper["result"].(map[string]interface{})
	if !isMap {
		return "", "", false
	}
	content, _ := page["content"].(string)
	question := withoutLinks(strings.TrimSpace(withoutClosingNote(currentQuery(ctx))))
	atEnd := asks.ForTheEnd(question)
	if content == "" || !atEnd && len(places.Words(question)) == 0 {
		return "", "", false
	}
	note = pagePartsNote
	if atEnd {
		note = pageEndNote
	}
	render := func(text string) string {
		shown, whole := maps.Clone(page), maps.Clone(wrapper)
		shown["content"] = text
		whole["result"] = shown
		raw, err := json.Marshal(whole)
		if err != nil {
			return ""
		}
		return string(raw)
	}
	room := (maxTokens-estimateTokens(note))*bytesPerToken - len(render(""))
	if room < minToolResultTokens*bytesPerToken {
		return "", "", false
	}
	blocks := places.Blocks(places.PageLines(content))
	var shown []int
	if atEnd {
		shown = endOfPage(blocks, room)
	} else if shown = o.partsOfPage(ctx, question, blocks, room); shown == nil {
		return "", "", false
	}
	cut = render(joinBlocks(blocks, shown))
	if cut == "" || estimateTokens(cut)+estimateTokens(note) > maxTokens {
		return "", "", false
	}
	return cut, note, true
}

// blockCost is what a block takes in the JSON of the result, with a gap after it.
func blockCost(b places.Block) int {
	raw, err := json.Marshal(b.Text)
	if err != nil {
		return len(b.Text)
	}
	return len(raw) + len(`\n[…]\n`)
}

// headOfPage are the first blocks that fit in room bytes, and what they take.
func headOfPage(blocks []places.Block, room int) (shown []int, used int) {
	for i, b := range blocks {
		if used+blockCost(b) > room {
			break
		}
		shown, used = append(shown, i), used+blockCost(b)
	}
	return shown, used
}

// endOfPage are the first lines of a page and its last blocks.
func endOfPage(blocks []places.Block, room int) []int {
	shown, used := headOfPage(blocks, int(float64(room)*pageTopShare))
	from := len(shown)
	for i := len(blocks) - 1; i >= from; i-- {
		if used+blockCost(blocks[i]) > room {
			break
		}
		shown, used = append(shown, i), used+blockCost(blocks[i])
	}
	slices.Sort(shown)
	return shown
}

// partsOfPage are the beginning of a page and the blocks nearest to the question, the nearest one with
// the blocks around it; nil when nothing tells which are near.
func (o *Orchestrator) partsOfPage(ctx context.Context, question string, blocks []places.Block, room int) []int {
	order := nearestPlaces(ctx, o.placeRank, "page", question, blocks)
	if len(order) == 0 {
		return nil
	}
	shown, used := headOfPage(blocks, int(float64(room)*pageHeadShare))
	wanted := append([]int{order[0], order[0] + 1, order[0] - 1}, order[1:]...)
	for _, i := range wanted {
		if i < 0 || i >= len(blocks) || slices.Contains(shown, i) {
			continue
		}
		if used+blockCost(blocks[i]) > room {
			break
		}
		shown, used = append(shown, i), used+blockCost(blocks[i])
	}
	slices.Sort(shown)
	return shown
}

// nearestPlaces is places.Nearest with its record in the passport of the answer: what is the kind of the
// text ("page", "file").
func nearestPlaces(ctx context.Context, r places.Ranker, what, question string, blocks []places.Block) []int {
	start := time.Now()
	order, ranked, err := places.Nearest(ctx, r, question, blocks)
	if err != nil {
		slog.WarnContext(ctx, "the parts of a long text could not be ranked; the words of the question decide", "err", err)
		passport.From(ctx).Failed(passport.StepPlaces, start)
		return order
	}
	passport.From(ctx).Mark(passport.StepPlaces, passport.Used, what, len(blocks), start)
	slog.InfoContext(ctx, "the place of a question in a long text", "text", what, "parts", len(blocks), "ranked", ranked, "ms", time.Since(start).Milliseconds())
	return order
}

// joinBlocks is the text of the blocks shown, in their order, with a gap where some are left out.
func joinBlocks(blocks []places.Block, shown []int) string {
	if len(shown) == 0 {
		return ""
	}
	var b strings.Builder
	last := -1
	for _, i := range shown {
		switch {
		case last < 0 && i > 0:
			b.WriteString(strings.TrimPrefix(pageGap, "\n"))
		case i > last+1:
			b.WriteString(pageGap)
		case last >= 0:
			b.WriteByte('\n')
		}
		b.WriteString(blocks[i].Text)
		last = i
	}
	if last < len(blocks)-1 {
		b.WriteString(strings.TrimSuffix(pageGap, "\n"))
	}
	return b.String()
}
