package bookmap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/google/uuid"
	pgvector "github.com/pgvector/pgvector-go"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/config"
	"go-monolith/internal/db"
	"go-monolith/internal/llm"
)

// scripted answers the n-th request with its n-th answer.
type scripted struct {
	llm.MockLLM
	answers []string
	asked   []string
	err     error
}

func (m *scripted) ChatWithJSONSchema(_ context.Context, req openai.ChatCompletionRequest, _ any) (openai.ChatCompletionResponse, error) {
	m.asked = append(m.asked, req.Messages[1].Content)
	if m.err != nil {
		return openai.ChatCompletionResponse{}, m.err
	}
	return openai.ChatCompletionResponse{Choices: []openai.ChatCompletionChoice{{Message: openai.ChatCompletionMessage{Content: m.answers[len(m.asked)-1]}}}}, nil
}

func TestReadMomentsByTheNumberOfTheRule(t *testing.T) {
	m := &scripted{answers: []string{
		`{"ideas": [{"a": 2, "for": "specialist", "says": "не е за него"}, {"a": 1, "for": "him", "says": "  не мога\nда заспя "}, {"a": 9, "for": "him", "says": "x"}]}`,
		`{"ideas": [{"a": 1, "for": "learned"}]}`, // the third rule, asked about alone
		`няма`, // the fourth
	}}

	got, err := ReadMoments(context.Background(), m, []string{"Записвай  тревогите\nси.", "Наблюдавай пациента.", "Разграничавай Аз-то.", "Бъди добър."})

	require.NoError(t, err)
	assert.Equal(t, []Moment{{ForWhom: ForHim, Says: "не мога да заспя"}, {ForWhom: ForSpecialist}, {ForWhom: ForLearned}, {ForWhom: ForVague}}, got)
	assert.Equal(t, []string{
		"1. \"Записвай тревогите си.\"\n2. \"Наблюдавай пациента.\"\n3. \"Разграничавай Аз-то.\"\n4. \"Бъди добър.\"",
		`1. "Разграничавай Аз-то."`, `1. "Бъди добър."`,
	}, m.asked)
}

func TestReadMomentsWaitWhenTheModelIsDown(t *testing.T) {
	_, err := ReadMoments(context.Background(), &scripted{err: errors.New("down")}, []string{"a", "b"})
	assert.Error(t, err)
}

func TestTheMomentSchemaNamesWhatThePromptExplains(t *testing.T) {
	raw := string(momentSchema())
	assert.NotContains(t, raw, "maxItems", "a bounded array makes the local model loop")
	for _, w := range forWhom {
		assert.Contains(t, momentPrompt, "- \""+w+"\": ")
		assert.Contains(t, raw, `"`+w+`"`)
	}
	assert.True(t, json.Valid(momentSchema()))
}

// axes embeds a text as the sum of the axes given for it, of length 1.
type axes map[string][]int

func (a axes) EmbedTexts(_ context.Context, texts []string, isQuery bool) ([][]float32, error) {
	if !isQuery {
		return nil, errors.New("his message and the moments are compared as queries")
	}
	out := make([][]float32, len(texts))
	for i, text := range texts {
		on, ok := a[text]
		if !ok {
			return nil, fmt.Errorf("an unexpected text: %s", text)
		}
		out[i] = axisVector(on...)
	}
	return out, nil
}

func axisVector(on ...int) []float32 {
	v := make([]float32, config.VectorDimension)
	for _, at := range on {
		v[at] = float32(1 / math.Sqrt(float64(len(on))))
	}
	return v
}

// rule puts a rule into the map of the book and, when forWhom is not "", what the model said of it: moment
// are the axes of its moment, nil for none.
func (e importEnv) rule(t *testing.T, book uuid.UUID, kind, text string, near []int, forWhom string, moment []int) {
	t.Helper()
	require.NoError(t, e.d.Queries.InsertBookMapLine(e.ctx, db.InsertBookMapLineParams{
		FileID: book, UserID: e.user, Part: 1, Kind: kind, Text: text, Embedding: pgvector.NewVector(axisVector(near...)), EmbeddingModel: config.DefaultEmbedModel,
	}))
	if forWhom == "" {
		return
	}
	var id uuid.UUID
	require.NoError(t, e.d.SqlDB.QueryRowContext(e.ctx, `SELECT id FROM book_map_lines WHERE file_id = $1 AND text = $2`, book, text).Scan(&id))
	arg := db.SaveBookMapMomentParams{LineID: id, ForWhom: forWhom}
	if moment != nil {
		v := pgvector.NewVector(axisVector(moment...))
		arg.Moment.String, arg.Moment.Valid = "миг", true
		arg.Embedding = &v
		arg.EmbeddingModel.String, arg.EmbeddingModel.Valid = config.DefaultEmbedModel, true
	}
	n, err := e.d.Queries.SaveBookMapMoment(e.ctx, arg)
	require.NoError(t, err)
	require.EqualValues(t, 1, n)
}

func textsOf(cs []Candidate) []string {
	out := []string{}
	for _, c := range cs {
		out = append(out, c.Text)
	}
	return out
}

// First the rules for him nearest to the subject, then the ones nearest by their moment; no rule for
// somebody else, no rule nobody has read, no other section, no rule twice in other words.
func TestNearMoment(t *testing.T) {
	e := newImportEnv(t)
	freud, fair := e.book(t, "psychology", 1).ID, e.book(t, "economics", 1).ID
	e.rule(t, freud, KindRule, "Nurses observe patients daily.", []int{1}, ForSpecialist, nil)
	e.rule(t, freud, KindRule, "Unread wisdom stays aside.", []int{1}, "", nil)
	e.rule(t, freud, KindRule, "Call someone before sleeping.", []int{1, 2}, ForHim, []int{9})
	e.rule(t, freud, KindRule, "Without words from him.", []int{1, 2}, ForHim, nil)
	e.rule(t, freud, KindRule, "Walk outside after dinner.", []int{1, 8, 9}, ForHim, []int{3, 1})
	e.rule(t, freud, KindRule, "Walk outside after dinner, slowly.", []int{1, 8, 9, 10}, ForHim, []int{3, 1})
	e.rule(t, freud, KindRule, "Cook something warm tonight.", []int{8}, ForHim, []int{3, 7})
	e.rule(t, freud, KindTheme, "The unconscious.", []int{1}, "", nil)
	e.rule(t, fair, KindRule, "Diversify your savings.", []int{1}, ForHim, []int{1, 3})
	emb := axes{"самота": {1}, "loneliness": {2}, "вечер ми е тежко": {3}}

	got, err := NearMoment(e.ctx, e.d, emb, e.user, "вечер ми е тежко", "самота", "loneliness", MomentSections, 20)

	require.NoError(t, err)
	assert.Equal(t, []string{"Call someone before sleeping.", "Walk outside after dinner.", "Cook something warm tonight."}, textsOf(got))
	assert.Equal(t, "psychology.pdf", got[0].FileName)

	got, err = NearMoment(e.ctx, e.d, emb, e.user, "вечер ми е тежко", "", "loneliness", MomentSections, 1)
	require.NoError(t, err)
	assert.Equal(t, []string{"Call someone before sleeping."}, textsOf(got), "one subject is enough")

	got, err = NearMoment(e.ctx, e.d, emb, e.user, "вечер ми е тежко", "самота", "", []string{"philosophy"}, 20)
	require.NoError(t, err)
	assert.Empty(t, got, "nothing of the section")

	_, err = NearMoment(e.ctx, e.d, emb, e.user, "вечер ми е тежко", "", "", MomentSections, 20)
	assert.Error(t, err)
}

// The nearest to the subject do not fill the list: ten of them at most, the rest by the moment.
func TestNearMomentLeavesRoomForTheMoment(t *testing.T) {
	e := newImportEnv(t)
	book := e.book(t, "psychology", 1).ID
	for i := range 15 {
		word := strings.Repeat(string(rune('a'+i)), 5)
		e.rule(t, book, KindRule, word+" near.", []int{1, 20 + i}, ForHim, []int{100 + i})
		e.rule(t, book, KindRule, word+word+" moment.", []int{200 + i}, ForHim, []int{3, 1})
	}

	got, err := NearMoment(e.ctx, e.d, axes{"самота": {1}, "тежко": {3}}, e.user, "тежко", "самота", "", MomentSections, 20)

	require.NoError(t, err)
	require.Len(t, got, 20)
	for i, c := range got {
		assert.Equal(t, i < 10, strings.HasSuffix(c.Text, " near."), c.Text)
	}
}
