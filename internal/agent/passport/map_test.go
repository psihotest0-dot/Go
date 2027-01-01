package passport

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/bills"
	"go-monolith/internal/db"
	"go-monolith/internal/digest"
	"go-monolith/internal/reminders"
	"go-monolith/internal/taskrun"
)

// Everything she works with is on the map with its road: a new tool, answer of the code or job needs a
// line in mapNotes, and a line of one that is gone goes away.
func TestNothingIsLeftOffTheMap(t *testing.T) {
	known := map[string][]string{db.WaysOfTool: append(toolsOfTheMap[:len(toolsOfTheMap):len(toolsOfTheMap)], unknownTool), db.WaysOfCode: codeanswers.Names()}
	for _, j := range jobsOfTheMap {
		known[MapJob] = append(known[MapJob], j.id)
		assert.NotEmpty(t, j.title, j.id)
		assert.NotEqual(t, j.older == "", j.kept == "", "%s is counted from one place", j.id)
	}
	for kind, ids := range known {
		for _, id := range ids {
			assert.NotEmpty(t, mapNotes[kind][id].road, "%s %s: say in map_notes.go how a message comes to it", kind, id)
		}
	}
	for _, s := range Steps {
		known[db.WaysOfStep] = append(known[db.WaysOfStep], string(s.ID))
		assert.NotEmpty(t, mapNotes[db.WaysOfStep][string(s.ID)].road, "step %s: say in map_notes.go when it works and how it was measured", s.ID)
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
}

func TestTheStateOfAnEntryFollowsFromWhatIsKnown(t *testing.T) {
	assert.Equal(t, mapUnmeasured, mapNote{road: "x"}.state())
	assert.Equal(t, mapWorks, mapNote{measured: "2026-12-23", score: "3 от 3"}.state())
	assert.Equal(t, mapWeak, mapNote{measured: "2026-12-23", score: "2 от 3", left: "още"}.state())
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
