// Package places finds where in a long text the thing a person asks about stands: a page that does not
// fit in the conversation, a file of the folder longer than one reading (P176, package E, 2026-12-22).
//
// Until then only the beginning of such a text was seen: "А какво пише в последния раздел на
// страницата?" was answered with "виждам само началото", and of a diary of 700 lines a question about
// its middle was read three times from the first line on and given up.
//
// The text is parted in blocks. The reranker of the local model's server says which are nearest to the
// question: it reads both together, so a question in Bulgarian finds its place in an English article,
// which no comparison of words can ("Колко време е отнело обучението" - "Training took 3.5 days";
// measured on three real pages of 53 to 139 blocks: 0.5-1.4 s, the right place among the first three in
// 9 of 10). Without it, or when it is slow, the words they share decide.
package places

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"go-monolith/internal/textutil"
)

const (
	// blockRunes is the size of a block, as measured; a text of more than maxBlocks of them has bigger
	// ones, so that the ranking stays within its time.
	blockRunes = 900
	maxBlocks  = 400
	// rankTimeout bounds the reranking: 139 blocks took 1.4 s, and 4.4 s when the server had other work.
	rankTimeout = 8 * time.Second
	// questionRunes cuts the question for the reranker.
	questionRunes = 400
	// nearBest: a line belongs to the lines found when it has this much of the best line's weight.
	nearBest = 0.7
	// fewTexts: a word in so few of them is never too common.
	fewTexts = 3
)

// Ranker scores documents against a question, higher is nearer (llm.Reranker).
type Ranker interface {
	Rerank(ctx context.Context, query string, documents []string) ([]float64, error)
}

// Block is a part of a text: the lines From to To, counted from 1.
type Block struct {
	From, To int
	Text     string
}

// Blocks parts lines into blocks of whole lines. A line longer than a block is one of its own.
func Blocks(lines []string) []Block {
	total := 0
	for _, l := range lines {
		total += utf8.RuneCountInString(l) + 1
	}
	size := max(blockRunes, total/maxBlocks)
	var out []Block
	var b strings.Builder
	from, runes := 0, 0
	flush := func(to int) {
		if text := strings.Trim(b.String(), "\n"); strings.TrimSpace(text) != "" {
			out = append(out, Block{From: from, To: to, Text: text})
		}
		b.Reset()
		from, runes = 0, 0
	}
	for i, l := range lines {
		n := utf8.RuneCountInString(l) + 1
		if from > 0 && runes+n > size {
			flush(i)
		}
		if from == 0 {
			from = i + 1
		}
		b.WriteString(l)
		b.WriteByte('\n')
		runes += n
	}
	if from > 0 {
		flush(len(lines))
	}
	return out
}

// PageLines are the lines of the text of a page, a long paragraph in pieces, so that no block is much
// bigger than the others.
func PageLines(text string) []string {
	var out []string
	for _, l := range strings.Split(text, "\n") {
		if strings.TrimSpace(l) == "" {
			continue
		}
		out = append(out, textutil.Pieces(l, 2*blockRunes)...)
	}
	return out
}

// Nearest are the indexes of the blocks, the nearest to the question first. ranked tells that the
// reranker ordered all of them; without it (none, or err says why it could not) only the blocks that
// share words with the question are there, and none may be.
func Nearest(ctx context.Context, r Ranker, question string, blocks []Block) (order []int, ranked bool, err error) {
	if len(blocks) == 0 {
		return nil, false, nil
	}
	if r != nil {
		var scores []float64
		if scores, err = rank(ctx, r, question, blocks); err == nil {
			return descending(scores, math.Inf(-1)), true, nil
		}
	}
	texts := make([]string, len(blocks))
	for i, b := range blocks {
		texts[i] = b.Text
	}
	return descending(weigh(texts, Words(question)), 0), false, err
}

func rank(ctx context.Context, r Ranker, question string, blocks []Block) ([]float64, error) {
	docs := make([]string, len(blocks))
	for i, b := range blocks {
		docs[i] = b.Text
	}
	rctx, cancel := context.WithTimeout(ctx, rankTimeout)
	defer cancel()
	scores, err := r.Rerank(rctx, textutil.Fit(question, questionRunes), docs)
	if err == nil && len(scores) != len(blocks) {
		err = fmt.Errorf("the reranker gave %d scores for %d parts", len(scores), len(blocks))
	}
	return scores, err
}

// descending are the indexes of the scores above floor, the highest first, equals in their order.
func descending(scores []float64, floor float64) []int {
	var out []int
	for i, s := range scores {
		if s > floor {
			out = append(out, i)
		}
	}
	slices.SortStableFunc(out, func(a, b int) int {
		switch {
		case scores[a] > scores[b]:
			return -1
		case scores[a] < scores[b]:
			return 1
		}
		return 0
	})
	return out
}

// Lines are the indexes of the lines that hold the words of a question, in their order: the ones with
// the most of them, a rare word counting for more. None when no word is there, or all are everywhere.
func Lines(lines []string, question string) []int {
	scores := weigh(lines, Words(question))
	best := 0.0
	for _, s := range scores {
		best = max(best, s)
	}
	if best == 0 {
		return nil
	}
	var out []int
	for i, s := range scores {
		if s >= nearBest*best {
			out = append(out, i)
		}
	}
	return out
}

// weigh gives each text the sum of the weights of the words it holds: the fewer texts have a word, the
// more it tells. A word in more than a third of them (and in more than fewTexts) tells nothing.
func weigh(texts, words []string) []float64 {
	scores := make([]float64, len(texts))
	if len(words) == 0 {
		return scores
	}
	split := make([][]string, len(texts))
	for i, t := range texts {
		split[i] = fields(t)
	}
	for _, w := range words {
		var in []int
		for i, ws := range split {
			if slices.ContainsFunc(ws, func(x string) bool { return SameWord(w, x) }) {
				in = append(in, i)
			}
		}
		if len(in) == 0 || len(in) > max(fewTexts, len(texts)/3) {
			continue
		}
		weight := math.Log(1 + float64(len(texts))/float64(len(in)))
		for _, i := range in {
			scores[i] += weight
		}
	}
	return scores
}

func fields(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// SameWord tells whether two lower-case words are forms of one: "купил" and "купих", "кола" and
// "колата". A number is only itself.
func SameWord(a, b string) bool {
	if a == b {
		return true
	}
	ra, rb := []rune(a), []rune(b)
	if len(ra) > len(rb) {
		ra, rb = rb, ra
	}
	if unicode.IsDigit(ra[0]) || unicode.IsDigit(rb[0]) {
		return false
	}
	common := 0
	for common < len(ra) && ra[common] == rb[common] {
		common++
	}
	switch n := len(ra); {
	case n >= 5:
		return common >= max(4, min(n-1, 6))
	case n == 4:
		return common == 4 || common == 3 && len(rb) <= 5
	default:
		return n == 3 && common == 3 && len(rb) <= 5
	}
}

// Words are the words of a question that can name a place in a text, each once: not the asking itself,
// nor the words for the page or the file. None for "прочети я и ми кажи най-важното": such a request is
// about the whole.
func Words(question string) []string {
	var out []string
	for _, w := range fields(question) {
		if utf8.RuneCountInString(w) < 3 && !unicode.IsDigit([]rune(w)[0]) || noPlace[w] || slices.Contains(out, w) {
			continue
		}
		out = append(out, w)
	}
	return out
}

// noPlace are the words that name no place in a text.
var noPlace = set(`
а ако ала ами кога без беше би биха бих бил била било били бъде вече ви виж видиш във ведно все всеки всичко всички всяка вярно
го горе да дай дали даже две дните до добре докато друг друга други другото доколко ден днес е един една едно ето
за защо защото и или има имам имаш имаме имат има искам иска каза казва казват кажи кажеш кажете как каква какви какво какъв каквото като ката
когато кого което които който коя която кое кой кои колко къде кратко ли лесно ма между мен мене ми мисли мислиш могат може можеш можем моля моята моя мой моите му
на над накратко накрая намери най насам наш нашите наша не него нея нещо нещата неща ни нито ние никакво нищо но някакво някакви няколко някой някъде
об обобщи обясни ок около онази онова онези оттам от отвори отново още
пак пише пишат писал писала писали по повече под погледни подробно подробности покажи помогни после потърси при пред преди през припомни прочети прочетеш прочел прочетох просто провери
разкажи разгледай разбра разбираш разбирам резюме резюмирай
са само свое своя се сега си след смяташ сме става стават със същото съм сте смисъл
така там твърди твърдят твое твоя твоите те теб тебе тези ти тия това тогава този тоя толкова той тук тя тях тази
чета четеш чрез ще щото я яко тема темата става важно важното важни важен важните главно главното основно основното интересно интересното интересни мнение мнението
съдържа съдържание съдържанието същност същината говори говорят говориш прави правят
файл файла файлът файлове файловете папка папката страница страницата страници статия статията статии текст текста текстът линк линка линкът сайт сайта сайтът адрес документ документа код кода
лили моля здравей благодаря привет
днес утре вчера довечера снощи тази вечер вечерта сутринта сутрин смятам мисля ходи ходя
the and for not are was were what which who whom whose where when why how does did can could would should will shall may might must
this that these those there here from with into onto about over under than then them they their its his her him you your our out off all any some more most
tell say says said give show find look see read open check please summarize summarise summary explain translate think opinion main important interesting
file files page pages article articles link site website text document folder code lili
have has had been being just only also very
`)

func set(words string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(words) {
		out[w] = true
	}
	return out
}
