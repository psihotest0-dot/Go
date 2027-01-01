package passport

import (
	"context"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"
	"time"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/db"
)

// parsed is a file of the package as the compiler reads it.
func parsed(t *testing.T, name string) *ast.File {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
	require.NoError(t, err)
	return f
}

// wordOf is the text of a string written in the source.
func wordOf(t *testing.T, e ast.Expr) string {
	t.Helper()
	s, err := strconv.Unquote(e.(*ast.BasicLit).Value)
	require.NoError(t, err)
	return s
}

func TestMarkingAStep(t *testing.T) {
	_, w := Start(context.Background())
	started := time.Now().Add(-50 * time.Millisecond)
	w.Mark(StepBooksLift, Used, "passages", 3, started)
	w.Used(StepBooksLift, "") // its note in the request
	w.No(StepBooksLift, time.Time{})
	s := w.steps[StepBooksLift]
	assert.Equal(t, Used, s.State, "a step that did its work stays so")
	assert.Equal(t, "passages", s.What)
	assert.Equal(t, 3, s.N)
	assert.GreaterOrEqual(t, s.MS, int64(50))

	w.No(StepCurious, time.Time{})
	w.Used(StepCurious, "question")
	assert.Equal(t, StepState{ID: StepCurious, State: Used, What: "question"}, w.steps[StepCurious])
	w.Count(StepMemories, 0)
	assert.Equal(t, No, w.steps[StepMemories].State)
}

func TestAModelIsNamedWithoutItsFolders(t *testing.T) {
	assert.Equal(t, "gemma.gguf", modelLabel(`C:\Users\someone\models\gemma.gguf`))
	assert.Equal(t, "gemma.gguf", modelLabel("/home/someone/gemma.gguf"))
	assert.Equal(t, "Gemma-4", modelLabel("Gemma-4"))
	assert.Len(t, modelLabel(strings.Repeat("я", 200)), 160)
}

func TestTheVersionChangesWithTheSettings(t *testing.T) {
	a, b := VersionOf([]string{"A", "B"}), VersionOf([]string{"A"})
	assert.Equal(t, a.ID, VersionOf([]string{"A", "B"}).ID)
	assert.NotEqual(t, a.ID, b.ID)
	c := a
	c.Commit = "another"
	assert.NotEqual(t, a.ID, withVersionID(c).ID)
	c = a
	c.Uncommitted = !a.Uncommitted
	assert.NotEqual(t, a.ID, withVersionID(c).ID)
}

func TestAnUnknownStepOfAnOldPassportIsShownByItsID(t *testing.T) {
	out := Show(db.CodeVersion{}, time.Now(), Record{Steps: []StepState{{ID: StepFiles, State: No}, {ID: "long_gone", State: Used}}})
	require.Len(t, out.Parts, 2)
	assert.Equal(t, "Прикачени файлове", out.Parts[0].Steps[0].Title)
	assert.Equal(t, "long_gone", out.Parts[1].Steps[0].Title)

	out = Show(db.CodeVersion{}, time.Now(), Record{Facts: []string{FactLight}, Tools: []Tool{{Name: "web_search", Result: "ok", MS: 3}},
		Steps: []StepState{{ID: StepCodeAnswer, State: Used, What: "help"}}})
	assert.Equal(t, "какво може", out.Parts[0].Steps[0].WhatTitle)
	raw, err := json.Marshal(out)
	require.NoError(t, err)
	assert.Contains(t, string(raw), `"facts":[{"id":"light_talk","title":"лек разговор"}]`)
	assert.Contains(t, string(raw), `"tools":[{"name":"web_search","result":"ok","ms":3,"title":"търсене в интернет"}]`)
}

func TestWithoutAPassportNothingHappens(t *testing.T) {
	var w *Way
	w.Used(StepTools, "x")
	w.No(StepTools, time.Now())
	w.Failed(StepTools, time.Now())
	w.Count(StepTools, 1)
	w.Fact(FactLight, true)
	w.Ready()
	w.Written()
	w.Forced("web_search")
	w.Notes([]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "а"}}, false)
	w.Round(Round{}, "m", time.Now())
	w.Tool("web_search", "ok", time.Now())
	assert.Nil(t, w.Finish("", nil))
	assert.Nil(t, From(context.Background()))
}

// Every step named in the code is in the list once and has names to show.
func TestTheListOfStepsIsWhole(t *testing.T) {
	names := map[string]StepID{} // the constants
	for _, d := range parsed(t, "steps.go").Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.CONST {
			continue
		}
		for _, s := range g.Specs {
			v := s.(*ast.ValueSpec)
			if id, ok := v.Type.(*ast.Ident); ok && id.Name == "StepID" {
				names[v.Names[0].Name] = StepID(wordOf(t, v.Values[0]))
			}
		}
	}
	require.Len(t, names, len(Steps))
	listed := map[StepID]bool{}
	for _, s := range Steps {
		assert.False(t, listed[s.ID], "%s twice", s.ID)
		listed[s.ID] = true
		assert.NotEmpty(t, s.Title, s.ID)
		assert.NotEmpty(t, PartTitles[s.Part], s.ID)
	}
	for name, id := range names {
		assert.True(t, listed[id], "%s is not in Steps", name)
	}
	// The parts come one after the other: the map is drawn in this order.
	var parts []string
	for _, s := range Steps {
		if len(parts) == 0 || parts[len(parts)-1] != s.Part {
			assert.NotContains(t, parts, s.Part, "the steps of a part stand together")
			parts = append(parts, s.Part)
		}
	}
	assert.Len(t, parts, len(PartTitles))
}
