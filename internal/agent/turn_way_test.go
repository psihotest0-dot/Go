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

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/agent/passport"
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

// A note next to the message changes the answer: one that is not in passport.Notes would be a step the
// passport (and the map drawn from it) does not know of.
func TestEveryNoteForTheModelHasItsStep(t *testing.T) {
	seen := map[string]bool{}
	notes := 0
	for _, dir := range []string{".", "codeanswers", "../taskplan"} {
		for name, f := range sourceFiles(t, dir) {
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
				steps := map[passport.StepID]bool{}
				for _, w := range passport.Notes {
					if strings.Contains(text, w.Mark) {
						steps[w.Step] = true
						seen[w.Mark] = true
					}
				}
				assert.Len(t, steps, 1, "%s: a note for the model needs one step in passport.Steps and passport.Notes (passport/steps.go): %.120q", name, text)
				return false
			})
		}
	}
	assert.GreaterOrEqual(t, notes, 25, "the test finds the notes")
	for _, w := range passport.Notes {
		assert.True(t, seen[w.Mark], "no note says %q any more", w.Mark)
	}
}

// featureSteps ties every feature of the Orchestrator (a method With…) to the steps it adds. "" says
// that it adds none.
var featureSteps = map[string]passport.StepID{
	"WithAttachments":        passport.StepFiles,
	"WithBills":              passport.StepCodeAnswer,
	"WithBooksLift":          passport.StepBooksLift,
	"WithBooksLiftRerank":    passport.StepBooksRerank,
	"WithBooksSift":          passport.StepBooksSift,
	"WithBot":                passport.StepCodeAnswer,
	"WithCodeProjects":       passport.StepCodeAnswer,
	"WithCodeRuns":           passport.StepCodeRun,
	"WithCuriousReplies":     passport.StepCurious,
	"WithDiary":              passport.StepDiary,
	"WithDistillationStatus": passport.StepCodeAnswer,
	"WithExplainCloud":       passport.StepPaidModel,
	"WithExplainHealth":      passport.StepPaidModel,
	"WithFileTools":          passport.StepTools,
	"WithFuture":             passport.StepFutureAsk,
	"WithLetters":            passport.StepCodeAnswer,
	"WithMemoryRaise":        passport.StepRaise,
	"WithPaidModel":          passport.StepPaidModel,
	"WithPaidTasks":          passport.StepPaidModel,
	"WithPapers":             passport.StepPaperKind,
	"WithPassports":          "", // this
	"WithPlaceRank":          passport.StepPlaces,
	"WithRelationCharacters": passport.StepCharacter,
	"WithRelationLevels":     passport.StepRelationLevel,
	"WithRelationThoughts":   passport.StepRelationThinks,
	"WithReminders":          passport.StepCodeAnswer,
	"WithRouteByModel":       passport.StepRoute,
	"WithRulesLookup":        passport.StepRulesLookup,
	"WithTaskPlans":          passport.StepTaskPlan,
	"WithTaskRun":            passport.StepCodeAnswer,
	"WithThinkAhead":         passport.StepThinkAhead,
	"WithToneNotes":          passport.StepToneWish,
	"WithVariedOpenings":     passport.StepOpening,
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
			assert.True(t, ok, "%s: give the new feature a step in passport.Steps (passport/steps.go) and name it here, or say it has none", fn.Name.Name)
			if step != "" {
				assert.True(t, slices.ContainsFunc(passport.Steps, func(s passport.Step) bool { return s.ID == step }), "%s", step)
			}
		}
	}
	assert.Len(t, found, len(featureSteps), "a feature that is gone is still named here")
}

// questionSteps ties each file that asks the local model something aside from the answer to its step.
var questionSteps = map[string]passport.StepID{
	"analyze.go":                  passport.StepAnalysis,
	"attachment_turn.go":          passport.StepOfFile,
	"books_lift.go":               passport.StepBooksLift,
	"books_miss.go":               passport.StepBooksMiss,
	"books_sift.go":               passport.StepBooksSift,
	"note_raise.go":               passport.StepRaise,
	"route_by_model.go":           passport.StepRoute,
	"rules_lookup.go":             passport.StepRulesLookup,
	"think_ahead.go":              passport.StepThinkAhead,
	"tone_note.go":                passport.StepToneWish,
	"web_parts.go":                passport.StepWebParts,
	"summary.go":                  passport.StepSummary, // written after the answer, read by the next
	"codeanswers/research.go":     "",                   // a task of the server, outside a turn
	"codeanswers/sources.go":      "",                   // the same
	"codeanswers/library_save.go": "",                   // the answer of the code is the step
	"codeanswers/papers.go":       "",                   // the same
	"codeanswers/project.go":      "",                   // the same; codeanswers/program.go asks through its askJSON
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
			assert.Contains(t, questionSteps, name, "give the new question to the model a step in passport.Steps (passport/steps.go) and name it here")
		}
	}
	assert.Equal(t, len(questionSteps), n)
}

// Every step is marked somewhere: by its note or by the code of the step. Its switch in stepSwitches is no mark.
func TestEveryStepIsMarked(t *testing.T) {
	constants := map[passport.StepID]string{}
	for _, d := range sourceFiles(t, "passport")["steps.go"].Decls {
		if g, ok := d.(*ast.GenDecl); ok && g.Tok == token.CONST {
			for _, s := range g.Specs {
				v := s.(*ast.ValueSpec)
				constants[passport.StepID(literal(v.Values[0]))] = v.Names[0].Name
			}
		}
	}
	src := ""
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	for _, name := range files {
		if !strings.HasSuffix(name, "_test.go") && name != "turn_way.go" {
			b, err := os.ReadFile(name)
			require.NoError(t, err)
			src += string(b)
		}
	}
	for _, s := range passport.Steps {
		id := s.ID
		byNote := slices.ContainsFunc(passport.Notes, func(n passport.Note) bool { return n.Step == id })
		marked := regexp.MustCompile(`passport\.` + constants[id] + `\b`).MatchString(src)
		// The tools and the forced tool are marked by the methods of passport.Way.
		if id == passport.StepTools || id == passport.StepForcedTool {
			continue
		}
		assert.True(t, byNote || marked, "%s is never marked", id)
	}
}

// What a step chose has a name for the person: a new answer of the code, check, tool, button, road or
// kind of a note needs one in titles.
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
	for _, n := range passport.Notes {
		if n.What != "" {
			choices = append(choices, n.What)
		}
	}
	choices = append(choices, passport.FactFiles, passport.FactTask, passport.FactBook, passport.FactExplain, passport.FactMore, passport.FactLight, passport.FactAgain, passport.FactRegen, passport.FactTelegram,
		booksMissWebEmpty, booksMissWebFailed, aboutDocument, aboutOther)
	for _, kind := range slices.Concat(booksLiftKinds, booksLiftOther) {
		choices = append(choices, passport.FactKind+kind)
	}
	for kind := range paidTaskTools {
		choices = append(choices, kind)
	}
	// The reasons of the router and of a rescue, read from the source.
	for name, pattern := range map[string]string{
		"model_routing.go":         `return (?:true|false), "([a-z_]+)"`,
		"orchestrator_generate.go": `Used\(passport\.StepRescue, "([a-z_]+)"\)`,
		"attachment_run.go":        `c\.ends\(ctx, p, passport\.\w+, "([a-z_]+)"`,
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
		assert.NotEqual(t, c, passport.Title(c), "%q has no name in titles", c)
	}
	assert.Equal(t, "нещо_ново", passport.Title("нещо_ново"))
}

func TestWithoutAPassportNothingIsWatched(t *testing.T) {
	var s *streamSeen
	s.chunk(textChunk("а"))
	s.done(streamResult{}, nil)
	(&Orchestrator{}).keepWay(uuid.New(), nil, nil)
}

// passportOf is the stored passport of the newest answer of a conversation, with the raw text.
func passportOf(t *testing.T, e *attachmentEnv, session string) (uuid.UUID, passport.Record, string) {
	t.Helper()
	id, err := e.db.NewestAnswer(context.Background(), e.userID, session)
	require.NoError(t, err)
	stored, err := e.db.AnswerWay(context.Background(), e.userID, id)
	require.NoError(t, err)
	var rec passport.Record
	require.NoError(t, json.Unmarshal(stored.Way, &rec))
	return id, rec, string(stored.Way)
}

func stepOf(t *testing.T, rec passport.Record, id passport.StepID) passport.StepState {
	t.Helper()
	i := slices.IndexFunc(rec.Steps, func(s passport.StepState) bool { return s.ID == id })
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
	require.Len(t, rec.Steps, len(passport.Steps), "every step, also those not taken")
	for i, s := range passport.Steps {
		assert.Equal(t, s.ID, rec.Steps[i].ID, "in the order of the path")
	}
	assert.Equal(t, passport.StepState{ID: passport.StepCurious, State: passport.Used, What: "question"}, stepOf(t, rec, passport.StepCurious))
	assert.Equal(t, passport.Off, stepOf(t, rec, passport.StepClosing).State, "the old dose is off with the livelier replies")
	assert.Equal(t, passport.Used, stepOf(t, rec, passport.StepStockPhrases).State)
	assert.Equal(t, passport.No, stepOf(t, rec, passport.StepCodeAnswer).State)
	assert.Equal(t, passport.Skipped, stepOf(t, rec, passport.StepTools).State)
	assert.Equal(t, passport.Off, stepOf(t, rec, passport.StepBooksLift).State)
	assert.Equal(t, passport.No, stepOf(t, rec, passport.StepArchive).State)
	assert.Equal(t, 5, stepOf(t, rec, passport.StepHistory).N)
	assert.Equal(t, passport.No, stepOf(t, rec, passport.StepCheck).State)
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
	for kind, state := range map[string]string{"heavy_feeling": passport.Used, "his_day": passport.No, "no_such_kind": passport.Failed} {
		model := liftModel(t, booksLiftDecision{Kind: kind, Sections: []string{"psychology"}, BG: "самота и тъга", EN: "loneliness and sadness"})
		model.StreamChunks = []openai.ChatCompletionStreamResponse{textChunk("Тук съм.")}
		o := orchestratorWith(t, e, model).WithBooksLift().WithPassports(nil)

		liftChat(t, o, e, kind, liftSad)

		_, rec, _ := passportOf(t, e, kind)
		assert.Equal(t, state, stepOf(t, rec, passport.StepBooksLift).State, kind)
		assert.Equal(t, state != passport.Failed, slices.Contains(rec.Facts, passport.FactKind+kind), "%s: %v", kind, rec.Facts)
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
	assert.Equal(t, passport.StepState{ID: passport.StepCodeAnswer, State: passport.Used, What: "help"}, stepOf(t, rec, passport.StepCodeAnswer))
	assert.Empty(t, rec.Rounds)
	assert.Zero(t, rec.FirstTextMS)
	assert.Equal(t, passport.Skipped, stepOf(t, rec, passport.StepCheck).State)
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
	assert.Equal(t, "create_memory", stepOf(t, rec, passport.StepForcedTool).What)
	require.Len(t, rec.Tools, 1)
	assert.Equal(t, "create_memory", rec.Tools[0].Name)
	assert.NotEmpty(t, rec.Tools[0].Result)
	assert.Equal(t, 1, stepOf(t, rec, passport.StepTools).N)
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
	assert.Contains(t, rec.Facts, passport.FactRegen)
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
	assert.Equal(t, "broken", stepOf(t, rec, passport.StepRescue).What)
	assert.Equal(t, passport.Used, stepOf(t, rec, passport.StepRetryMemory).State)
	assert.Equal(t, passport.No, stepOf(t, rec, passport.StepRetryLookup).State)
	assert.Contains(t, rec.Facts, passport.FactAgain)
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
		Version db.CodeVersion       `json:"version"`
		Parts   []passport.ShownPart `json:"parts"`
		WholeMS *int64               `json:"whole_ms"`
		Steps   []any                `json:"steps"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
	assert.Equal(t, []string{"CuriousRepliesEnabled"}, out.Version.Settings)
	assert.Len(t, out.Parts, len(passport.PartTitles))
	assert.Equal(t, "Какво знае, преди да отговори", out.Parts[0].Title)
	assert.NotNil(t, out.WholeMS)
	assert.Empty(t, out.Steps, "the steps are in their parts, once")
	n := 0
	for _, p := range out.Parts {
		n += len(p.Steps)
	}
	assert.Equal(t, len(passport.Steps), n)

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
	rec.Facts = append(rec.Facts, passport.FactKind+"small_talk")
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
	assert.Contains(t, c.Whats, mistakeChoice{"misread", "Не ме разбра"})
	assert.Len(t, c.Kinds, len(booksLiftKinds)+len(booksLiftOther))
	for _, k := range c.Kinds {
		assert.NotEqual(t, passport.FactKind+k.ID, k.Title, "a kind without a name")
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
	ctx, w := passport.Start(context.Background())
	o := &Orchestrator{} // no local model
	assert.Empty(t, o.thinkAheadFor(ctx, "Утре ще ходя на планина"))
	o.routeTurn(ctx, "Какво е стоицизъм?", nil, &turnState{})
	assert.Equal(t, passport.Failed, w.Steps()[passport.StepThinkAhead].State)
	assert.Contains(t, []string{passport.Failed, passport.No}, w.Steps()[passport.StepRoute].State)

	s := newStreamSeen(ctx, o, openai.ChatCompletionRequest{ToolChoice: "required", Tools: make([]openai.Tool, 1)})
	s.done(streamResult{}, errSilentStream)
	s = newStreamSeen(ctx, o, openai.ChatCompletionRequest{})
	s.done(streamResult{toolCalls: []openai.ToolCall{{Function: openai.FunctionCall{Name: "измислен"}}}}, errRunawayCall)
	s = newStreamSeen(ctx, o, openai.ChatCompletionRequest{})
	s.done(streamResult{}, errors.New("x"))
	require.Len(t, w.Rounds(), 3)
	assert.True(t, w.Rounds()[0].Must)
	assert.Equal(t, "silent", w.Rounds()[0].End)
	assert.Equal(t, "runaway", w.Rounds()[1].End)
	assert.Equal(t, []string{unknownToolLabel}, w.Rounds()[1].Calls, "a name the model made up is not kept")
	assert.Equal(t, "error", w.Rounds()[2].End)
}
