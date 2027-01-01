package attachments

import (
	"context"
	"time"
)

// restingKey is where a context keeps the time before which an attached file rests.
type restingKey struct{}

// WithoutResting is a context in which Files and List leave out what was attached before the given time: to
// the turn that runs in it the conversation has no such file. Find still gives one by its name.
func WithoutResting(ctx context.Context, before time.Time) context.Context {
	return context.WithValue(ctx, restingKey{}, before)
}

// rests tells whether a file attached at the given time is left out in ctx.
func rests(ctx context.Context, attached time.Time) bool {
	before, ok := ctx.Value(restingKey{}).(time.Time)
	return ok && attached.Before(before)
}
