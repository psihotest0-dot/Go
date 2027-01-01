package claims

import (
	"testing"
	"time"
)

// FuzzAnswer gives the checks of an answer any text, and any text as the results it is checked against.
// To look for new ones: go test ./internal/agent/claims -fuzz FuzzAnswer -fuzztime 60s
func FuzzAnswer(f *testing.F) {
	f.Add("Билетът е 12 евро, отворено е до 18:30.", "Вход: 12,00 €. Работно време 9-18.30 ч.")
	f.Add("Запазих го във файла план.md.", "")
	f.Add("В понеделник, 5 януари, е 1,5 млн. долара и 20 %.", "1 500 000 USD")
	f.Add("на всеки 0 минути", "0 0,0 99999999999999999999999")
	now := time.Date(2027, 1, 2, 0, 15, 0, 0, time.UTC)
	f.Fuzz(func(t *testing.T, a, results string) {
		Numbers(a, Evidence{Results: results, Context: results})
		WrongWeekday(a, now)
		BackgroundWork(a)
		BillOrReminder(a, false)
		OnlyNotedFor(a)
		AtAnHour(a)
		DeliversExtraction(a)
		PromisesWork(a)
		PromisesFile(a)
		LeavesTheWork(a)
		FileChange(a, false, true)
		AddedToList(a)
		SavedToNotes(a)
		NoOtherSource(a)
		Lookup(a, true)
		TheTexts(a)
		CorrectsIt(a)
		ToRemember(a)
		RemovesIt(a)
		ToRemove(a)
		DoneOrSilent(a)
	})
}
