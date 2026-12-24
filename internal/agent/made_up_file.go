package agent

import (
	"maps"
	"strings"

	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/asks"
)

// "Напиши разказ за фар и го запази": the first round has only write_file and must call it (P183).
//
// Left to the model it opened the file tools first and wrote the story in the round after them. Two things
// went wrong there (2026-12-24, the local model):
//
//   - the story was of what they had talked about before: 8 of 8 times the lighthouse became the desert planet
//     of a novel. "Фар" alone is a word it hardly knows - with no talk at all it wrote of a headlight, of a
//     scarf and of somebody called Фар - and it filled the gap from the talk. Two other short subjects of
//     twelve went the same way;
//   - 4 stories of 12 were told in the chat, with no file and no word about it.
//
// With the note, with one field in the call where it first says what the text is about, and with write_file
// at once: 14 lighthouses of 16, nothing of his in 77 texts, and a file every time.

// madeUpNote is what the model is told when the text is about what the message names.
const madeUpNote = "[Note for the assistant, not written by the user: this text is made up for a reader who knows neither of you. It is about exactly what he names, and nothing else: " +
	"no person, place, interest or thing you know about him, nothing of what you two talked about before, and not him as its hero. " +
	"A word he writes with a small letter is the thing that word means in Bulgarian, never the name of a person.]"

// madeUpAbout is the field of write_file for that: the call is written in the order of the names of its
// fields, so it comes before the text ("about" before "content"). Asked there what the word means, as a dictionary
// says it, the local model was worse: 3 lighthouses of 9, the others a farm, a fence, "a point of concentration".
// Some words it does not know at all, asked by themselves either: бухал, шейна, плашило, воденица. No note helps.
const madeUpAbout = "Първо това, преди текста: за какво се разказва - какво е то, както го знае всеки, и къде се намира. Едно изречение на български, без думи за файл или папка."

// madeUpName is for the name of the file: with the example of the tool, "notes.md", a tale was kept as
// "prikazka.txt" and a song as "moreto.txt".
const madeUpName = "Името на файла: кратко, на езика на молбата и с нейните букви, с окончание .md или .txt."

// setMadeUp records what the message says of a made-up text for a file.
func (t *turnState) setMadeUp(asked asks.MadeUp) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.madeUp = asked
}

// madeUpAsked is that, asks.NoMadeUp for none.
func (t *turnState) madeUpAsked() asks.MadeUp {
	if t == nil {
		return asks.NoMadeUp
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.madeUp
}

// writesMadeUp tells whether the turn begins with write_file for such a text.
func writesMadeUp(turn *turnState, tools []openai.Tool) bool {
	return turn.madeUpAsked() != asks.NoMadeUp && (hasTool(tools, filesStubTool) || hasTool(tools, writeFileTool))
}

// madeUpFor is what the message asks for, when nothing else is to be done with it first: noted is its text
// with the notes the turn already has.
func madeUpFor(message, noted string) asks.MadeUp {
	if strings.Contains(noted, nothingToKeep) || strings.Contains(noted, nothingToAddTo) {
		return asks.NoMadeUp
	}
	return asks.ForMadeUpFile(withoutClosingNote(message))
}

// madeUpTool is the write_file of the first round: with the name the message gives for the file ("есе.md" was
// once kept as "есе_за_четенето.md"), and with the field for what the text is about, unless it is about him.
func madeUpTool(asked asks.MadeUp, message string) []openai.Tool {
	only := onlyTool(fileToolDefinitions(), writeFileTool)
	function := *only[0].Function
	schema := maps.Clone(function.Parameters.(map[string]any))
	fields := maps.Clone(schema["properties"].(map[string]any))
	name := map[string]any{"type": "string", "description": madeUpName}
	if given := asks.FileToMake(message); given != "" {
		name["enum"] = []string{given}
	}
	fields["name"] = name
	if asked == asks.MadeUpOfThing {
		fields["about"] = map[string]any{"type": "string", "description": madeUpAbout}
		schema["required"] = append([]string{"about"}, schema["required"].([]string)...)
	}
	schema["properties"] = fields
	function.Parameters = schema
	return []openai.Tool{{Type: only[0].Type, Function: &function}}
}
