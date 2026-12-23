package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/api"
	"go-monolith/internal/bills"
	"go-monolith/internal/db"
	"go-monolith/internal/digest"
	"go-monolith/internal/reminders"
	"go-monolith/internal/taskrun"
)

// Everything she works with is on the map with its road: a new tool, answer of the code or job needs a
// line in mapNotes, and a line of one that is gone goes away.
func TestNothingIsLeftOffTheMap(t *testing.T) {
	var names []string
	for _, tool := range knownTools {
		if !slices.Contains(names, tool) {
			names = append(names, tool)
		}
	}
	assert.ElementsMatch(t, names, toolsOfTheMap, "toolsOfTheMap (tool_map.go) is the list of the tools in the order they are shown")

	known := map[string][]string{db.WaysOfTool: append(names, unknownToolLabel), db.WaysOfCode: codeanswers.Names()}
	for _, j := range jobsOfTheMap {
		known[mapJob] = append(known[mapJob], j.id)
		assert.NotEmpty(t, j.title, j.id)
		assert.NotEqual(t, j.older == "", j.kept == "", "%s is counted from one place", j.id)
	}
	for kind, ids := range known {
		for _, id := range ids {
			assert.NotEmpty(t, mapNotes[kind][id].road, "%s %s: say in tool_map_notes.go how a message comes to it", kind, id)
		}
	}
	for _, s := range waySteps {
		known[db.WaysOfStep] = append(known[db.WaysOfStep], string(s.id))
		assert.NotEmpty(t, mapNotes[db.WaysOfStep][string(s.id)].road, "step %s: say in tool_map_notes.go when it works and how it was measured", s.id)
	}
	assert.Len(t, mapNotes, len(known))
	for kind, notes := range mapNotes {
		for id, n := range notes {
			assert.Contains(t, known[kind], id, "a %s that is on no map any more", kind)
			assert.NotEmpty(t, n.road, id)
			// A result has its day, and what is weak was measured.
			assert.Equal(t, n.measured == "", n.score == "", "%s: a measurement has a day and a score", id)
			if n.measured == "" {
				assert.Empty(t, n.found+n.left, "%s: what was found was measured some day", id)
				continue
			}
			_, err := time.Parse(time.DateOnly, n.measured)
			assert.NoError(t, err, id)
			// The words are for the person: whole sentences.
			for _, text := range []string{n.road, n.found, n.left} {
				assert.True(t, text == "" || strings.ContainsAny(text[len(text)-1:], ".?") || strings.HasSuffix(text, "“"), "%s: %q", id, text)
			}
		}
	}
	// "files" is a tool and a step, and each has its own words.
	m := (&Orchestrator{}).buildMap(0, db.WayCounts{})
	assert.NotEmpty(t, entryNamed(t, m, mapTools, filesStubTool).Road)
	assert.NotEmpty(t, entryNamed(t, m, mapSteps, string(stepFiles)).Road)
	assert.NotEqual(t, entryNamed(t, m, mapTools, filesStubTool).Road, entryNamed(t, m, mapSteps, string(stepFiles)).Road)
}

func TestTheStateOfAnEntryFollowsFromWhatIsKnown(t *testing.T) {
	assert.Equal(t, mapUnmeasured, mapNote{road: "x"}.state())
	assert.Equal(t, mapWorks, mapNote{measured: "2026-12-23", score: "3 от 3"}.state())
	assert.Equal(t, mapWeak, mapNote{measured: "2026-12-23", score: "2 от 3", left: "още"}.state())
}

func entryNamed(t *testing.T, m shownMap, group, id string) mapEntry {
	t.Helper()
	for _, g := range m.Groups {
		if g.ID != group {
			continue
		}
		for _, e := range g.Entries {
			if e.ID == id {
				return e
			}
		}
	}
	t.Fatalf("%s is not in %s", id, group)
	return mapEntry{}
}

// The counts of the passports and of the older record stand together on an entry.
func TestTheCountsOfAnEntry(t *testing.T) {
	early, late := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC), time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)
	c := db.WayCounts{
		Answers: 7, First: early,
		Tools: map[string]map[string]db.Tally{"web_search": {
			toolResultOK:     {N: 3, Last: early, MS: 3000, Timed: 3},
			toolResultFailed: {N: 1, Last: late, MS: 5000, Timed: 1},
		}, listDocumentsTool: {toolResultOK: {N: 1, Last: early}}},
		Forced: map[string]int{"web_search": 2},
		Codes:  map[string]db.Tally{"bot": {N: 4, Last: late, MS: 400, Timed: 4}},
		Steps: map[string]map[string]db.Tally{string(stepRaise): {
			wayUsed: {N: 1, Last: early, MS: 500, Timed: 1}, wayNo: {N: 5, Last: late}, wayFailed: {N: 1, Last: late},
		}},
		Older: map[string]db.Tally{"web_search": {N: 10, Last: early.AddDate(0, 0, -5)}, "digest": {N: 2, Last: late}, "code": {N: 42},
			listDocumentsTool: {N: 1, Last: late}},
		Kept: map[string]db.Tally{"lili_diary": {N: 6, Last: early}},
	}
	m := (&Orchestrator{}).buildMap(30, c)

	assert.Equal(t, 30, m.Days)
	assert.Equal(t, 7, m.Answers)
	assert.Equal(t, early, *m.First)
	var groups []string
	for _, g := range m.Groups {
		groups = append(groups, g.ID)
		assert.NotEmpty(t, g.Title)
		assert.NotEmpty(t, g.About)
	}
	assert.Equal(t, []string{mapTools, mapCode, mapSteps, mapSelf}, groups)

	web := entryNamed(t, m, mapTools, "web_search")
	assert.Equal(t, 14, web.Used, "the calls of the passports and the older ones")
	assert.Equal(t, 2, web.Forced)
	assert.Equal(t, late, *web.Last)
	assert.Equal(t, map[string]int{"ok": 3, "failed": 1}, web.Results)
	assert.EqualValues(t, 2000, web.MeanMS)
	assert.Equal(t, "търсене в интернет", web.Title)
	assert.True(t, web.On)

	assert.Equal(t, late, *entryNamed(t, m, mapTools, listDocumentsTool).Last, "an answer whose passport was not kept is the last one")

	raise := entryNamed(t, m, mapSteps, string(stepRaise))
	assert.Equal(t, 1, raise.Used, "a look that found nothing to do is no use")
	assert.Equal(t, early, *raise.Last)
	assert.Equal(t, map[string]int{"used": 1, "no": 5, "failed": 1}, raise.Results)
	assert.Equal(t, "Тон и близост", raise.Part)
	assert.False(t, raise.On, "switched off in this server")

	assert.Equal(t, 4, entryNamed(t, m, mapCode, "bot").Used)
	assert.EqualValues(t, 100, entryNamed(t, m, mapCode, "bot").MeanMS)
	assert.False(t, entryNamed(t, m, mapCode, "bill").On)
	assert.Equal(t, 2, entryNamed(t, m, mapSelf, "job_digest").Used)
	assert.Equal(t, 6, entryNamed(t, m, mapSelf, "job_diary").Used)
	never := entryNamed(t, m, mapTools, "web_fetch")
	assert.Zero(t, never.Used)
	assert.Nil(t, never.Last)
	assert.Zero(t, never.MeanMS)
}

func TestWhatIsSwitchedOnIsSaidOnTheMap(t *testing.T) {
	m := (&Orchestrator{}).buildMap(0, db.WayCounts{})
	assert.Nil(t, m.First)
	assert.False(t, entryNamed(t, m, mapTools, readFileTool).On, "no file tools")
	assert.False(t, entryNamed(t, m, mapTools, planSetTool).On)
	assert.True(t, entryNamed(t, m, mapTools, addToLibraryTool).On, "on offer with a link")
	assert.False(t, slices.ContainsFunc(m.Groups[0].Entries, func(e mapEntry) bool { return e.ID == unknownToolLabel }),
		"a made-up tool is shown only when one was called")

	m = (&Orchestrator{}).WithFileTools().WithThinkAhead().buildMap(0, db.WayCounts{
		Tools: map[string]map[string]db.Tally{unknownToolLabel: {toolResultFailed: {N: 1}}}})
	assert.True(t, entryNamed(t, m, mapTools, readFileTool).On)
	assert.True(t, entryNamed(t, m, mapTools, filesStubTool).On)
	assert.True(t, entryNamed(t, m, mapSteps, string(stepThinkAhead)).On)
	assert.Equal(t, 1, entryNamed(t, m, mapTools, unknownToolLabel).Used)
	assert.Len(t, toolsOfTheMap, 19, "the list itself is not changed")
}

// The messages the server writes by itself are found by the start of their record: a changed record would
// empty their line of the map.
func TestTheRecordsOfTheServerAreCountedByTheirStart(t *testing.T) {
	first := regexp.MustCompile(`^(?:bills: (?:read|the monthly)|[a-z_]+)`) // countQueries (internal/db)
	starts := map[string]string{}
	for _, j := range jobsOfTheMap {
		if j.older != "" {
			starts[j.older] = j.id
		}
	}
	for log, id := range map[string]string{
		reminders.SentLog + " 5": "job_reminder", digest.SentLog + "2026-12-23": "job_digest",
		bills.ReportLog + "ноември 2026": "job_bill_report", "bills: read an uploaded bill": "job_bill_read",
		taskrun.ReportLog + "3 of 3": "job_task",
	} {
		assert.Equal(t, id, starts[first.FindString(log)], log)
	}
}

// mapRequest asks the routes of the map as the given user.
func mapRequest(o *Orchestrator, user any, target string) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	o.RegisterWayRoutes(mux)
	req := httptest.NewRequest(http.MethodGet, target, nil)
	req = req.WithContext(context.WithValue(req.Context(), api.ParsedUserIDKey, user))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	return w
}

// A tool called, an answer of the code and an older record from end to end: they are counted for the
// person alone, and the list gives the very answers.
func TestTheMapFromTheAnswersOfAPerson(t *testing.T) {
	e, model, o := curiousEnv(t, false, "Добре.", "Супер.")
	o.WithPassports(nil)
	model.StreamScript = [][]openai.ChatCompletionStreamResponse{
		{toolCallChunk(0, "c1", "create_memory", `{"category":"преференции","subject":"супа","predicate":"обича","value":"с тиква"}`),
			toolCallChunk(1, "c2", "create_memory", `{"category":"преференции","subject":"тиква","predicate":"обича","value":"в супа"}`)},
		{textChunk("Записах го.")},
	}
	liftChat(t, o, e, "curious", "Запомни, че обичам супа с тиква")
	liftChat(t, o, e, "curious", "Какво можеш?")
	_, err := e.db.SqlDB.Exec(`INSERT INTO messages (user_id, session_id, role, content, tool_log, created_at)
VALUES ($1, 'older', 'assistant', 'x', $2, now() - interval '10 days'), ($1, 'older', 'user', 'web_search: не е запис', 'web_search: not a record', now()),
       ($1, 'older', 'assistant', 'x', $3, now() - interval '9 days')`, e.userID,
		"web_search \"а\": results read (4.4 KB)\nweb_search \"б\": nothing found\nsearch_documents \"в\": 8 passages", "bills: read an uploaded bill")
	require.NoError(t, err)

	read := func(target string) shownMap {
		w := mapRequest(o, e.userID, target)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var m shownMap
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &m))
		return m
	}
	m := read("/ways/map")
	assert.Equal(t, 2, m.Answers)
	require.NotNil(t, m.First)
	memory := entryNamed(t, m, mapTools, "create_memory")
	assert.Equal(t, 2, memory.Used)
	assert.Equal(t, 1, memory.Forced)
	assert.Equal(t, 2, db.Total(map[string]db.Tally{"": {N: memory.Results[toolResultOK] + memory.Results[toolResultFailed] + memory.Results[toolResultRefused]}}).N)
	assert.Equal(t, 2, entryNamed(t, m, mapTools, "web_search").Used)
	assert.Nil(t, entryNamed(t, m, mapTools, "web_search").Results, "how it ended is not known")
	assert.Equal(t, 1, entryNamed(t, m, mapTools, searchDocumentsTool).Used)
	assert.Equal(t, 1, entryNamed(t, m, mapCode, "help").Used)
	assert.Equal(t, 1, entryNamed(t, m, mapSelf, "job_bill_read").Used)
	assert.Zero(t, entryNamed(t, m, mapSelf, "job_bill_report").Used)
	assert.Equal(t, 1, entryNamed(t, m, mapSteps, string(stepCodeAnswer)).Used)
	assert.Equal(t, 1, entryNamed(t, m, mapSteps, string(stepCodeAnswer)).Results[wayNo])

	m = read("/ways/map?days=5")
	assert.Equal(t, 5, m.Days)
	assert.Equal(t, 2, entryNamed(t, m, mapTools, "create_memory").Used)
	assert.Zero(t, entryNamed(t, m, mapTools, "web_search").Used, "older than the window")

	list := func(target string) []shownLine {
		w := mapRequest(o, e.userID, target)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var out struct {
			Answers []shownLine `json:"answers"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
		require.NotNil(t, out.Answers, "an empty list, not null")
		return out.Answers
	}
	all := list("/ways")
	require.Len(t, all, 2)
	assert.Equal(t, "Какво можеш?", all[0].Question, "the newest first")
	assert.Equal(t, "какво може", all[0].CodeTitle)
	assert.Empty(t, all[0].Tools)
	assert.Equal(t, "Запомни, че обичам супа с тиква", all[1].Question)
	assert.Equal(t, []string{"запис на спомен"}, all[1].Tools, "called twice, named once")
	assert.Equal(t, "curious", all[1].SessionID)
	assert.Positive(t, all[1].WholeMS)
	assert.Equal(t, all[1:], list("/ways?kind=tool&id=create_memory"))
	assert.Equal(t, all[:1], list("/ways?kind=code&id=help"))
	assert.Equal(t, all[:1], list("/ways?kind=step&id=code_answer"), "where it did its work, not where it looked")
	assert.Equal(t, all[:1], list("/ways?limit=1"))
	assert.Empty(t, list("/ways?kind=tool&id=web_search"), "older than the passports")
	assert.Empty(t, list(`/ways?kind=tool&id=x"%20||%20true`))
	// The passport of a line opens.
	assert.Equal(t, http.StatusOK, mapRequest(o, e.userID, "/messages/"+all[0].MessageID.String()+"/way").Code)

	other := mapRequest(o, uuid.New(), "/ways/map")
	require.Equal(t, http.StatusOK, other.Code)
	var empty shownMap
	require.NoError(t, json.Unmarshal(other.Body.Bytes(), &empty))
	assert.Zero(t, empty.Answers)
	for _, g := range empty.Groups {
		for _, e := range g.Entries {
			assert.Zero(t, e.Used, "%s: somebody else's", e.ID)
		}
	}
	assert.JSONEq(t, `{"answers":[]}`, mapRequest(o, uuid.New(), "/ways").Body.String())
}

func TestAWrongRequestForTheMap(t *testing.T) {
	o := &Orchestrator{}
	for _, target := range []string{
		"/ways/map?days=0", "/ways/map?days=-1", "/ways/map?days=x", "/ways/map?days=3651",
		"/ways?kind=table&id=x", "/ways?kind=tool", "/ways?id=web_search", "/ways?limit=0", "/ways?limit=101", "/ways?limit=x",
	} {
		assert.Equal(t, http.StatusBadRequest, mapRequest(o, uuid.New(), target).Code, target)
	}
	for _, target := range []string{"/ways/map", "/ways"} {
		assert.Equal(t, http.StatusUnauthorized, mapRequest(o, nil, target).Code, target)
	}
}
