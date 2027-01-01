package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/api"
	"go-monolith/internal/db"
	"go-monolith/internal/llm"
)

// sourceFiles are the parsed files of a folder without the tests, by name.
func sourceFiles(t *testing.T, dir string) map[string]*ast.File {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, "*.go"))
	require.NoError(t, err)
	out := map[string]*ast.File{}
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		require.NoError(t, err)
		out[filepath.Base(path)] = f
	}
	require.NotEmpty(t, out)
	return out
}

// literal is the text of a string written in the source, with its parts joined with "+".
func literal(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.BasicLit:
		if e.Kind == token.STRING {
			s, _ := strconv.Unquote(e.Value)
			return s
		}
	case *ast.BinaryExpr:
		if e.Op == token.ADD {
			return literal(e.X) + literal(e.Y)
		}
	}
	return ""
}

var noteOpening = regexp.MustCompile(`^\s*\[(?:Note for|For the|Plan of)[^\]]{10}`)

// A note next to the message changes the answer: one that is not in wayNotes would be a step the
// passport (and the map drawn from it) does not know of.
func TestEveryNoteForTheModelHasItsStep(t *testing.T) {
	seen := map[string]bool{}
	notes := 0
	for _, dir := range []string{".", "codeanswers", "../taskplan"} {
		for name, f := range sourceFiles(t, dir) {
			if name == "turn_way.go" {
				continue
			}
			ast.Inspect(f, func(n ast.Node) bool {
				e, ok := n.(ast.Expr)
				if !ok {
					return true
				}
				text := literal(e)
				if !noteOpening.MatchString(text) {
					return true
				}
				notes++
				steps := map[wayStepID]bool{}
				for _, w := range wayNotes {
					if strings.Contains(text, w.mark) {
						steps[w.step] = true
						seen[w.mark] = true
					}
				}
				assert.Len(t, steps, 1, "%s: a note for the model needs one step in waySteps and wayNotes (turn_way.go): %.120q", name, text)
				return false
			})
		}
	}
	assert.GreaterOrEqual(t, notes, 25, "the test finds the notes")
	for _, w := range wayNotes {
		assert.True(t, seen[w.mark], "no note says %q any more", w.mark)
	}
}

// featureSteps ties every feature of the Orchestrator (a method With…) to the steps it adds. "" says
// that it adds none.
var featureSteps = map[string]wayStepID{
	"WithAttachments":        stepFiles,
	"WithBills":              stepCodeAnswer,
	"WithBooksLift":          stepBooksLift,
	"WithBooksLiftRerank":    stepBooksRerank,
	"WithBooksSift":          stepBooksSift,
	"WithBot":                stepCodeAnswer,
	"WithCodeProjects":       stepCodeAnswer,
	"WithCodeRuns":           stepCodeRun,
	"WithCuriousReplies":     stepCurious,
	"WithDiary":              stepDiary,
	"WithDistillationStatus": stepCodeAnswer,
	"WithExplainCloud":       stepPaidModel,
	"WithExplainHealth":      stepPaidModel,
	"WithFileTools":          stepTools,
	"WithFuture":             stepFutureAsk,
	"WithLetters":            stepCodeAnswer,
	"WithMemoryRaise":        stepRaise,
	"WithPaidModel":          stepPaidModel,
	"WithPaidTasks":          stepPaidModel,
	"WithPapers":             stepPaperKind,
	"WithPassports":          "", // this
	"WithPlaceRank":          stepPlaces,
	"WithRelationCharacters": stepCharacter,
	"WithRelationLevels":     stepRelationLevel,
	"WithRelationThoughts":   stepRelationThinks,
	"WithReminders":          stepCodeAnswer,
	"WithRouteByModel":       stepRoute,
	"WithTaskPlans":          stepTaskPlan,
	"WithTaskRun":            stepCodeAnswer,
	"WithThinkAhead":         stepThinkAhead,
	"WithToneNotes":          stepToneWish,
	"WithVariedOpenings":     stepOpening,
}

func TestEveryFeatureHasItsStep(t *testing.T) {
	found := map[string]bool{}
	for _, f := range sourceFiles(t, ".") {
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Recv == nil || !strings.HasPrefix(fn.Name.Name, "With") {
				continue
			}
			star, ok := fn.Recv.List[0].Type.(*ast.StarExpr)
			if !ok {
				continue
			}
			if id, ok := star.X.(*ast.Ident); !ok || id.Name != "Orchestrator" {
				continue
			}
			found[fn.Name.Name] = true
			step, ok := featureSteps[fn.Name.Name]
			assert.True(t, ok, "%s: give the new feature a step in waySteps (turn_way.go) and name it here, or say it has none", fn.Name.Name)
			if step != "" {
				assert.True(t, slices.ContainsFunc(waySteps, func(s wayStep) bool { return s.id == step }), "%s", step)
			}
		}
	}
	assert.Len(t, found, len(featureSteps), "a feature that is gone is still named here")
}

// questionSteps ties each file that asks the local model something aside from the answer to its step.
var questionSteps = map[string]wayStepID{
	"analyze.go":                  stepAnalysis,
	"attachment_turn.go":          stepOfFile,
	"books_lift.go":               stepBooksLift,
	"books_miss.go":               stepBooksMiss,
	"books_sift.go":               stepBooksSift,
	"note_raise.go":               stepRaise,
	"route_by_model.go":           stepRoute,
	"think_ahead.go":              stepThinkAhead,
	"tone_note.go":                stepToneWish,
	"web_parts.go":                stepWebParts,
	"summary.go":                  stepSummary, // written after the answer, read by the next
	"codeanswers/research.go":     "",          // a task of the server, outside a turn
	"codeanswers/sources.go":      "",          // the same
	"codeanswers/library_save.go": "",          // the answer of the code is the step
	"codeanswers/papers.go":       "",          // the same
	"codeanswers/project.go":      "",          // the same; codeanswers/program.go asks through its askJSON
}

func TestEveryQuestionToTheLocalModelHasItsStep(t *testing.T) {
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	answers, err := filepath.Glob("codeanswers/*.go")
	require.NoError(t, err)
	asks := regexp.MustCompile(`(?:llmClient|\.LLM)\.(?:Chat|ChatWithJSONSchema)\(`)
	n := 0
	for _, name := range append(files, answers...) {
		name = filepath.ToSlash(name)
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(name)
		require.NoError(t, err)
		if asks.Match(src) {
			n++
			assert.Contains(t, questionSteps, name, "give the new question to the model a step in waySteps (turn_way.go) and name it here")
		}
	}
	assert.Equal(t, len(questionSteps), n)
}

// Every step named in the code is in the list once, has names to show, and is marked somewhere: by
// its note or by the code of the step.
func TestTheListOfStepsIsWhole(t *testing.T) {
	names := map[string]wayStepID{} // the constants
	for _, d := range sourceFiles(t, ".")["turn_way.go"].Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.CONST {
			continue
		}
		for _, s := range g.Specs {
			v := s.(*ast.ValueSpec)
			if id, ok := v.Type.(*ast.Ident); ok && id.Name == "wayStepID" {
				names[v.Names[0].Name] = wayStepID(literal(v.Values[0]))
			}
		}
	}
	require.Len(t, names, len(waySteps))
	listed := map[wayStepID]bool{}
	for _, s := range waySteps {
		assert.False(t, listed[s.id], "%s twice", s.id)
		listed[s.id] = true
		assert.NotEmpty(t, s.title, s.id)
		assert.NotEmpty(t, wayPartTitles[s.part], s.id)
	}
	var src bytes.Buffer
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	for _, name := range files {
		if !strings.HasSuffix(name, "_test.go") && name != "turn_way.go" {
			b, err := os.ReadFile(name)
			require.NoError(t, err)
			src.Write(b)
		}
	}
	for name, id := range names {
		assert.True(t, listed[id], "%s is not in waySteps", name)
		byNote := slices.ContainsFunc(wayNotes, func(n wayNote) bool { return n.step == id })
		marked := regexp.MustCompile(`\b` + name + `\b`).Match(src.Bytes())
		// The tools and the forced tool are marked by the methods of turnWay.
		if id == stepTools || id == stepForcedTool {
			continue
		}
		assert.True(t, byNote || marked, "%s is never marked", name)
	}
	// The parts come one after the other: the map is drawn in this order.
	var parts []string
	for _, s := range waySteps {
		if len(parts) == 0 || parts[len(parts)-1] != s.part {
			assert.NotContains(t, parts, s.part, "the steps of a part stand together")
			parts = append(parts, s.part)
		}
	}
	assert.Len(t, parts, len(wayPartTitles))
}

// What a step chose has a name for the person: a new answer of the code, check, tool, button, road or
// kind of a note needs one in wayTitles.
func TestEveryChoiceHasAName(t *testing.T) {
	choices := codeanswers.Names()
	for _, c := range answerChecks {
		choices = append(choices, c.name)
	}
	for _, tool := range knownTools {
		choices = append(choices, tool)
	}
	choices = append(choices, knownModes()...)
	for route := range routeTools {
		choices = append(choices, route)
	}
	for _, n := range wayNotes {
		if n.what != "" {
			choices = append(choices, n.what)
		}
	}
	choices = append(choices, factFiles, factTask, factBook, factExplain, factMore, factLight, factAgain, factRegen, factTelegram,
		booksMissWebEmpty, booksMissWebFailed)
	for _, kind := range slices.Concat(booksLiftKinds, booksLiftOther) {
		choices = append(choices, factKind+kind)
	}
	for kind := range paidTaskTools {
		choices = append(choices, kind)
	}
	// The reasons of the router and of a rescue, read from the source.
	for name, pattern := range map[string]string{
		"model_routing.go":         `return (?:true|false), "([a-z_]+)"`,
		"orchestrator_generate.go": `used\(stepRescue, "([a-z_]+)"\)`,
		"attachment_run.go":        `c\.ends\(ctx, p, way\w+, "([a-z_]+)"`,
	} {
		src, err := os.ReadFile(name)
		require.NoError(t, err)
		found := regexp.MustCompile(pattern).FindAllStringSubmatch(string(src), -1)
		assert.NotEmpty(t, found, name)
		for _, m := range found {
			choices = append(choices, m[1])
		}
	}
	for _, c := range choices {
		assert.NotEqual(t, c, wayTitle(c), "%q has no name in wayTitles", c)
	}
	assert.Equal(t, "нещо_ново", wayTitle("нещо_ново"))
}

func TestMarkingAStep(t *testing.T) {
	_, w := withWay(context.Background())
	started := time.Now().Add(-50 * time.Millisecond)
	w.mark(stepBooksLift, wayUsed, "passages", 3, started)
	w.used(stepBooksLift, "") // its note in the request
	w.no(stepBooksLift, time.Time{})
	s := w.steps[stepBooksLift]
	assert.Equal(t, wayUsed, s.State, "a step that did its work stays so")
	assert.Equal(t, "passages", s.What)
	assert.Equal(t, 3, s.N)
	assert.GreaterOrEqual(t, s.MS, int64(50))

	w.no(stepCurious, time.Time{})
	w.used(stepCurious, "question")
	assert.Equal(t, wayStepState{ID: stepCurious, State: wayUsed, What: "question"}, w.steps[stepCurious])
	w.count(stepMemories, 0)
	assert.Equal(t, wayNo, w.steps[stepMemories].State)
}

func TestWithoutAPassportNothingHappens(t *testing.T) {
	var w *turnWay
	w.used(stepTools, "x")
	w.no(stepTools, time.Now())
	w.failed(stepTools, time.Now())
	w.count(stepTools, 1)
	w.fact(factLight, true)
	w.ready()
	w.written()
	w.forced("web_search")
	w.notes([]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "а"}}, false)
	w.round(wayRound{}, "m", time.Now())
	w.tool("web_search", toolResultOK, time.Now())
	assert.Nil(t, w.finish(nil, nil))
	var s *streamSeen
	s.chunk(textChunk("а"))
	s.done(streamResult{}, nil)
	assert.Nil(t, wayFrom(context.Background()))
	(&Orchestrator{}).keepWay(uuid.New(), nil, nil)
}

func TestAModelIsNamedWithoutItsFolders(t *testing.T) {
	assert.Equal(t, "gemma.gguf", modelLabel(`C:\Users\someone\models\gemma.gguf`))
	assert.Equal(t, "gemma.gguf", modelLabel("/home/someone/gemma.gguf"))
	assert.Equal(t, "Gemma-4", modelLabel("Gemma-4"))
	assert.Len(t, modelLabel(strings.Repeat("я", 200)), 160)
}

func TestTheVersionChangesWithTheSettings(t *testing.T) {
	a, b := codeVersion([]string{"A", "B"}), codeVersion([]string{"A"})
	assert.Equal(t, a.ID, codeVersion([]string{"A", "B"}).ID)
	assert.NotEqual(t, a.ID, b.ID)
	c := a
	c.Commit = "another"
	assert.NotEqual(t, a.ID, withVersionID(c).ID)
	c = a
	c.Uncommitted = !a.Uncommitted
	assert.NotEqual(t, a.ID, withVersionID(c).ID)
}

func TestAnUnknownStepOfAnOldPassportIsShownByItsID(t *testing.T) {
	out := showWay(db.CodeVersion{}, time.Now(), wayRecord{Steps: []wayStepState{{ID: stepFiles, State: wayNo}, {ID: "long_gone", State: wayUsed}}})
	require.Len(t, out.Parts, 2)
	assert.Equal(t, "Прикачени файлове", out.Parts[0].Steps[0].Title)
	assert.Equal(t, "long_gone", out.Parts[1].Steps[0].Title)

	out = showWay(db.CodeVersion{}, time.Now(), wayRecord{Facts: []string{factLight}, Tools: []wayTool{{Name: "web_search", Result: toolResultOK, MS: 3}},
		Steps: []wayStepState{{ID: stepCodeAnswer, State: wayUsed, What: "help"}}})
	assert.Equal(t, "какво може", out.Parts[0].Steps[0].WhatTitle)
	raw, err := json.Marshal(out)
	require.NoError(t, err)
	assert.Contains(t, string(raw), `"facts":[{"id":"light_talk","title":"лек разговор"}]`)
	assert.Contains(t, string(raw), `"tools":[{"name":"web_search","result":"ok","ms":3,"title":"търсене в интернет"}]`)
}

// passportOf is the stored passport of the newest answer of a conversation, with the raw text.
func passportOf(t *testing.T, e *attachmentEnv, session string) (uuid.UUID, wayRecord, string) {
	t.Helper()
	id, err := e.db.NewestAnswer(context.Background(), e.userID, session)
	require.NoError(t, err)
	stored, err := e.db.AnswerWay(context.Background(), e.userID, id)
	require.NoError(t, err)
	var rec wayRecord
	require.NoError(t, json.Unmarshal(stored.Way, &rec))
	return id, rec, string(stored.Way)
}

func stepOf(t *testing.T, rec wayRecord, id wayStepID) wayStepState {
	t.Helper()
	i := slices.IndexFunc(rec.Steps, func(s wayStepState) bool { return s.ID == id })
	require.GreaterOrEqual(t, i, 0, id)
	return rec.Steps[i]
}

// A talk from end to end: every step is in the passport with what it did, and no word of the talk.
func TestThePassportOfATalk(t *testing.T) {
	e, model, o := curiousEnv(t, true, "Добре.", "Супер.")
	o.WithPassports([]string{"CuriousRepliesEnabled"})
	reply := textChunk("Супа от какво?")
	reply.Model = `C:\Users\someone\gemma.gguf`
	model.StreamChunks = []openai.ChatCompletionStreamResponse{reply,
		{Choices: []openai.ChatCompletionStreamChoice{{FinishReason: openai.FinishReasonStop}}},
		{Usage: &openai.Usage{PromptTokens: 900, CompletionTokens: 7}}}

	liftChat(t, o, e, "curious", "Ще сготвя супа")

	_, rec, raw := passportOf(t, e, "curious")
	require.Len(t, rec.Steps, len(waySteps), "every step, also those not taken")
	for i, s := range waySteps {
		assert.Equal(t, s.id, rec.Steps[i].ID, "in the order of the path")
	}
	assert.Equal(t, wayStepState{ID: stepCurious, State: wayUsed, What: "question"}, stepOf(t, rec, stepCurious))
	assert.Equal(t, wayOff, stepOf(t, rec, stepClosing).State, "the old dose is off with the livelier replies")
	assert.Equal(t, wayUsed, stepOf(t, rec, stepStockPhrases).State)
	assert.Equal(t, wayNo, stepOf(t, rec, stepCodeAnswer).State)
	assert.Equal(t, waySkipped, stepOf(t, rec, stepTools).State)
	assert.Equal(t, wayOff, stepOf(t, rec, stepBooksLift).State)
	assert.Equal(t, wayNo, stepOf(t, rec, stepArchive).State)
	assert.Equal(t, 5, stepOf(t, rec, stepHistory).N)
	assert.Equal(t, wayNo, stepOf(t, rec, stepCheck).State)
	assert.Equal(t, "gemma.gguf", rec.Model)
	require.Len(t, rec.Rounds, 1)
	assert.Equal(t, 900, rec.Rounds[0].TokensIn)
	assert.Equal(t, 7, rec.Rounds[0].TokensOut)
	assert.Equal(t, "stop", rec.Rounds[0].End)
	assert.Positive(t, rec.Rounds[0].Offered)
	assert.False(t, rec.Rounds[0].Must)
	assert.Positive(t, rec.FirstTextMS)
	assert.GreaterOrEqual(t, rec.WholeMS, rec.FirstTextMS)
	assert.Positive(t, rec.PrepareMS)
	assert.GreaterOrEqual(t, rec.FirstTextMS, rec.PrepareMS)
	assert.Regexp(t, `^[\x00-\x7F]*$`, raw, "names and numbers only: no word of the talk")
	assert.NotContains(t, raw, "someone")
}

// The kind the gate of the books read is kept whatever became of the books: a "no" said nothing of it.
func TestThePassportKeepsTheKindOfTheMessage(t *testing.T) {
	e := liftEnv(t)
	for kind, state := range map[string]string{"heavy_feeling": wayUsed, "his_day": wayNo, "no_such_kind": wayFailed} {
		model := liftModel(t, booksLiftDecision{Kind: kind, Sections: []string{"psychology"}, BG: "самота и тъга", EN: "loneliness and sadness"})
		model.StreamChunks = []openai.ChatCompletionStreamResponse{textChunk("Тук съм.")}
		o := orchestratorWith(t, e, model).WithBooksLift().WithPassports(nil)

		liftChat(t, o, e, kind, liftSad)

		_, rec, _ := passportOf(t, e, kind)
		assert.Equal(t, state, stepOf(t, rec, stepBooksLift).State, kind)
		assert.Equal(t, state != wayFailed, slices.Contains(rec.Facts, factKind+kind), "%s: %v", kind, rec.Facts)
	}
}

// A message the code answers: the model is not asked, and the passport says who answered.
func TestThePassportOfAnAnswerOfTheCode(t *testing.T) {
	e, model, o := curiousEnv(t, false, "Добре.", "Супер.")
	o.WithPassports(nil)

	liftChat(t, o, e, "curious", "Какво можеш?")

	require.Empty(t, model.Requests)
	_, rec, _ := passportOf(t, e, "curious")
	assert.Equal(t, "help", rec.Code)
	assert.Equal(t, wayStepState{ID: stepCodeAnswer, State: wayUsed, What: "help"}, stepOf(t, rec, stepCodeAnswer))
	assert.Empty(t, rec.Rounds)
	assert.Zero(t, rec.FirstTextMS)
	assert.Equal(t, waySkipped, stepOf(t, rec, stepCheck).State)
}

// A forced tool, its call and the rounds; then a regeneration, which takes the old passport away.
func TestThePassportOfAToolAndOfARegeneration(t *testing.T) {
	e, model, o := curiousEnv(t, false, "Добре.", "Супер.")
	o.WithPassports(nil)
	model.StreamScript = [][]openai.ChatCompletionStreamResponse{
		{toolCallChunk(0, "c1", "create_memory", `{"category":"преференции","subject":"супа","predicate":"обича","value":"с тиква"}`)},
		{textChunk("Записах го.")},
	}
	liftChat(t, o, e, "curious", "Запомни, че обичам супа с тиква")

	old, rec, raw := passportOf(t, e, "curious")
	assert.Equal(t, "create_memory", rec.Tool)
	assert.Equal(t, "create_memory", stepOf(t, rec, stepForcedTool).What)
	require.Len(t, rec.Tools, 1)
	assert.Equal(t, "create_memory", rec.Tools[0].Name)
	assert.NotEmpty(t, rec.Tools[0].Result)
	assert.Equal(t, 1, stepOf(t, rec, stepTools).N)
	require.Len(t, rec.Rounds, 2)
	assert.True(t, rec.Rounds[0].Must)
	assert.Equal(t, []string{"create_memory"}, rec.Rounds[0].Calls)
	assert.Regexp(t, `^[\x00-\x7F]*$`, raw)

	body, _ := json.Marshal(RegenerateRequest{SessionID: "curious"})
	req := httptest.NewRequest(http.MethodPost, "/chat/regenerate", bytes.NewReader(body))
	req = req.WithContext(context.WithValue(req.Context(), api.ParsedUserIDKey, e.userID))
	w := httptest.NewRecorder()
	o.HandleRegenerate(w, req)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	fresh, rec, _ := passportOf(t, e, "curious")
	assert.NotEqual(t, old, fresh)
	assert.Contains(t, rec.Facts, factRegen)
	_, err := e.db.AnswerWay(context.Background(), e.userID, old)
	assert.ErrorIs(t, err, db.ErrNoWay)
	var n int
	require.NoError(t, e.db.SqlDB.QueryRow("SELECT count(*) FROM answer_ways WHERE message_id = $1", old).Scan(&n))
	assert.Zero(t, n)
}

// An answer that was asked again keeps the reason; a stream that went silent its rescue.
func TestThePassportOfATurnAskedAgainAndRescued(t *testing.T) {
	e, model, o := curiousEnv(t, false, "Добре.", "Супер.")
	o.WithPassports(nil)
	model.StreamErrors = []error{llm.ErrBrokenChunk}
	model.StreamScript = [][]openai.ChatCompletionStreamResponse{
		nil,
		{textChunk("Запомних го!")},
		{toolCallChunk(0, "c1", "create_memory", `{"category":"преференции","subject":"супа","predicate":"обича","value":"с тиква"}`)},
		{textChunk("Готово.")},
	}
	liftChat(t, o, e, "curious", "Обичам супа с тиква")

	_, rec, _ := passportOf(t, e, "curious")
	assert.Equal(t, "broken", stepOf(t, rec, stepRescue).What)
	assert.Equal(t, wayUsed, stepOf(t, rec, stepRetryMemory).State)
	assert.Equal(t, wayNo, stepOf(t, rec, stepRetryLookup).State)
	assert.Contains(t, rec.Facts, factAgain)
	assert.Equal(t, "error", rec.Rounds[0].End)
	require.Len(t, rec.Rounds, 4)
}

// A passport that cannot be written never costs the answer.
func TestAFailedPassportKeepsTheAnswer(t *testing.T) {
	e, _, o := curiousEnv(t, false, "Добре.", "Супер.")
	o.WithPassports(nil)
	o.version.ID = "" // the table refuses it

	liftChat(t, o, e, "curious", "Ще сготвя супа")

	assert.Equal(t, []string{"Добре.", "Супер.", "Супа от какво?"}, storedReplies(t, e, "curious"))
	id, err := e.db.NewestAnswer(context.Background(), e.userID, "curious")
	require.NoError(t, err)
	_, err = e.db.AnswerWay(context.Background(), e.userID, id)
	assert.ErrorIs(t, err, db.ErrNoWay)
}

func TestReadingAPassport(t *testing.T) {
	e, _, o := curiousEnv(t, true, "Добре.", "Супер.")
	o.WithPassports([]string{"CuriousRepliesEnabled"})
	liftChat(t, o, e, "curious", "Ще сготвя супа")
	id, _, _ := passportOf(t, e, "curious")
	mux := http.NewServeMux()
	o.RegisterWayRoutes(mux)
	get := func(user any, message string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/messages/"+message+"/way", nil)
		req = req.WithContext(context.WithValue(req.Context(), api.ParsedUserIDKey, user))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w
	}

	w := get(e.userID, id.String())
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var out struct {
		Version db.CodeVersion `json:"version"`
		Parts   []shownPart    `json:"parts"`
		WholeMS *int64         `json:"whole_ms"`
		Steps   []any          `json:"steps"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
	assert.Equal(t, []string{"CuriousRepliesEnabled"}, out.Version.Settings)
	assert.Len(t, out.Parts, len(wayPartTitles))
	assert.Equal(t, "Какво знае, преди да отговори", out.Parts[0].Title)
	assert.NotNil(t, out.WholeMS)
	assert.Empty(t, out.Steps, "the steps are in their parts, once")
	n := 0
	for _, p := range out.Parts {
		n += len(p.Steps)
	}
	assert.Equal(t, len(waySteps), n)

	assert.Equal(t, http.StatusNotFound, get(uuid.New(), id.String()).Code, "somebody else's answer")
	assert.Equal(t, http.StatusNotFound, get(e.userID, uuid.NewString()).Code)
	assert.Equal(t, http.StatusBadRequest, get(e.userID, "x").Code)
	assert.Equal(t, http.StatusUnauthorized, get(nil, id.String()).Code)
}

// "Тук сбърка": the card has the choices and the mark, and the mark is kept with what the server had read.
func TestMarkingAMistake(t *testing.T) {
	e, _, o := curiousEnv(t, true, "Добре.", "Супер.")
	o.WithPassports(nil)
	liftChat(t, o, e, "curious", "Ще сготвя супа")
	id, rec, _ := passportOf(t, e, "curious")
	rec.Facts = append(rec.Facts, factKind+"small_talk")
	way, err := json.Marshal(rec)
	require.NoError(t, err)
	require.NoError(t, e.db.KeepAnswerWay(context.Background(), id, *o.version, way))
	mux := http.NewServeMux()
	o.RegisterWayRoutes(mux)
	send := func(user any, method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/messages/"+path, strings.NewReader(body))
		req = req.WithContext(context.WithValue(req.Context(), api.ParsedUserIDKey, user))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w
	}
	card := func() shownMistake {
		var out struct {
			Mistake shownMistake `json:"mistake"`
		}
		w := send(e.userID, http.MethodGet, id.String()+"/way", "")
		require.Equal(t, http.StatusOK, w.Code)
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
		return out.Mistake
	}

	c := card()
	assert.Equal(t, "small_talk", c.ReadKind)
	assert.Empty(t, c.What+c.Kind)
	assert.Contains(t, c.Whats, shownFact{"misread", "Не ме разбра"})
	assert.Len(t, c.Kinds, len(booksLiftKinds)+len(booksLiftOther))
	for _, k := range c.Kinds {
		assert.NotEqual(t, factKind+k.ID, k.Title, "a kind without a name")
	}

	mark := id.String() + "/mistake"
	require.Equal(t, http.StatusNoContent, send(e.userID, http.MethodPut, mark, `{"what":"misread","kind":"his_day"}`).Code)
	c = card()
	assert.Equal(t, []string{"misread", "his_day"}, []string{c.What, c.Kind})
	var read, answer string
	require.NoError(t, e.db.Pool.QueryRow(context.Background(), "SELECT read_kind, answer FROM answer_mistakes WHERE answer_id = $1", id).Scan(&read, &answer))
	assert.Equal(t, "small_talk", read)
	assert.NotEmpty(t, answer)
	require.Equal(t, http.StatusNoContent, send(e.userID, http.MethodPut, mark, `{}`).Code)
	assert.Empty(t, card().What)

	for _, body := range []string{`{"what":"x"}`, `{"kind":"x"}`, `no`} {
		assert.Equal(t, http.StatusBadRequest, send(e.userID, http.MethodPut, mark, body).Code, body)
	}
	assert.Equal(t, http.StatusBadRequest, send(e.userID, http.MethodPut, "x/mistake", `{"what":"tone"}`).Code)
	assert.Equal(t, http.StatusNotFound, send(e.userID, http.MethodPut, uuid.NewString()+"/mistake", `{"what":"tone"}`).Code)
	assert.Equal(t, http.StatusNotFound, send(uuid.New(), http.MethodPut, mark, `{"what":"tone"}`).Code, "somebody else's answer")
	assert.Equal(t, http.StatusUnauthorized, send(nil, http.MethodPut, mark, `{"what":"tone"}`).Code)
}

func TestTheRoadsThatFailedAreKept(t *testing.T) {
	ctx, w := withWay(context.Background())
	o := &Orchestrator{} // no local model
	assert.Empty(t, o.thinkAheadFor(ctx, "Утре ще ходя на планина"))
	o.routeTurn(ctx, "Какво е стоицизъм?", nil, &turnState{})
	assert.Equal(t, wayFailed, w.steps[stepThinkAhead].State)
	assert.Contains(t, []string{wayFailed, wayNo}, w.steps[stepRoute].State)

	s := newStreamSeen(ctx, o, openai.ChatCompletionRequest{ToolChoice: "required", Tools: make([]openai.Tool, 1)})
	s.done(streamResult{}, errSilentStream)
	s = newStreamSeen(ctx, o, openai.ChatCompletionRequest{})
	s.done(streamResult{toolCalls: []openai.ToolCall{{Function: openai.FunctionCall{Name: "измислен"}}}}, errRunawayCall)
	s = newStreamSeen(ctx, o, openai.ChatCompletionRequest{})
	s.done(streamResult{}, errors.New("x"))
	require.Len(t, w.rec.Rounds, 3)
	assert.True(t, w.rec.Rounds[0].Must)
	assert.Equal(t, "silent", w.rec.Rounds[0].End)
	assert.Equal(t, "runaway", w.rec.Rounds[1].End)
	assert.Equal(t, []string{unknownToolLabel}, w.rec.Rounds[1].Calls, "a name the model made up is not kept")
	assert.Equal(t, "error", w.rec.Rounds[2].End)
}
