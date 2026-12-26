package agent

import (
	"regexp"
	"slices"
)

// Whether something weighs on him: then she does not end with a question, makes no reproach, brings up no
// light thing of his and does not think ahead of a plan - she listens.
//
// The words of the code (heavyWords) caught 5 feelings of 45 and took "починах си доста добре" for a death.
// The gate of the books names the kind of the message anyway (books_lift.go, P198), with the talk before it:
// 39 of 45 caught, 39 of the 46 said right, and none the words had caught was lost (P170, 2026-12-26,
// go-monolith-backups\measurements\feelings_by_kind_2026-12-26: messages the text of the gate was not written
// on, and invented ones). So the kind decides when the gate was asked, the words when it was not.

// heavyWords: he is sad, low or venting.
var heavyWords = regexp.MustCompile(`(?i)(?:тъж|самот|депрес|плач|разплак|отчая|зле ми|кофти ми|гадно ми|тежко ми|не ми се живее|мъка|нещаст|умор|измор|стрес|боли ме|болен|болна|почина|погреб|загубих|ядосан|ядосана|бесен|нерви|писна ми|не издържам)`)

// heavyKinds are the kinds of the gate that say it.
var heavyKinds = []string{"heavy_feeling", "life_problem", "health"}

// setKind keeps what kind of message the gate of the books read.
func (t *turnState) setKind(kind string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.kind = kind
}

// kindRead is the kind of the message, "" when the gate was not asked or gave no answer.
func (t *turnState) kindRead() string {
	if t == nil {
		return ""
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.kind
}

// weighsOnHim tells whether something weighs on him in message.
func (t *turnState) weighsOnHim(message string) bool {
	if kind := t.kindRead(); kind != "" {
		return slices.Contains(heavyKinds, kind)
	}
	return heavyWords.MatchString(message)
}
