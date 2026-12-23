package codeanswers

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAsksIfSure(t *testing.T) {
	for _, yes := range []string{
		"Сигурна ли си, че го пише там, или си го измисли?", "Наистина ли го пише там?", "сигурна ли си че така пише в книгата", "Точно ли това пише?",
		"или си го измисляш?", "Да не си го измисли?", "Покажи ми къде го пише", "покажи ми къде точно пише това", "Are you sure the book says that?", "did you make it up?",
	} {
		assert.True(t, asksIfSure(yes), yes)
	}
	for _, no := range []string{
		"Сигурна ли си, че утре няма да вали?", "Сигурна ли си?", "Сигурен съм, че го пише там", "Какво пише в книгата?", "Откъде знаеш?", "покажи ми къде е Плевен",
		"Измисли ми приказка", "Той си го измисли", "", "наистина ли пише там " + strings.Repeat("и още нещо ", 12),
	} {
		assert.False(t, asksIfSure(no), no)
	}
}

func TestTheQuotesAreWholeSentences(t *testing.T) {
	first := "Гневът е кратко безумие, защото и той не се владее и забравя приличието."
	pieces := quotePieces("Писмо първо\n\n" + first + " Той е слаб. Най-доброто лекарство срещу гнева е отлагането, защото с времето той губи сила.\n\nКрат.\n\n" +
		"Дума, пренесена на нов ред в печат-\nната книга, се слепва отново в едно цяло изречение.")
	require.Len(t, pieces, 3)
	assert.Equal(t, first, pieces[0])
	assert.Equal(t, "Той е слаб. Най-доброто лекарство срещу гнева е отлагането, защото с времето той губи сила.", pieces[1], "a short sentence goes with the next")
	assert.Equal(t, "Дума, пренесена на нов ред в печатната книга, се слепва отново в едно цяло изречение.", pieces[2])
	assert.LessOrEqual(t, utf8.RuneCountInString(quotePieces(strings.Repeat("дума ", 200))[0]), sureQuoteMost)
	assert.Empty(t, quotePieces(""))
}

type lastFirst struct{ err error }

func (r lastFirst) Rerank(_ context.Context, _ string, docs []string) ([]float64, error) {
	scores := make([]float64, len(docs))
	for i := range docs {
		scores[i] = float64(i)
	}
	return scores, r.err
}

func TestTheNearestQuotes(t *testing.T) {
	ctx := context.Background()
	quotes := func() []bookQuote {
		return []bookQuote{{text: "За приятелството и доверието между хората"}, {text: "Гневът минава с отлагането и с времето"}, {text: "За пътуванията на стари години"}}
	}
	best := func(q []bookQuote) int {
		at := 0
		for i := range q {
			if q[i].score > q[at].score {
				at = i
			}
		}
		return at
	}
	const said = "Сенека съветва да отлагаш, когато си гневен: времето лекува гнева"
	q := quotes()
	(&Answers{}).scoreQuotes(ctx, q, said)
	assert.Equal(t, 1, best(q), "by the words they share")
	q = quotes()
	(&Answers{Rank: lastFirst{}}).scoreQuotes(ctx, q, said)
	assert.Equal(t, 2, best(q), "the second model decides")
	q = quotes()
	(&Answers{Rank: lastFirst{err: errors.New("off")}}).scoreQuotes(ctx, q, said)
	assert.Equal(t, 1, best(q), "without it the words do")
}

func TestSureWithNoAnswerBefore(t *testing.T) {
	a := &Answers{}
	assert.Empty(t, a.sureAnswer(context.Background(), uuid.New(), "Наистина ли го пише там?", nil, EarlierAnswer{}, ""))
	assert.Empty(t, a.sureAnswer(context.Background(), uuid.New(), "Сигурна ли си?", storedAnswer("Да.", ptr("")), EarlierAnswer{}, ""))
	assert.Equal(t, whenceNothingText, a.sureAnswer(context.Background(), uuid.New(), "Наистина ли го пише там?", storedAnswer("Човекът има 206 кости.", ptr("")), EarlierAnswer{}, ""),
		"nothing was read, and it is said")
}

// The words of the publisher about the author are not the author's (2026-12-23).
func TestAPageAboutTheBookIsQuotedLast(t *testing.T) {
	for _, h := range []string{"ЗА АВТОРА, стр. 3", "ЗА КНИГАТА › МАРК АВРЕЛИЙ — ИМПЕРАТОР И ФИЛОСОФ, стр. 7", "Предговор", "Част I › Бележки на преводача", "ABOUT THE AUTHORS", "Preface, стр. 9"} {
		assert.True(t, aboutTheBook.MatchString(h), h)
	}
	for _, h := range []string{"", "ВТОРА КНИГА, стр. 38", "Глава 1. Въведение", "Глава 4. За авторитета", "Introduction to Philosophy"} {
		assert.False(t, aboutTheBook.MatchString(h), h)
	}
	about, own, far := bookQuote{text: "a", about: true, score: 9}, bookQuote{text: "b", score: 2}, bookQuote{text: "c", score: 1}
	assert.Equal(t, []bookQuote{own, far}, nearestQuotes([]bookQuote{about, far, own}))
	assert.Equal(t, []bookQuote{own}, nearestQuotes([]bookQuote{about, own}), "one of the book is enough")
	assert.Equal(t, []bookQuote{about}, nearestQuotes([]bookQuote{about}), "nothing else is there")

	all := []bookQuote{{file: "a"}, {file: "a", chapter: "Писмо X"}, {file: "b"}}
	beforeTheFirstChapter(all)
	assert.True(t, all[0].about, "before the first chapter")
	assert.False(t, all[1].about)
	assert.False(t, all[2].about, "a book with no chapters at all")
}
