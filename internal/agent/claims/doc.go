// Package claims reads what an answer of the model says it did: that it wrote or removed a file,
// looked in the library or on the internet, remembered something, kept a bill or a reminder, works
// on after the answer, or extracted a source. Each check is a plain filter over the words of the
// answer, measured on real answers (the story of each is at the top of its file), and each comes
// with the line the server puts under an answer whose claim nothing backs.
//
// The package knows the words and nothing else: what the turn called, the retries with the tools
// of the place, and the order of the checks are in internal/agent (claim_*.go, guard_*.go,
// files_status.go). What the person's message asks for is in internal/agent/asks.
package claims
