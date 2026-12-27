package taskrun

import (
	"context"
	"log/slog"

	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/llm"
)

// GUIDE_LLM=deepseek: a guide from pages of the internet (KindResearch) is written by the paid model. The
// local one mixes up words when it translates a foreign page ("лайка" became "мащерка"). Off by default: the
// project is for a local model, and the owner turns the paid roads on by their switches (2026-12-24). Every
// other task, over the person's own documents and books, stays with the local model whatever the switch says,
// but for the summary of a whole book, which has a switch of its own (BOOK_LLM, P197).

type (
	// guideKey marks the context of a step of a guide (asGuide).
	guideKey struct{}
	// bookKey marks the context of a step of the summary of a book (asBook).
	bookKey struct{}
)

// WithBookModel lets paid write the summaries of whole books; nil: the model of the other tasks does.
func (r *Runner) WithBookModel(paid llm.LLMClient) *Runner {
	r.book = paid
	return r
}

// PaidBooks tells whether the summaries of books are written by a paid model.
func (r *Runner) PaidBooks() bool { return r.book != nil }

// asBook marks the requests of ctx as those of the summary of a book.
func asBook(ctx context.Context) context.Context {
	return context.WithValue(ctx, bookKey{}, true)
}

// WithGuideModel lets paid write the guides; nil: the model of the other tasks does.
func (r *Runner) WithGuideModel(paid llm.LLMClient) *Runner {
	r.guide = paid
	return r
}

// PaidGuides tells whether the guides are written by a paid model.
func (r *Runner) PaidGuides() bool { return r.guide != nil }

// asGuide marks the requests of ctx as those of a guide.
func asGuide(ctx context.Context) context.Context {
	return context.WithValue(ctx, guideKey{}, true)
}

// projectKey keeps in the context who writes a section of a plan of a business or a program: its projectPen.
type projectKey struct{}

// projectPen is who writes a section of a plan of a business (project.go) or a program (program.go): the paid
// model, nil for none; local counts the answers the local one gave. whole: the last answer was ended by the model
// and not by the limit of its length. paidTokens bounds the answer of the paid model, 0: the bound of the request.
type projectPen struct {
	paid       llm.LLMClient
	paidTokens int
	local      int
	whole      bool
}

// ended keeps how the answer resp ended.
func (p *projectPen) ended(resp openai.ChatCompletionResponse) {
	if p != nil {
		p.whole = len(resp.Choices) > 0 && resp.Choices[0].FinishReason == openai.FinishReasonStop
	}
}

// chat sends one request to the model of the task. When the paid one does not answer (no money left for the
// day, no network) the local one does, so that a guide is never left half written.
func (r *Runner) chat(ctx context.Context, req openai.ChatCompletionRequest) (openai.ChatCompletionResponse, error) {
	var paid llm.LLMClient
	pen, _ := ctx.Value(projectKey{}).(*projectPen)
	if guide, _ := ctx.Value(guideKey{}).(bool); guide && r.guide != nil {
		paid = r.guide
	} else if book, _ := ctx.Value(bookKey{}).(bool); book && r.book != nil {
		paid = r.book
	} else if pen != nil && pen.paid != nil {
		paid = pen.paid
	}
	if paid != nil {
		asked := req
		if pen != nil && pen.paidTokens > 0 {
			//lint:ignore SA1019 the paid model reads max_tokens too.
			asked.MaxTokens = pen.paidTokens
		}
		resp, err := paid.Chat(ctx, asked)
		if err == nil && len(resp.Choices) > 0 && cleanAnswer(resp.Choices[0].Message.Content) != "" {
			pen.ended(resp)
			return resp, nil
		}
		if ctx.Err() != nil {
			return resp, ctx.Err()
		}
		slog.Warn("the paid model did not write a step of a task, the local one does", "error", err)
	}
	if pen != nil {
		pen.local++
	}
	resp, err := r.llm.Chat(llm.WithBackground(ctx), req)
	if err != nil {
		r.leaveIfAway(ctx)
	}
	pen.ended(resp)
	return resp, err
}
