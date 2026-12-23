package jobs

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/db"
)

func judged(relation factRelation, ms ...db.Memory) []keptMemory {
	var kept []keptMemory
	for _, m := range ms {
		kept = append(kept, keptMemory{Memory: m, relation: relation})
	}
	return kept
}

// P179, package G: what the model said about the two sentences decides, not the kind of the fact.
func TestDecideFactByTheRelation(t *testing.T) {
	pictures := memoryWithValue("active", "марки")
	dune := memoryWithValue("active", "Dune: Awakening")
	waiting := memoryWithValue("candidate", "Варна")
	sofia := memoryWithValue("active", "София")

	t.Run("two interests stand side by side", func(t *testing.T) {
		got := decideFact(Fact{FactKey: "interests"}, nil, judged(relationBoth, pictures, dune))
		assert.Equal(t, factAction{store: true, status: "active"}, got)
	})
	t.Run("what an active memory already says is not stored", func(t *testing.T) {
		got := decideFact(Fact{FactKey: "interests"}, nil, append(judged(relationBoth, pictures), judged(relationSame, dune)...))
		assert.Equal(t, factAction{}, got)
	})
	t.Run("nor does its own waiting copy stay", func(t *testing.T) {
		got := decideFact(Fact{FactKey: "interests"}, &waiting, judged(relationSame, dune))
		assert.Equal(t, factAction{supersede: ids(waiting)}, got)
	})
	t.Run("an explicit change takes away only what it contradicts", func(t *testing.T) {
		got := decideFact(Fact{IsExplicitChange: true}, nil, append(judged(relationBoth, pictures), judged(relationContradicts, sofia)...))
		assert.Equal(t, "active", got.status)
		assert.Equal(t, ids(sofia), got.supersede)
	})
	t.Run("a silent contradiction waits", func(t *testing.T) {
		got := decideFact(Fact{}, nil, append(judged(relationBoth, pictures), judged(relationContradicts, sofia)...))
		assert.Equal(t, "candidate", got.status)
		assert.Empty(t, got.supersede)
	})
	t.Run("said again in other words it replaces what it contradicted", func(t *testing.T) {
		got := decideFact(Fact{}, nil, append(judged(relationContradicts, sofia), judged(relationSame, waiting)...))
		assert.Equal(t, "active", got.status)
		assert.ElementsMatch(t, ids(sofia, waiting), got.supersede)
	})
	t.Run("a waiting fact nobody contradicts any more becomes active", func(t *testing.T) {
		got := decideFact(Fact{}, &waiting, judged(relationBoth, pictures))
		assert.Equal(t, factAction{store: true, status: "active"}, got)
	})
}

// The three memories that waited on 2026-12-22 for no reason: a second interest is active at once,
// a near-copy of a kept memory is not stored, whatever kind the model gave it.
func TestConsolidationStoresASecondInterestAtOnce(t *testing.T) {
	const (
		pictures = "Ивайло колекционира марки"
		show     = "Ивайло се интересува от шахмат"
		copied   = "Ивайло събира марки"
	)
	e := newConsolidationEnv(t,
		factJSON("interests", "марки", pictures, false),
		factJSON("interests", "шахмат", show, false),
		factJSON("hobby", "марки", copied, false),
	)
	var asked []string
	e.llm.relation = func(kept, statement string) factRelation {
		asked = append(asked, kept+" | "+statement)
		if strings.Contains(kept, "марки") && strings.Contains(statement, "марки") {
			return relationSame
		}
		return relationBoth
	}
	e.say("Колекционирам марки")
	e.say("Харесва ми и шахмат")
	e.say("Събирам марки")

	assert.Equal(t, map[string]string{pictures: "active", show: "active"}, e.statuses())
	assert.Contains(t, asked, pictures+" | "+show)
	assert.Contains(t, asked, pictures+" | "+copied, "a memory of another kind is compared by its meaning")
	assert.Len(t, asked, 3, "every kept memory is compared once")
}

// A home that changed replaces the old one and nothing else of the same kind.
func TestConsolidationReplacesOnlyWhatIsContradicted(t *testing.T) {
	const likesSea = "Обича морето край София"
	e := newConsolidationEnv(t,
		factJSON("location", "София", inSofia, false),
		factJSON("location", "морето", likesSea, false),
		factJSON("location", "Варна", inVarna, true),
	)
	e.llm.relation = func(kept, statement string) factRelation {
		if strings.HasPrefix(kept, "Живея") && strings.HasPrefix(statement, "Живея") {
			return relationContradicts
		}
		return relationBoth
	}
	e.say("Живея в София")
	e.say("Обичам морето")
	e.say("Преместих се във Варна")

	assert.Equal(t, map[string]string{likesSea: "active", inVarna: "active"}, e.statuses())
}

// Two names cannot both be his name in the prompt, whatever the model says of them.
func TestASecondNameWaits(t *testing.T) {
	e := newConsolidationEnv(t,
		`[{"evidence": "Казвам се Ивайло", "fact_key": "name", "value": "Ивайло", "statement": "Потребителят се казва Ивайло", "is_explicit_change": false}]`,
		`[{"evidence": "Казвам се Иво", "fact_key": "name", "value": "Иво", "statement": "Потребителят се казва Иво", "is_explicit_change": false}]`,
	)
	e.llm.relation = func(string, string) factRelation { return relationBoth }
	e.say("Казвам се Ивайло")
	e.say("Казвам се Иво")

	assert.Equal(t, map[string]string{"Потребителят се казва Ивайло": "active", "Потребителят се казва Иво": "candidate"}, e.statuses())
}

// The questions to the model are bounded, and beyond the bound the kind decides as before.
func TestAFactIsComparedWithABoundedNumberOfMemories(t *testing.T) {
	e := newConsolidationEnv(t)
	for i := range comparedMemories + 3 {
		statement := "Ивайло харесва филм номер " + strings.Repeat("и", i+1)
		_, err := e.database.Pool.Exec(e.ctx, `INSERT INTO memories (user_id, content, status, embedding, embedding_model, importance, metadata, content_hash)
			SELECT $1, $2::text, 'active', array_fill(0.1, ARRAY[384])::vector, 'test', 1, '{"fact_key": "film"}', $3::text`, e.user.ID, statement, uuid.NewString())
		require.NoError(t, err)
	}
	asked := 0
	e.llm.relation = func(string, string) factRelation { asked++; return relationBoth }
	kept, err := e.worker.keptNextTo(e.ctx, e.user.ID, Fact{FactKey: "film", Statement: "Ивайло харесва още един филм"}, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, comparedMemories, asked)
	require.Len(t, kept, comparedMemories+3)
	assert.Equal(t, relationUnknown, kept[len(kept)-1].relation)
}

// The model takes a thing that stopped for one more fact; the code does not.
func TestAThingThatStopped(t *testing.T) {
	for _, c := range []struct {
		kept, statement string
		model, want     factRelation
	}{
		{"Ивайло тренира бокс.", "Ивайло вече не тренира.", relationBoth, relationContradicts},
		{"Ивайло ходи на фитнес.", "Ивайло спря да ходи на фитнес.", relationBoth, relationContradicts},
		{"Петър пуши.", "Петър отказа цигарите.", relationBoth, relationUnknown},
		{"Петър пуши.", "Петър мисли да откаже цигарите.", relationBoth, relationBoth},
		{"Петър вече не пуши.", "Петър спря да пие кафе.", relationBoth, relationBoth},
		{"Ивайло играе Battlefield.", "Ивайло играе Dune.", relationBoth, relationBoth},
		{"Петър пуши.", "Петър отказа цигарите.", relationSame, relationSame},
		// "обича" goes with anything: only what is named can be what stopped (P190).
		{"Ивайло обича леща.", "Ивайло вече не обича боб.", relationBoth, relationUnknown},
		{"Ивайло обича месо с боб.", "Ивайло вече не обича боб.", relationBoth, relationContradicts},
		{"Ивайло пие чая си със захар.", "Ивайло вече не пие чай.", relationBoth, relationUnknown}, // "чая" is another form: the model alone
		{"Ивайло се интересува от медицина.", "Ивайло вече не обича мед.", relationBoth, relationUnknown},
		{"Ивайло обича мед.", "Ивайло спря меда.", relationBoth, relationContradicts},
		{"Ивайло пие чай вечер.", "Ивайло вече не пие чай.", relationBoth, relationContradicts},
		{"Ивайло пие кафе без захар.", "Ивайло вече не пие бира без алкохол.", relationBoth, relationUnknown},
		{"Ивайло играе шах.", "Ивайло спря да играе тетрис.", relationBoth, relationUnknown},
		{"Ивайло мрази боб със сметана.", "Ивайло вече не обича боб.", relationBoth, relationBoth},
		// Two things of his, not one that changed.
		{"Лекарят на Ивайло е д-р Мюлер.", "Зъболекарят на Ивайло е д-р Шмит.", relationContradicts, relationBoth},
		{"Сестрата на Ивайло се казва Мария.", "Майката на Ивайло се казва Мария.", relationContradicts, relationBoth},
		{"Сестрата на Ивайло се казва Мария.", "Ивайло няма сестра.", relationContradicts, relationContradicts},
		{"Домът на Ивайло е в Русе.", "Ивайло живее във Варна.", relationContradicts, relationContradicts},
		{"Ивайло живее във Варна.", "Домът на Ивайло е в Русе.", relationContradicts, relationContradicts},
		{"Ивайло играе Battlefield.", "Ивайло вече не играе.", relationBoth, relationContradicts},
		{"Ивайло няма куче.", "Кучето на Ивайло се казва Рекс.", relationContradicts, relationContradicts},
		{"Наемът на Ивайло е 700 евро.", "Наемът на Ивайло е 750 евро.", relationContradicts, relationContradicts},
		{"Ивайло живее в Русе.", "Ивайло живее във Варна.", relationContradicts, relationContradicts},
	} {
		assert.Equal(t, c.want, c.model.corrected(c.kept, c.statement, false, false), c.statement)
	}
	assert.Equal(t, relationUnknown, relationBoth.corrected("Казва се Ивайло", "Казва се Иво", true, true))
	assert.Equal(t, relationBoth, relationBoth.corrected("Казва се Ивайло", "Брат му е Иво", false, true), "a name beside a memory of another kind")
}

// A fact that waited and is said again is not compared with itself, and when an active memory says it
// by now, the waiting copy goes.
func TestTheWaitingCopyOfAKnownFactGoes(t *testing.T) {
	const varna, sameVarna = "Живея във Варна", "Домът ми е Варна"
	e := newConsolidationEnv(t, factJSON("location", "Варна", varna, false))
	for content, status := range map[string]string{varna: "candidate", sameVarna: "active"} {
		_, err := e.database.Pool.Exec(e.ctx, `INSERT INTO memories (user_id, content, status, embedding, embedding_model, importance, metadata, content_hash)
			SELECT $1, $2::text, $3::text, array_fill(0.1, ARRAY[384])::vector, 'test', 1, '{"fact_key": "location"}', $4::text`, e.user.ID, content, status, db.GenerateHash(content))
		require.NoError(t, err)
	}
	var asked []string
	e.llm.relation = func(kept, _ string) factRelation { asked = append(asked, kept); return relationSame }
	e.say("Живея във Варна")

	assert.Equal(t, map[string]string{sameVarna: "active"}, e.statuses())
	assert.Equal(t, []string{sameVarna}, asked)
}
