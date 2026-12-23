package bills

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAsksOfWaiting(t *testing.T) {
	for _, m := range []string{"А колко е ДДС-то?", "За какъв период е?", "от кого е фактурата", "Какъв е клиентският номер?", "колко киловата съм изхарчил?", "Какво пише в нея?", "Защо сметката е толкова голяма?"} {
		require.True(t, AsksOfWaiting(m), m)
	}
	for _, m := range []string{"Какво ще е времето утре?", "Колко платих за тока досега?", "Колко е общо за всички сметки?", "Как си?", "да", "Сметката е за тока", "Коя е другата сметка?", "Колко платих на фирмата досега?"} {
		require.False(t, AsksOfWaiting(m), m)
	}
}

func TestWaitingText(t *testing.T) {
	s := &Service{}
	s.waiting.put("a", "tok.pdf", "ДДС 20 %: 8,12 EUR")
	require.Equal(t, "ДДС 20 %: 8,12 EUR", s.WaitingText("a", Bill{FileName: "tok.pdf"}))
	require.NotContains(t, s.WaitingText("a", Bill{FileName: "voda.pdf", Issuer: "Водоснабдяване"}), "8,12", "the text of another bill")
	require.Contains(t, s.WaitingText("b", Bill{FileName: "tok.pdf", Issuer: "Ток ЕАД"}), "Ток ЕАД", "the server started again: the fields")
	s.waiting.forget("a")
	require.NotContains(t, s.WaitingText("a", Bill{FileName: "tok.pdf"}), "8,12")
	for i := range maxWaitingTexts + 5 {
		s.waiting.put(fmt.Sprint(i), "x", "y")
	}
	require.LessOrEqual(t, len(s.waiting.kept), maxWaitingTexts)
}
