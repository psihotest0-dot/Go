// Package asks reads what a message of the person asks for: a yes, a no or a stop, work on every one
// of many things, a change of a file, the links it has. Each is a plain filter over the words,
// measured on real messages; a false alarm costs little where it is used.
//
// It is the other side of internal/agent/claims, which reads the words of the answer. The package
// knows the words and nothing else: whoever asks gives it the message as the person wrote it,
// without the notes the server puts next to it for the model.
package asks
