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
// other task, over the person's own documents and books, stays with the local model whatever the switch says.

type guideKey struct{}

// WithGuideModel lets paid write the guides; nil: the model of the other tasks does.
func (r *Runner) WithGuideModel(paid llm.LLMClient) *Runner {
	r.guide = paid
	return r
}

// asGuide marks the requests of ctx as those of a guide.
func asGuide(ctx context.Context) context.Context {
	return context.WithValue(ctx, guideKey{}, true)
}

type projectKey struct{}

// projectPen is who writes a section of a plan of a business (project.go) or a program (program.go): the paid
// model, nil for none; local counts the answers the local one gave. whole: the last answer was ended by the model
// and not by the limit of its length.
type projectPen struct {
	paid  llm.LLMClient
	local int
	whole bool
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
	} else if pen != nil && pen.paid != nil {
		paid = pen.paid
	}
	if paid != nil {
		resp, err := paid.Chat(ctx, req)
		if err == nil && len(resp.Choices) > 0 && cleanAnswer(resp.Choices[0].Message.Content) != "" {
			pen.ended(resp)
			return resp, nil
		}
		if ctx.Err() != nil {
			return resp, ctx.Err()
		}
		slog.Warn("the paid model did not write a step of a guide or a plan, the local one does", "error", err)
	}
	if pen != nil {
		pen.local++
	}
	resp, err := r.llm.Chat(llm.WithBackground(ctx), req)
	pen.ended(resp)
	return resp, err
}
