package codeproject

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const badgeText = "import api\n\nBADGE_SECONDS = 60\n\n\nclass Badge:\n    def refresh(self):\n        return api.count(BADGE_SECONDS)\n\n    def hide(self):\n        self.shown = False\n"

func badge() *Project {
	return &Project{
		Name: "Клиент", Folder: `C:\Клиент`, Digest: "d1",
		Files: []File{
			{Path: "views/badge.py", Text: badgeText, Uses: []string{"api.py", "gone.py", "views/badge.py"},
				Parts:  []Part{{Name: "Badge", First: 6, Last: 11, Class: true}, {Name: "Badge.refresh", First: 7, Last: 8}, {Name: "Badge.hide", First: 10, Last: 11}},
				Values: []Part{{Name: "BADGE_SECONDS", First: 3, Last: 3}}},
			{Path: "api.py", Text: "\ufeffdef count(n):\r\n    return n\r\n", Parts: []Part{{Name: "count", First: 1, Last: 2}}},
		},
	}
}

func clean(t *testing.T, p *Project) *Project {
	t.Helper()
	require.NoError(t, p.clean())
	return p
}

func TestTheSkeletonSaysWhoUsesWhomAndWhereTheFunctionsAre(t *testing.T) {
	assert.Equal(t, "## api.py (2 lines); used by views/badge.py\ncount:1\n"+
		"## views/badge.py (11 lines); uses api.py\nBadge:6, Badge.refresh:7, Badge.hide:10", clean(t, badge()).Skeleton())
}

func TestAProjectThatCannotBeTrueIsRefused(t *testing.T) {
	for name, c := range map[string]struct {
		change func(p *Project)
		want   error
	}{
		"no name":            {func(p *Project) { p.Name = " " }, ErrBadName},
		"a name in two":      {func(p *Project) { p.Name = "a\nb" }, ErrBadName},
		"no folder":          {func(p *Project) { p.Folder = "" }, ErrBadName},
		"no files":           {func(p *Project) { p.Files = nil }, ErrNoFiles},
		"out of the folder":  {func(p *Project) { p.Files[0].Path = "../secret.py" }, ErrBadFile},
		"from the root":      {func(p *Project) { p.Files[0].Path = "/etc/x.py" }, ErrBadFile},
		"a path of Windows":  {func(p *Project) { p.Files[0].Path = `views\badge.py` }, ErrBadFile},
		"the same twice":     {func(p *Project) { p.Files[0].Path = "api.py" }, ErrBadFile},
		"not text":           {func(p *Project) { p.Files[0].Text = "a\x00b" }, ErrBadFile},
		"lines not there":    {func(p *Project) { p.Files[0].Parts[0].Last = 500 }, ErrBadFile},
		"a file too large":   {func(p *Project) { p.Files[0].Text = strings.Repeat("a", MaxFileBytes+1) }, ErrTooLarge},
		"too many files":     {func(p *Project) { p.Files = make([]File, MaxFiles+1) }, ErrTooLarge},
		"too many functions": {func(p *Project) { p.Files[0].Parts = manyParts(9000) }, ErrTooManyDefs},
	} {
		p := badge()
		c.change(p)
		assert.ErrorIs(t, p.clean(), c.want, name)
	}
}

func manyParts(n int) []Part {
	out := make([]Part, n)
	for i := range out {
		out[i] = Part{Name: fmt.Sprintf("a_function_with_a_name_%d", i), First: 1, Last: 1}
	}
	return out
}

func TestTheCodeIsShownWithItsLinesAndItsConstants(t *testing.T) {
	p := clean(t, badge())
	got := p.Excerpt(Want{Places: []string{"badge.py::Badge.refresh()", "views/badge.py::gone", "other.py"}, Search: []string{"badge_seconds"}})
	assert.Equal(t, "=== търсене „badge_seconds“: 2 реда\nviews/badge.py:3 BADGE_SECONDS = 60\nviews/badge.py:8 return api.count(BADGE_SECONDS)\n\n"+
		"=== views/badge.py::Badge.refresh\n3 BADGE_SECONDS = 60\n…\n7     def refresh(self):\n8         return api.count(BADGE_SECONDS)\n\n"+
		"=== views/badge.py::gone: няма такава функция\n\n=== other.py: няма такъв файл", got)
	assert.Contains(t, p.Excerpt(Want{Places: []string{"api.py"}}), "=== api.py\n1 def count(n):\n2     return n")
}

func TestWhatDoesNotFitIsNamed(t *testing.T) {
	p := clean(t, &Project{Name: "x", Folder: "x", Files: []File{{Path: "a.py", Text: strings.Repeat("x = 1\n", 9000), Parts: []Part{{Name: "long", First: 1, Last: 9000}}}}})
	assert.Equal(t, "\n\nНе се побраха: === a.py::long", p.Excerpt(Want{Places: []string{"a.py::long"}}))
}

func TestWhatTheModelWantsIsReadAlsoFromAFence(t *testing.T) {
	want, ok := ReadWant("```json\n{\"places\": [\"a.py::f\"], \"search\": []}\n```")
	assert.True(t, ok)
	assert.Equal(t, []string{"a.py::f"}, want.Places)
	for _, text := range []string{"Значката се обновява в a.py.", `{"answer": 1}`, `{"places": "a.py"}`, ""} {
		_, ok := ReadWant(text)
		assert.False(t, ok, text)
	}
}

func TestFilesAndLinesThatAreNotThereAreNoticed(t *testing.T) {
	p := clean(t, badge())
	assert.Empty(t, p.NotThere("Във `views/badge.py`, badge.py:8 и api.py."))
	assert.Equal(t, []string{"cache.py", "badge.py:80"}, p.NotThere("Кешът е в cache.py, виж badge.py:80."))
}

func TestTheNamesOfTheCodeInAMessage(t *testing.T) {
	p := clean(t, badge())
	assert.Equal(t, []string{"views/badge.py"}, p.Named("какво прави badge.py?"))
	assert.Empty(t, p.Named("ще се refresh-на малко"), "an ordinary word is no name")
	p.Files[0].Parts[0].Name = "load_all"
	assert.Equal(t, []string{"load_all"}, p.Named("къде се вика load_all()?"))
}
