package agent

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// roadIndex is the place of a road in turnRoads.
func roadIndex(t *testing.T, name string) int {
	t.Helper()
	for i, road := range turnRoads {
		if road.name == name {
			return i
		}
	}
	t.Fatalf("no road %q", name)
	return -1
}

func TestEveryRoadHasItsOwnNameAndWork(t *testing.T) {
	seen := map[string]bool{}
	for _, road := range turnRoads {
		assert.NotEmpty(t, road.name)
		assert.False(t, seen[road.name], "%s twice", road.name)
		assert.NotNil(t, road.take, road.name)
		seen[road.name] = true
	}
}

// What a road looks at is left by one before it. The order is kept here, so that a new road put in the
// wrong place, or a row that moves, is seen at once.
func TestTheRoadsThatNeedAnotherComeAfterIt(t *testing.T) {
	for _, c := range []struct{ first, then, why string }{
		{"named page or file", "place in a file", "a page the message names wins"},
		{"only about the files", "whose message it is", "a message only about the files is theirs"},
		{"whose message it is", "part of a long file", "only a message of the files reads them"},
		{"whose message it is", "file to add to", "a message of the files is for no file of the folder"},
		{"file to add to", "nothing to add to", "there is nothing to add to only when no file was found"},
		{"file to add to", "made up text for a file", "a line for a list is no story"},
		{"more of a memory", "wish for the tone", "what goes on with a memory is no wish"},
		{"wish for the tone", "what he has ahead", "the road is chosen"},
		{"what he has ahead", "what was said", "the list is the answer"},
		{"what he has ahead", "days and hours", "the list is the answer, the count helps it"},
		{"days and hours", "what was said", "there is nothing to search after it"},
		{"bill that waits", "what was said", "the bill is what he asks about"},
		{"what was said", "where to look", "there is nothing to search after it"},
		{"where to look", "his books", "the books come only when no tool is forced"},
		{"the attached files", "note of what was said", "what was said stands nearest to the message"},
		{"his books", "thinking ahead", "as it was measured"},
		{"thinking ahead", "a thing of his", "as it was measured"},
		{"a thing of his", "the relationship", "the relationship is last, as it was measured"},
		{"the relationship", "a question at the end", "a reproach has its own ending"},
	} {
		assert.Less(t, roadIndex(t, c.first), roadIndex(t, c.then), "%q before %q: %s", c.first, c.then, c.why)
	}
}

// Where the answer already stands next to the message no tool is forced: the road is chosen, and it is none.
func TestNothingIsSearchedAfterTheAnswerIsFound(t *testing.T) {
	forced := func(t *testing.T, o *Orchestrator, userID uuid.UUID, session, message string) (*turnState, string, bool) {
		t.Helper()
		prep, err := o.prepareTurn(context.Background(), userID, ChatRequest{SessionID: session, Content: message}, false)
		require.NoError(t, err)
		tool, chosen := prep.turn.routedTool()
		return prep.turn, tool, chosen
	}

	t.Run("what was said", func(t *testing.T) {
		e := newRecallEnv(t)
		e.spoken(t, "flet-2", "user", "сега е ред на обяда", daysAgo(1, 17, 30))
		e.tell(t, "Какво си говорихме вчера?")
		_, tool, chosen := forced(t, e.o, e.userID, "forget", "Какво си говорихме вчера?")
		assert.True(t, chosen)
		assert.Empty(t, tool)
	})
	t.Run("the bill that waits", func(t *testing.T) {
		e := newBillEnv(t)
		e.reads(t, madeUpFields)
		_, err := e.svc.Read(context.Background(), e.userID, e.session, "rechnung.pdf", []byte("%PDF-1.4 one"))
		require.NoError(t, err)
		turn, tool, chosen := forced(t, e.o, e.userID, e.session, "А кога е издадена фактурата?")
		assert.NotEmpty(t, turn.billWaitsLine())
		assert.True(t, chosen)
		assert.Empty(t, tool)
	})
}
