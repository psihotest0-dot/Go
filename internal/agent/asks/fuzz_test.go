package asks

import (
	"strings"
	"testing"
)

// FuzzMessage gives the readers of a request any text; a file, a link or an address they name stands in it.
// To look for new ones: go test ./internal/agent/asks -fuzz FuzzMessage -fuzztime 60s
func FuzzMessage(f *testing.F) {
	for _, s := range []string{"запиши го във файл план.md", "добави хляб към списък.txt", "виж https://example.com/a?b=1, и http://x.bg).", "прати го на ivan@example.com", "направи ми 5 файла",
		"да", "не, спри", "махни третия ред от бележки.docx", "отвори го в Gmail", "https://", "копирай ми план.pdf"} {
		f.Add(s)
	}
	known := []string{"план.md", "списък.txt"}
	f.Fuzz(func(t *testing.T, m string) {
		for _, n := range FileNames(m) {
			if n == "" {
				t.Errorf("FileNames(%q) has an empty name", m)
			}
		}
		for _, u := range URLs(m) {
			if !strings.Contains(m, u) {
				t.Errorf("URLs(%q): %q", m, u)
			}
			URLKey(u)
			HostOf(u)
		}
		if IsYes(m) && IsNo(m) {
			t.Errorf("%q is both a yes and a no", m)
		}
		FileToMake(m)
		ToRemoveFile(m)
		ToTakeOutOfFile(m)
		ToAppend(m)
		ToSave(m)
		ToWrite(m)
		ForNewFile(m)
		ForOfficeFile(m)
		FolderFile(m, known)
		FileToAddTo(m, known)
		ThingsToAddTo(m)
		WhetherToAdd(m)
		HowIntoLibrary(m)
		AboutLinks(m)
		ForMadeUpFile(m)
		ForManySteps(m)
		ForPaper(m)
		MailAddresses(m)
		WithoutMailAddresses(m)
		ForTheEnd(m)
		ForTheStart(m)
		TakesBack(m)
		IsStop(m)
	})
}
