package agent

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/api"
	"go-monolith/internal/db"
)

// The map of the tools (P182, the owner, 2026-12-22: "нещо подобно като картата на отговорите"). The map
// of an answer (turn_way.go) shows the way of ONE answer; this one shows everything Lili works with at
// once: the tools of the model, the answers of the code, the steps of the way and what she does by
// herself. For each: how a message comes to it, how many times it was used, when last, how it ended,
// and what the review of the tools found (P176, P179, P180).
//
// The counts are read from the passports of the answers each time, so they never go stale; the roads and
// what the review found are written by hand in tool_map_notes.go. tool_map_test.go fails for a tool, an
// answer of the code or a job without a road there, so nothing is left off the map.

// The groups of the map.
const (
	mapTools = "tools"
	mapCode  = "code"
	mapSteps = "steps"
	mapSelf  = "self"
)

// mapJob is the kind of an entry of mapSelf; the kinds of the others are db.WaysOf….
const mapJob = "job"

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
	// on tells whether it is switched on; nil: always.
	on func(o *Orchestrator) bool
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

// mapEntry is one line of the map as the client gets it.
type mapEntry struct {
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

// mapGroup is a part of the map.
type mapGroup struct {
	ID      string     `json:"id"`
	Title   string     `json:"title"`
	About   string     `json:"about"`
	Entries []mapEntry `json:"entries"`
}

// shownMap is what GET /ways/map returns.
type shownMap struct {
	// Days is the window that was asked for, 0 for everything.
	Days int `json:"days"`
	// Answers is how many answers of the window have a passport; First is when the oldest was given.
	Answers int        `json:"answers"`
	First   *time.Time `json:"first,omitempty"`
	Groups  []mapGroup `json:"groups"`
}

// toolsOfTheMap are the names of the tools in the order they are shown.
var toolsOfTheMap = []string{
	searchDocumentsTool, listDocumentsTool, addToLibraryTool, readAttachmentTool,
	"web_search", "web_fetch", savePageTool,
	"create_memory", "search_memories", "save_global_rule", styleNoteTool,
	filesStubTool, listFilesTool, readFileTool, writeFileTool, appendFileTool,
	planStubTool, planSetTool, planUpdateTool,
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

// buildMap puts the counts next to what is known by hand.
func (o *Orchestrator) buildMap(days int, c db.WayCounts) shownMap {
	out := shownMap{Days: days, Answers: c.Answers, First: whenOf(c.First)}

	tools := mapGroup{ID: mapTools, Title: "Инструменти", About: "Каквото моделът може да извика, докато отговаря. Извиква ги сам или кодът го задължава."}
	offered := o.toolsOnOffer()
	names := toolsOfTheMap
	if db.Total(c.Tools[unknownToolLabel]).N > 0 {
		names = append(names[:len(names):len(names)], unknownToolLabel)
	}
	for _, name := range names {
		e := mapEntryOf(o, db.WaysOfTool, name, wayTitle(name))
		e.On = e.On && (offered[name] || name == unknownToolLabel)
		calls := db.Total(c.Tools[name])
		e.count(calls, c.Older[name])
		e.Results = numbersOf(c.Tools[name])
		e.Forced = c.Forced[name]
		tools.Entries = append(tools.Entries, e)
	}

	code := mapGroup{ID: mapCode, Title: "Отговори на кода", About: "Отговаря кодът, без модел: веднага и точно. Питат се в този ред и първият, който познае съобщението, отговаря."}
	for _, name := range codeanswers.Names() {
		e := mapEntryOf(o, db.WaysOfCode, name, wayTitle(name))
		e.count(c.Codes[name], db.Tally{})
		code.Entries = append(code.Entries, e)
	}

	steps := mapGroup{ID: mapSteps, Title: "Стъпки", About: "През какво минава всяко съобщение, в реда, в който минава."}
	for _, s := range waySteps {
		e := mapEntryOf(o, db.WaysOfStep, string(s.id), s.title)
		e.Part = wayPartTitles[s.part]
		e.On = s.on == nil || s.on(o)
		states := c.Steps[string(s.id)]
		e.count(states[wayUsed], db.Tally{})
		e.Results = numbersOf(states)
		steps.Entries = append(steps.Entries, e)
	}

	self := mapGroup{ID: mapSelf, Title: "Прави сама", About: "Без съобщение: по часовник или на заден план."}
	for _, j := range jobsOfTheMap {
		e := mapEntryOf(o, mapJob, j.id, j.title)
		if j.kept != "" {
			e.count(c.Kept[j.kept], db.Tally{})
		} else {
			e.count(db.Tally{}, c.Older[j.older])
		}
		self.Entries = append(self.Entries, e)
	}

	out.Groups = []mapGroup{tools, code, steps, self}
	return out
}

// mapEntryOf is an entry with what is known by hand and no counts.
func mapEntryOf(o *Orchestrator, kind, id, title string) mapEntry {
	n := mapNotes[kind][id]
	return mapEntry{
		Kind: kind, ID: id, Title: title, On: n.on == nil || n.on(o), Road: n.road, State: n.state(),
		Measured: n.measured, Score: n.score, Found: n.found, Left: n.left,
	}
}

// count puts the uses on the entry: counted in the passports, and older than them.
func (e *mapEntry) count(kept, older db.Tally) {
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

// toolsOnOffer are the tools a turn of this server can offer: always, once their stub is called, or with
// a link in the message.
func (o *Orchestrator) toolsOnOffer() map[string]bool {
	out := map[string]bool{addToLibraryTool: true}
	defs := toolDefinitions()
	for _, g := range o.groups {
		defs = append(append(defs, g.stub), g.tools...)
	}
	for _, t := range defs {
		if t.Function != nil {
			out[toolLabel(t.Function.Name)] = true
		}
	}
	return out
}

const (
	// maxMapDays: a longer window is a mistake of the caller; without days the whole time is counted.
	maxMapDays = 3650
	// wayListDefault and wayListMost are how many answers the list gives.
	wayListDefault = 30
	wayListMost    = 100
)

// numberParam is the number the request gives under name, or def without one; ok is false for one that is
// not between least and most.
func numberParam(r *http.Request, name string, def, least, most int) (n int, ok bool) {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return def, true
	}
	n, err := strconv.Atoi(raw)
	return n, err == nil && n >= least && n <= most
}

// HandleToolMap returns the map of the tools with the counts of the user.
func (o *Orchestrator) HandleToolMap(w http.ResponseWriter, r *http.Request) {
	userID, ok := r.Context().Value(api.ParsedUserIDKey).(uuid.UUID)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	days, ok := numberParam(r, "days", 0, 1, maxMapDays)
	if !ok {
		http.Error(w, "days must be a number between 1 and 3650", http.StatusBadRequest)
		return
	}
	since := time.Time{}
	if days > 0 {
		since = time.Now().AddDate(0, 0, -days)
	}
	counts, err := o.db.CountWays(r.Context(), userID, since)
	if err != nil {
		slog.ErrorContext(r.Context(), "the map of the tools could not be counted", "err", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	sendJSON(w, r, o.buildMap(days, counts))
}

// shownLine is an answer in the list of GET /ways.
type shownLine struct {
	MessageID uuid.UUID `json:"message_id"`
	SessionID string    `json:"session_id"`
	At        time.Time `json:"at"`
	Question  string    `json:"question"`
	// CodeTitle is the answer of the code that gave it, "" for the model; Tools are the names of the
	// tools it called, each once.
	CodeTitle string   `json:"code_title,omitempty"`
	Tools     []string `json:"tools,omitempty"`
	WholeMS   int64    `json:"whole_ms"`
}

// HandleWays returns the newest answers of the user that have a passport: all of them, or those of one
// entry of the map (?kind=tool&id=web_search).
func (o *Orchestrator) HandleWays(w http.ResponseWriter, r *http.Request) {
	userID, ok := r.Context().Value(api.ParsedUserIDKey).(uuid.UUID)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	kind, id := r.URL.Query().Get("kind"), r.URL.Query().Get("id")
	switch kind {
	case "", db.WaysOfTool, db.WaysOfCode, db.WaysOfStep:
	default:
		http.Error(w, "kind must be tool, code or step", http.StatusBadRequest)
		return
	}
	if (kind == "") != (id == "") {
		http.Error(w, "kind and id go together", http.StatusBadRequest)
		return
	}
	limit, ok := numberParam(r, "limit", wayListDefault, 1, wayListMost)
	if !ok {
		http.Error(w, "limit must be a number between 1 and 100", http.StatusBadRequest)
		return
	}
	lines, err := o.db.Ways(r.Context(), userID, kind, id, limit)
	if err != nil {
		slog.ErrorContext(r.Context(), "the answers of the map could not be read", "kind", kind, "err", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	out := make([]shownLine, len(lines))
	for i, l := range lines {
		out[i] = shownLine{MessageID: l.MessageID, SessionID: l.SessionID, At: l.At, Question: l.Question, WholeMS: l.WholeMS}
		if l.Code != "" {
			out[i].CodeTitle = wayTitle(l.Code)
		}
		seen := map[string]bool{}
		for _, t := range l.Tools {
			if !seen[t] {
				seen[t] = true
				out[i].Tools = append(out[i].Tools, wayTitle(t))
			}
		}
	}
	sendJSON(w, r, map[string][]shownLine{"answers": out})
}

func sendJSON(w http.ResponseWriter, r *http.Request, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.WarnContext(r.Context(), "an answer was not sent", "path", r.URL.Path, "err", err)
	}
}
