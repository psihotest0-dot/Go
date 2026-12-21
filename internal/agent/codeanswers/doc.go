// Package codeanswers has the answers the code gives instead of the model: a question whose answer is
// in a table or in a folder ("какви книги имам?", "успя ли?", "откъде знаеш?"), and a request that
// must be done exactly as it was said (a bill, a reminder, a task over many documents).
//
// First asks them in their order (codeanswers.go) and the first that answers is the answer of the
// turn. Each one is a file of its own: the words it recognizes, what it reads and what it says.
//
// The package is below internal/agent and knows nothing of the turn: the agent gives it what it
// works with (Answers) and the message of the person with the conversation before it (Input),
// without the notes the server puts next to the message for the model.
package codeanswers
