package program

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestABigOrderIsSplit(t *testing.T) {
	wants := []string{"1", "2", "3", "4", "5", "6", "7", "8", "9"}
	assert.Nil(t, Split(wants[:6], 6, 4), "a small one is made at once")
	assert.Equal(t, [][]string{{"1", "2", "3"}, {"4", "5", "6", "7"}}, Split(wants[:7], 6, 4))
	assert.Equal(t, [][]string{{"1", "2", "3"}, {"4", "5", "6"}, {"7", "8", "9"}}, Split(wants, 6, 4))
}

func TestAPartThatDoesNotWorkIsLeft(t *testing.T) {
	one, two, three := []File{{MainFile, "1"}}, []File{{MainFile, "2"}}, []File{{MainFile, "3"}}
	p := &Part{Files: one, Checks: &Checks{Passed: 1, All: 1, Green: true}, Stage: &Stage{Parts: [][]string{{"а"}, {"б"}, {"в"}}}}
	assert.Empty(t, p.Before(), "the first part has nothing before it")
	p.End(true)
	p.Fixes, p.Same, p.More = 3, 1, 2
	p.Begin(1)
	assert.Equal(t, Part{Files: one, Stage: p.Stage}, *p, "each part is mended as many times as the first")
	assert.Equal(t, one, p.Before())
	p.Files, p.Cut, p.Tried, p.Checks = two, "x.py", &Tried{Broke: []string{"t"}}, &Checks{All: 2}
	p.End(false)
	assert.Equal(t, one, p.Files)
	assert.Empty(t, p.Cut)
	assert.Nil(t, p.Tried)
	assert.True(t, p.Checks.Green, "what is said of the program is what was seen of these files")
	p.Begin(2)
	p.Files, p.Tried, p.Checks = three, &Tried{Broke: []string{"t"}}, &Checks{Passed: 3, All: 3, Green: true}
	p.End(true)
	assert.Equal(t, three, p.Files)
	assert.Equal(t, []string{"а", "в"}, p.Stage.Done)
	assert.Equal(t, []string{"б"}, p.Stage.Left)
	assert.Equal(t, []string{"t"}, p.Stage.Broke)

	first := &Part{Files: one, Checks: &Checks{All: 1}, Stage: &Stage{Parts: [][]string{{"а"}, {"б"}}}}
	first.End(false)
	assert.Equal(t, one, first.Files, "they stay, to be looked at")
	assert.Empty(t, first.Stage.Ready)
}
