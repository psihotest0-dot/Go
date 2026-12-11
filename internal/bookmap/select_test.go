package bookmap

import (
	"regexp"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/llm"
)

var (
	pythonBook = uuid.New()
	rustBook   = uuid.New()
	designBook = uuid.New()
	python     = regexp.MustCompile(`(?i)python`)
	rust       = regexp.MustCompile(`(?i)rust`)
)

func cand(book uuid.UUID, name, text string, distance float64) Candidate {
	return Candidate{FileID: book, FileName: name, Category: "programming", Part: 1, Kind: KindRule, Text: text, Distance: distance}
}

func texts(cs []Candidate) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.Text)
	}
	return out
}

// The books of another language go; a book of no language stays, behind the books of the language
// at an equal distance (P146.1, the rules of Rust for Python code).
func TestSelectKeepsTheLanguageOfTheCode(t *testing.T) {
	got := Select([][]Candidate{{
		cand(rustBook, "Rust Atomics and Locks.pdf", "Използвай scoped threads.", 0.10),
		cand(designBook, "Distributed_Systems.pdf", "Пази съобщенията идемпотентни.", 0.12),
		cand(pythonBook, "Python Cookbook.pdf", "Презаписвай sys.excepthook.", 0.125),
	}}, Filter{Language: python, OtherLanguages: []*regexp.Regexp{python, rust}, LanguagePenalty: 0.01})
	assert.Equal(t, []string{"Презаписвай sys.excepthook.", "Пази съобщенията идемпотентни."}, texts(got[0]))

	// Without a language nothing is dropped and nothing moves.
	got = Select([][]Candidate{{
		cand(rustBook, "Rust Atomics and Locks.pdf", "Използвай scoped threads.", 0.10),
		cand(pythonBook, "Python Cookbook.pdf", "Презаписвай sys.excepthook.", 0.125),
	}}, Filter{LanguagePenalty: 0.01})
	assert.Equal(t, []string{"Използвай scoped threads.", "Презаписвай sys.excepthook."}, texts(got[0]))
}

// A line farther than the limit goes: an item may be left with nothing, and that is the answer.
func TestSelectDropsWhatIsFar(t *testing.T) {
	got := Select([][]Candidate{
		{cand(pythonBook, "Python Cookbook.pdf", "Използвай logging.", 0.15), cand(pythonBook, "Python Cookbook.pdf", "Далечно.", 0.19)},
		{cand(pythonBook, "Python Cookbook.pdf", "Нищо близко.", 0.21)},
	}, Filter{MaxDistance: 0.17})
	assert.Equal(t, []string{"Използвай logging."}, texts(got[0]))
	assert.Empty(t, got[1], "nothing in the books for this one")
}

// A line among the candidates of many items is near everything and goes from all of them; a line
// found twice for one item counts once.
func TestSelectDropsTheLinesNearEveryItem(t *testing.T) {
	sticky := cand(pythonBook, "Python Cookbook.pdf", "Обработвай OSError при os.fork.", 0.16)
	own := func(text string) Candidate { return cand(pythonBook, "Python Cookbook.pdf", text, 0.14) }
	got := Select([][]Candidate{
		{sticky, own("Използвай logging."), sticky},
		{sticky, own("Използвай async за I/O.")},
		{sticky, own("Пиши тестове.")},
		{own("Използвай Queue за GUI нишката.")},
	}, Filter{StickyItems: 2})
	assert.Equal(t, []string{"Използвай logging."}, texts(got[0]))
	assert.Equal(t, []string{"Използвай async за I/O."}, texts(got[1]))
	assert.Equal(t, []string{"Пиши тестове."}, texts(got[2]))
	assert.Equal(t, []string{"Използвай Queue за GUI нишката."}, texts(got[3]))
}

// The same rule twice (two parts or two books) is shown once; a rule much like a kept one goes too
// when SameWords asks for it; the first PerItem lines stay, nearest first.
func TestSelectKeepsOneOfTheSame(t *testing.T) {
	other := uuid.New()
	got := Select([][]Candidate{{
		cand(pythonBook, "Mastering_FastAPI_with_Python.pdf", "Използвай Uvicorn с флага --reload за разработка.", 0.15),
		cand(other, "FastAPI_2.pdf", "Използвай Uvicorn с флага --reload за разработка!", 0.151),
		cand(pythonBook, "Mastering_FastAPI_with_Python.pdf", "Използвай флага --reload на Uvicorn за разработка.", 0.152),
		cand(pythonBook, "Mastering_FastAPI_with_Python.pdf", "Използвай HTTPException за отговорите.", 0.153),
		cand(pythonBook, "Mastering_FastAPI_with_Python.pdf", "Зареждай променливите с python-dotenv.", 0.154),
	}}, Filter{SameWords: 0.7, PerItem: 2})
	assert.Equal(t, []string{"Използвай Uvicorn с флага --reload за разработка.", "Използвай HTTPException за отговорите."}, texts(got[0]))

	got = Select([][]Candidate{{
		cand(pythonBook, "a.pdf", "Използвай Uvicorn с флага --reload за разработка.", 0.15),
		cand(pythonBook, "a.pdf", "Използвай флага --reload на Uvicorn за разработка.", 0.151),
		cand(pythonBook, "a.pdf", "Пускай Uvicorn с флага --reload при разработка.", 0.152),
	}}, Filter{})
	assert.Equal(t, []string{"Използвай Uvicorn с флага --reload за разработка.", "Пускай Uvicorn с флага --reload при разработка."},
		texts(got[0]), "without SameWords only the same words, in any order, count as the same")
}

// The nearest lines come from the books of the categories asked, nearest first, at most perQuery.
func TestNearestReadsOnlyTheCategories(t *testing.T) {
	e := newImportEnv(t)
	embedder := &llm.MockEmbedder{}
	code := e.book(t, "programming", 11)
	cook := e.book(t, "cooking", 11)
	for _, f := range []struct {
		id   uuid.UUID
		text string
	}{{code.ID, "Използвай модула logging."}, {cook.ID, "Използвай модула logging в кухнята."}} {
		_, err := Resume(e.ctx, e.d, f.id, e.user, 1)
		require.NoError(t, err)
		require.NoError(t, SavePart(e.ctx, e.d, embedder, f.id, e.user, 1, []Line{{Kind: KindRule, Text: f.text}, {Kind: KindTheme, Text: "Логване."}}))
	}

	got, err := Nearest(e.ctx, e.d, embedder, e.user, []string{"Използвай модула logging.", "друго"}, []string{"programming"}, 5)
	require.NoError(t, err)
	require.Len(t, got, 2)
	require.Len(t, got[0], 2)
	assert.Equal(t, "Използвай модула logging.", got[0][0].Text, "the same text is the nearest")
	for _, c := range append(got[0], got[1]...) {
		assert.Equal(t, code.ID, c.FileID, "only the book of the category")
		assert.Equal(t, "programming", c.Category)
	}

	got, err = Nearest(e.ctx, e.d, embedder, e.user, []string{"x"}, []string{"programming", "cooking"}, 3)
	require.NoError(t, err)
	assert.Len(t, got[0], 3, "at most perQuery")
}
