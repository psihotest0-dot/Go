package passport

import (
	"time"

	"go-monolith/internal/db"
)

// The map of the tools (P182, the owner, 2026-12-22: "нещо подобно като картата на отговорите"). The map
// of an answer (passport.go) shows the way of ONE answer; this one shows everything Lili works with at
// once: the tools of the model, the answers of the code, the steps of the way and what she does by
// herself. For each: how a message comes to it, how many times it was used, when last, how it ended,
// and what the review of the tools found (P176, P179, P180).
//
// The counts are read from the passports of the answers each time, so they never go stale; the roads and
// what the review found are written by hand in map_notes.go. map_test.go fails for a tool, an
// answer of the code or a job without a road there, so nothing is left off the map.

// The groups of the map.
const (
	MapTools = "tools"
	MapCode  = "code"
	MapSteps = "steps"
	MapSelf  = "self"
)

// MapJob is the kind of an entry of MapSelf; the kinds of the others are db.WaysOf….
const MapJob = "job"

// unknownTool is the label of a tool name the server does not know.
const unknownTool = "unknown"

// mapState is what the review says of an entry.
type mapState string

const (
	// mapWorks: measured, and right.
	mapWorks mapState = "works"
	// mapWeak: it works, with a weakness that is known (mapNote.left).
	mapWeak mapState = "weak"
	// mapUnmeasured: no review has looked at it on its own.
	mapUnmeasured mapState = "unmeasured"
)

// mapNote is what is known by hand of an entry of the map.
type mapNote struct {
	// road says how a message comes to it, in the words of the person.
	road string
	// measured is the day of the last measurement ("2026-12-23"), "" for none, score its result.
	measured, score string
	// found is what the review found and what was done about it, left what is still weak.
	found, left string
}

// state follows from the rest, so it cannot say another thing than they do.
func (n mapNote) state() mapState {
	switch {
	case n.measured == "":
		return mapUnmeasured
	case n.left != "":
		return mapWeak
	}
	return mapWorks
}

// MapEntry is one line of the map as the client gets it.
type MapEntry struct {
	Kind  string `json:"kind"`
	ID    string `json:"id"`
	Title string `json:"title"`
	// Part is the part of the way of a step, "" for the rest.
	Part     string   `json:"part,omitempty"`
	On       bool     `json:"on"`
	Road     string   `json:"road,omitempty"`
	State    mapState `json:"state"`
	Measured string   `json:"measured,omitempty"`
	Score    string   `json:"score,omitempty"`
	Found    string   `json:"found,omitempty"`
	Left     string   `json:"left,omitempty"`
	// Used is how many times it did its work (a tool: how many times it was called), Forced in how many
	// answers the code required the tool, Last when it was last used.
	Used   int        `json:"used"`
	Forced int        `json:"forced,omitempty"`
	Last   *time.Time `json:"last,omitempty"`
	// Results counts how it ended: the results of a tool, the states of a step. The calls from before
	// the passports have no result.
	Results map[string]int `json:"results,omitempty"`
	MeanMS  int64          `json:"mean_ms,omitempty"`
}

// MapGroup is a part of the map.
type MapGroup struct {
	ID      string     `json:"id"`
	Title   string     `json:"title"`
	About   string     `json:"about"`
	Entries []MapEntry `json:"entries"`
}

// Map is what GET /ways/map returns.
type Map struct {
	// Days is the window that was asked for, 0 for everything.
	Days int `json:"days"`
	// Answers is how many answers of the window have a passport; First is when the oldest was given.
	Answers int        `json:"answers"`
	First   *time.Time `json:"first,omitempty"`
	Groups  []MapGroup `json:"groups"`
}

// toolsOfTheMap are the names of the tools in the order they are shown.
var toolsOfTheMap = []string{
	"search_documents", "list_documents", "add_to_library", "read_attachment",
	"web_search", "web_fetch", "save_page",
	"create_memory", "search_memories", "save_global_rule", "save_style_note",
	"files", "list_files", "read_file", "write_file", "append_file",
	"plan", "plan_set", "plan_update",
}

// jobOfTheMap is a thing Lili does by herself, outside an answer: its count is read from the record of the
// messages the server wrote (older) or from the table the job keeps (kept).
type jobOfTheMap struct{ id, title, older, kept string }

var jobsOfTheMap = []jobOfTheMap{
	{id: "job_reminder", title: "праща напомняне в часа му", older: "reminder"},
	{id: "job_digest", title: "сутрешното съобщение", older: "digest"},
	{id: "job_bill_read", title: "прочита качена сметка", older: "bills: read"},
	{id: "job_bill_report", title: "месечният отчет за сметките", older: "bills: the monthly"},
	{id: "job_task", title: "отчита се за задача на заден план", older: "task_run"},
	{id: "job_memories", title: "запомня факти от разговора", kept: "memories"},
	{id: "job_diary", title: "пише в дневника си", kept: "lili_diary"},
	{id: "job_thoughts", title: "мисли за него", kept: "lili_thoughts"},
	{id: "job_relation", title: "преценява колко сте близки", kept: "relation_days"},
	{id: "job_summary", title: "обобщава дълъг разговор", kept: "session_summaries"},
	{id: "job_cards", title: "прави картонче на всяка книга", kept: "book_cards"},
}

// Server is what the map asks of the running server: the names of the answers of the code in their order, the
// tools a turn can offer, and whether an entry is switched on.
type Server struct {
	Codes   []string
	Offered map[string]bool
	On      func(kind, id string) bool
}

// BuildMap puts the counts next to what is known by hand.
func BuildMap(days int, c db.WayCounts, server Server) Map {
	out := Map{Days: days, Answers: c.Answers, First: whenOf(c.First)}

	tools := MapGroup{ID: MapTools, Title: "Инструменти", About: "Каквото моделът може да извика, докато отговаря. Извиква ги сам или кодът го задължава."}
	names := toolsOfTheMap
	if db.Total(c.Tools[unknownTool]).N > 0 {
		names = append(names[:len(names):len(names)], unknownTool)
	}
	for _, name := range names {
		e := mapEntryOf(server, db.WaysOfTool, name, Title(name))
		e.On = e.On && (server.Offered[name] || name == unknownTool)
		calls := db.Total(c.Tools[name])
		e.count(calls, c.Older[name])
		e.Results = numbersOf(c.Tools[name])
		e.Forced = c.Forced[name]
		tools.Entries = append(tools.Entries, e)
	}

	code := MapGroup{ID: MapCode, Title: "Отговори на кода", About: "Отговаря кодът, без модел: веднага и точно. Питат се в този ред и първият, който познае съобщението, отговаря."}
	for _, name := range server.Codes {
		e := mapEntryOf(server, db.WaysOfCode, name, Title(name))
		e.count(c.Codes[name], db.Tally{})
		code.Entries = append(code.Entries, e)
	}

	steps := MapGroup{ID: MapSteps, Title: "Стъпки", About: "През какво минава всяко съобщение, в реда, в който минава."}
	for _, s := range Steps {
		e := mapEntryOf(server, db.WaysOfStep, string(s.ID), s.Title)
		e.Part = PartTitles[s.Part]
		states := c.Steps[string(s.ID)]
		e.count(states[Used], db.Tally{})
		e.Results = numbersOf(states)
		steps.Entries = append(steps.Entries, e)
	}

	self := MapGroup{ID: MapSelf, Title: "Прави сама", About: "Без съобщение: по часовник или на заден план."}
	for _, j := range jobsOfTheMap {
		e := mapEntryOf(server, MapJob, j.id, j.title)
		if j.kept != "" {
			e.count(c.Kept[j.kept], db.Tally{})
		} else {
			e.count(db.Tally{}, c.Older[j.older])
		}
		self.Entries = append(self.Entries, e)
	}

	out.Groups = []MapGroup{tools, code, steps, self}
	return out
}

// mapEntryOf is an entry with what is known by hand and no counts.
func mapEntryOf(server Server, kind, id, title string) MapEntry {
	n := mapNotes[kind][id]
	return MapEntry{
		Kind: kind, ID: id, Title: title, On: server.On(kind, id), Road: n.road, State: n.state(),
		Measured: n.measured, Score: n.score, Found: n.found, Left: n.left,
	}
}

// count puts the uses on the entry: counted in the passports, and older than them.
func (e *MapEntry) count(kept, older db.Tally) {
	e.Used = kept.N + older.N
	if kept.Timed > 0 {
		e.MeanMS = kept.MS / int64(kept.Timed)
	}
	last := kept.Last
	if older.Last.After(last) {
		last = older.Last
	}
	e.Last = whenOf(last)
}

// whenOf is t for the client, nil for no time.
func whenOf(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func numbersOf(by map[string]db.Tally) map[string]int {
	if len(by) == 0 {
		return nil
	}
	out := make(map[string]int, len(by))
	for how, t := range by {
		out[how] = t.N
	}
	return out
}
