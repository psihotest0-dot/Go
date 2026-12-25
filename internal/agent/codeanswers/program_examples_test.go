package codeanswers

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/llm"
)

func TestTheCodeCalculates(t *testing.T) {
	for text, want := range map[string]float64{
		"3*2.50*(1-10/100)": 6.75, "3 × 2,50 * (1 - 10%)": 6.75, "1000*(1+10/100)^2": 1210, "1000*(1+10/100)**2": 1210,
		"-2^2": -4, "2^3^2": 512, "10-4-3": 3, "8/4/2": 1, "2*-3": -6, "((5))": 5, "1 000+1": 1001,
		"min(13,5; 9)": 9, "2+max(1, 3*2, 4)": 8, "2*sqrt(9+16)": 10,
	} {
		got, _, err := calculate(text)
		require.NoError(t, err, text)
		assert.InDelta(t, want, got, 1e-9, text)
	}
	for _, text := range []string{"", "5/0", "max(2;3", "sum(2;3)", "sqrt(0-4)", "sqrt 4", "(1+2", "1+2)", "2+", "A1+3", "1..2", "2 3 x"} {
		_, _, err := calculate(text)
		assert.Error(t, err, text)
	}
	_, used, err := calculate("3*2,5-1")
	require.NoError(t, err)
	assert.Equal(t, []float64{3, 2.5, 1}, used)
}

// The examples of the trials (measurements/p194_code_2026-12-25/examples): the code calculates what they show.
func TestTheCodePutsTheNumbersInAnExample(t *testing.T) {
	for _, c := range []struct {
		do, get string
		sums    []string
		words   string
		want    string
	}{
		{"Вписваш 1000 €, 10% лихва и 2 години", "накрая [1] €", []string{"1000*(1+10/100)^2"}, "", "накрая 1210 €"},
		{"Вписваш сметка 100 €, 4 души и 10% бакшиш", "по [1] € на човек", []string{"100*1.1/4"}, "", "по 27,50 € на човек"},
		{"Вписваш 50.50 и 30 за храна, 20 за транспорт", "храна [1], общо [2]", []string{"50.50+30", "[1]+20"}, "", "храна 80,5, общо 100,5"},
		{"Вписваш 100 € на трима: 3", "по [1] €", []string{"100/3"}, "", "по 33,33 €"},
		{"Вписваш 1 литър", "остава [1] литър", []string{"2-1"}, "цел 2 литра", "остава 1 литър"},
		{"Вписваш 500 км и 40 литра", "разход [1] л/100 км", []string{"40/500*100"}, "", "разход 8 л/100 км"},
		{"Вписваш 15 км", "общо [1] €", []string{"2+10*1.2+5*1"}, "такса 2 евро, 1,20 на километър, след 10 км по 1 евро", "общо 19 €"},
		{"Паркираш 10 часа", "плащаш [1] €", []string{"min((10-1)*1,50; 9)"}, "първият е безплатен, после 1,50, най-много 9", "плащаш 9 €"},
		{"Файлът има 10, 20 и 60", "средно [1]", []string{"(10+20+60)/3"}, "", "средно 30"},
		{"Добавяш хляб за 2026-12-30 и сметки за 2026-12-28", "първо сметки (2026-12-28), после хляб (2026-12-30)", nil, "", "първо сметки (2026-12-28), после хляб (2026-12-30)"},
		{"Продаваш 10 броя по 20 € с 10%", "общо 180 €", []string{"10*20*(1-10/100)"}, "", "общо 180 €"},
		{"Пробваш 7 грешни букви", "край", nil, "", "край"},
	} {
		got, why := guess{Do: c.do, Get: c.get, Sums: c.sums}.result(c.words)
		assert.Empty(t, why, c.do)
		assert.Equal(t, c.want, got)
	}
}

func TestAnExampleThatIsNotSureIsNotShown(t *testing.T) {
	for _, c := range []struct {
		do, get string
		sums    []string
		why     string
	}{
		{"Продаваш 3 мляко", "общо 5,40 €", nil, "a number from nowhere"},
		{"Продаваш 10 броя по 6 €", "общо 59 €", []string{"10*6"}, "a number from nowhere"},
		{"Продаваш 3 мляко по 2 €", "общо [2] €", []string{"3*2"}, "a number without a sum"},
		{"Продаваш 3 мляко", "общо [1] €", []string{"3*2.75"}, "a sum with a number nobody said"},
		{"Вписваш 5 и 0", "грешка [1]", []string{"5/0"}, "a sum that cannot be done"},
		{"Вписваш 5", "общо [1]", []string{"[2]+5", "5"}, "a sum that cannot be done"},
		{"Познаваш буквата я", "я_ _ _я", nil, "it draws"},
		{"Пишеш 50, а програмата казва „по-малко“", "По-малко", nil, "it says nothing new"},
		{"Вписваш 1, 2, 3, 4 и 5", "1, 2, 3, 4, 5 и общо [1]", []string{"1+2+3+4+5"}, "too many numbers"},
	} {
		got, why := guess{Do: c.do, Get: c.get, Sums: c.sums}.result("")
		assert.Empty(t, got, c.do)
		assert.Equal(t, c.why, why, c.do)
	}
}

func TestTheStepsAndTheExpressionsComeToTheSame(t *testing.T) {
	for _, c := range []struct {
		steps string
		done  []float64
		want  bool
	}{
		{"1 час безплатен, остават 4 часа; 4*1.5=6; 6 не е над 9; общо 6", []float64{9}, false},
		{"3*20=60; 60 е над 50, значи доставка 0; общо 60", []float64{64}, false},
		{"3*20=60; 60 е над 50, значи доставка 0; общо 60+0=60", []float64{60}, true},
		{"60/12=5 литра; 5*8=40; общо 40", []float64{5, 40}, true},
		{"200/1.2=166.67; общо 166.67", []float64{200 / 1.2}, true},
		{"50-60, значи аз му дължа 10", []float64{-10}, true},
		{"10*2=20; няма такса", []float64{25}, false},
		{"от стария дълг се вади върнатото", []float64{60}, true},
		{"над 5 е отказано", nil, true},
		{"", []float64{3}, true},
	} {
		assert.Equal(t, c.want, agree(c.steps, c.done, c.done), c.steps)
	}
	assert.False(t, agree("50-20=30; 20*10%=2; общо отстъпка 2", []float64{30, 2}, []float64{30, 20, 10}), "the example shows another number")
}

func TestTheSchemaOfTheExamplesCanBeSent(t *testing.T) {
	_, err := llm.SchemaJSON(examplesSchema)
	require.NoError(t, err)
}
