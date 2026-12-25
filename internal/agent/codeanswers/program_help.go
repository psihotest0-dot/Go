package codeanswers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"go-monolith/internal/program"
	"go-monolith/internal/taskrun"
	"go-monolith/internal/textutil"
	"go-monolith/internal/userfiles"
)

// What the person asks about the programs they have (2026-12-25): which they are, how one is used, and the
// version before the last change. A question of how a program is used was the model's, which has never seen
// the program: it would have made the commands up. Here the local model reads the README and the code from
// the folder, and a command that is not in them is not said.

const (
	// maxHelpText is what of a program is read for a question: the local model has 16384 tokens for all.
	maxHelpText = 16000
	// maxBackRunes: a longer message says more than "върни старата версия", and is read as a change.
	maxBackRunes = 90
)

var (
	// usageWords: a message that may ask how a program is used.
	usageWords = regexp.MustCompile(`(?i)\?\s*$|(?:^|\P{L})(?:как|какво|какви|къде|защо|кога|мога\s+ли|с\s+какво|коя|кои|колко|обясни|подсети|припомни)(?:\P{L}|$)`)
	// listPrograms: "какви програми имам?", "кои програми си ми направила?".
	listPrograms = regexp.MustCompile(`(?i)^\P{L}*(?:(?:а|я|и)\s+)?(?:какви|кои|колко|покажи(?:\s+ми)?|изброй(?:\s+ми)?|дай\s+ми\s+списък\s+(?:на|с)|списък\s+(?:на|с))\s+(?:(?:са\s+)?(?:моите|всички|всичките|вече|ми)\s+)*програми(?:те)?\s*(?:ми)?(?:\s+(?:имам|съм\s+(?:ти\s+)?поръчвал\p{L}*|(?:си\s+)?(?:ми\s+)?(?:си\s+)?(?:направи|написа|прави)\p{L}*|съм\s+ти\s+поръчал\p{L}*)(?:\s+(?:вече|досега|до\s+сега|тук|при\s+теб))?)?\P{L}*$`)
	// myPrograms: without a verb only these mean the programs of the person.
	myPrograms = regexp.MustCompile(`(?i)имам|поръч|направи|написа|прави\p{L}*|моите|програмите`)
	// backWords ask for the version before the last change.
	backWords = regexp.MustCompile(`(?i)(?:^|\P{L})върн\p{L}*(?:\P{L}.{0,50}?|\s)(?:стар\p{L}+|предишн\p{L}+|предн\p{L}+|как(?:то|вато|вто)\s+(?:си\s+)?беше|назад|отпреди)(?:\P{L}|$)|(?:^|\P{L})(?:отмени|махни|върни)\s+(?:последн\p{L}+|новат\p{L}*)\s+(?:промян|версия|поправк)|\b(?:undo|revert|roll\s*back)\b`)
	// moreThanBack: "върни старата версия, но с отстъпките" is a change.
	moreThanBack = regexp.MustCompile(`(?i)(?:^|\P{L})(?:но|ама|само\s+че|обаче|добави|вместо)(?:\P{L}|$)`)
	// aCommand is a call of the program with its first word, when that is no quoted text.
	aCommand = regexp.MustCompile(`main\.py[ \t]+([\p{L}\d_-]+)`)
)

// ownPrograms answers from the folder alone, without the model: which programs there are, and the version
// before the last change. order is the one that waits for a yes, nil for none.
func (a *Answers) ownPrograms(ctx context.Context, in Input, order *program.Order) string {
	maker, ok := a.Runner.(programChanger)
	message := strings.TrimSpace(in.Message)
	list, back := listPrograms.MatchString(message) && myPrograms.MatchString(message), bringsBack(message)
	if !ok || !list && !back {
		return ""
	}
	folders, last, writing := a.programsOf(ctx, maker, in)
	if back && (len(folders) == 0 || !aboutReady(message, folders, last)) {
		return "" // an old version of something else
	}
	if order != nil {
		// A "да" after this answer is no yes to the proposal.
		order.Others++
		if err := a.keepProgramOrder(ctx, in.UserID, in.SessionID, order); err != nil {
			slog.WarnContext(ctx, "the order of a program was not kept", "err", err)
		}
	}
	if list {
		return a.programList(ctx, maker, in.UserID, folders)
	}
	return a.programBack(ctx, maker, in.UserID, message, folders, last, writing)
}

func bringsBack(message string) bool {
	return utf8.RuneCountInString(message) <= maxBackRunes && backWords.MatchString(message) && !moreThanBack.MatchString(message)
}

// programList is the answer to "какви програми имам?".
func (a *Answers) programList(ctx context.Context, maker programChanger, userID uuid.UUID, folders []string) string {
	if len(folders) == 0 {
		return "Още нямаш програми от мен. Кажи „Направи ми програма, която …“ и ще ти покажа какво ще прави, преди да я напиша."
	}
	known, err := maker.ReadyPrograms(ctx, userID, folders)
	if err != nil {
		slog.WarnContext(ctx, "the orders of the programs were not read; their names are listed", "err", err)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Програмите ти са в %s:\n", maker.ProgramsPath(userID))
	for _, f := range folders {
		b.WriteString("\n• " + f)
		what := known[f].Order.What
		if what == "" {
			if code, err := maker.ProgramCode(userID, f); err == nil {
				what = taskrun.WhatItIs(code, "")
			}
		}
		if what = strings.TrimRight(what, "."); what != "" {
			b.WriteString(": " + what)
		}
	}
	b.WriteString("\n\nВсяка се пуска с двоен клик на файла „Пусни“ в папката ѝ. Питай ме как се ползва някоя, или кажи какво да сменя в нея.")
	return b.String()
}

// programBack puts back the version before the last change, at once: the files of now are put aside too, so
// nothing is lost.
func (a *Answers) programBack(ctx context.Context, maker programChanger, userID uuid.UUID, message string, folders []string, last string, writing *program.Order) string {
	folder := pathFolder(message, folders)
	if folder == "" {
		folder = namedProgram(message, folders)
	}
	if folder == "" {
		folder = last
	}
	if folder == "" && len(folders) == 1 {
		folder = folders[0]
	}
	if folder == "" {
		return fmt.Sprintf("Коя програма да върна: %s? Напиши например „върни старата версия на %s“.", "„"+strings.Join(folders[:min(len(folders), maxProgramNames)], "“, „")+"“", folders[0])
	}
	if writing != nil && writing.Name == folder {
		return stillWriting(folder)
	}
	path, version, aside, err := maker.RestoreProgram(ctx, userID, folder)
	switch {
	case errors.Is(err, userfiles.ErrNoOldVersion):
		return fmt.Sprintf("„%s“ няма по-стара версия: не съм я сменяла, или вече е върната най-старата.", folder)
	case err != nil:
		slog.ErrorContext(ctx, "an old version of a program was not put back", "err", err)
		return fmt.Sprintf("Не успях да върна старата версия на „%s“; програмата си е каквато беше. Ако е пусната, затвори я и ми кажи пак.", folder)
	}
	text := fmt.Sprintf("Върнах „%s“ каквато беше преди промяната на %s.\n\nПапката: %s", folder, versionTime(version), path)
	if aside != "" {
		text += fmt.Sprintf("\nФайловете, които бяха там досега, са в подпапката ѝ „%s“.", aside)
	}
	return text + "\n\nДанните ти не съм пипала. Ако новата версия вече е записала в тях нещо, което старата не познава, старата може да не го покаже."
}

// aTime is the time in the name of a version.
var aTime = regexp.MustCompile(`(\d{4})-(\d{2})-(\d{2}) (\d{2})\.(\d{2})`)

func versionTime(version string) string {
	if m := aTime.FindStringSubmatch(version); m != nil {
		return fmt.Sprintf("%s.%s в %s:%s", m[3], m[2], m[4], m[5])
	}
	return version
}

const programHelpPrompt = `You answer a question of a person, who is not a programmer, about a small program on their computer. All you know of it is its README and its code below. Answer with the JSON only, in Bulgarian, informally ("ти").
- answer: 1 to 4 short plain sentences that answer exactly what they ask. No code and no names of functions. You have not seen what they keep in the program: when they ask about that, say where in the program they will see it. When the program cannot do something, say so and that you can add it, if they tell you.
- commands: the exact commands to type for it, each one whole, as the code reads them, with an example in place of every value: python main.py …; empty when none is needed. Never write a command or an option that is not in the README or the code.
The program is started with a double click on the file "Пусни" in its folder; the commands are typed in the window that opens. A page on 127.0.0.1 or localhost opens on this computer alone, not on a phone.`

var programHelpSchema = json.RawMessage(`{"type": "object", "properties": {"answer": {"type": "string", "maxLength": 700}, "commands": {"type": "array", "maxItems": 5, "items": {"type": "string", "maxLength": 200}}}, "required": ["answer", "commands"], "additionalProperties": false}`)

// programHelp answers a question about a program from its README and its code; "" when they cannot be read.
func (a *Answers) programHelp(ctx context.Context, maker programChanger, userID uuid.UUID, folder, message string) string {
	files, err := maker.ProgramCode(userID, folder)
	if err != nil {
		slog.WarnContext(ctx, "a program was not read for a question about it; the model answers", "err", err)
		return ""
	}
	readme := strings.TrimSpace(program.Text(files, program.ReadmeFile))
	text := "README:\n" + readme + "\n\n"
	for _, f := range files {
		if f.Name != program.ReadmeFile && f.Name != program.CheckFile {
			text += "=== " + f.Name + " ===\n" + f.Text + "\n"
		}
	}
	text = textutil.Fit(text, maxHelpText)
	var f struct {
		Answer   string
		Commands []string
	}
	err = a.askJSON(ctx, programHelpPrompt, fmt.Sprintf("PROGRAM %q\n%s\n\nQUESTION:\n%s", folder, text, cleanWords(message)), programHelpSchema, 900, &f)
	if err == nil && strings.TrimSpace(f.Answer) != "" && knownCommands(f.Answer, text) {
		commands := slices.DeleteFunc(f.Commands, func(c string) bool {
			return !strings.HasPrefix(oneLine(c), "python "+program.MainFile) || !knownCommands(c, text)
		})
		answer := strings.TrimSpace(f.Answer)
		if len(commands) > 0 {
			answer += "\n\n```\n" + strings.Join(commands, "\n") + "\n```"
		}
		return answer
	}
	if err != nil {
		slog.WarnContext(ctx, "a question about a program was not answered; its README is shown", "err", err)
	}
	if readme == "" {
		return ""
	}
	return fmt.Sprintf("Ето какво пише в обяснението на „%s“:\n\n%s", folder, textutil.Fit(readme, 1500))
}

// knownCommands tells whether every command named in a text is one of the program: its first word is in the
// README or in the code.
func knownCommands(text, code string) bool {
	return !slices.ContainsFunc(aCommand.FindAllStringSubmatch(text, -1), func(m []string) bool {
		return !strings.Contains(code, m[1])
	})
}
