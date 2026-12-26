package program

import (
	"regexp"
	"slices"
	"strings"
)

// Change is what the person wants different in a program that is ready (P194, the second stage, 2026-12-25).
type Change struct {
	// Folder is the name of the folder of the program.
	Folder string `json:"folder"`
	// Fault: something in the program goes wrong; otherwise something is to be added, changed or taken out.
	Fault bool `json:"fault,omitempty"`
	// Wants are the things to be done, or what goes wrong, one by one.
	Wants []string `json:"wants,omitempty"`
	// Shown are the examples of the change the person was shown and said yes to.
	Shown []Example `json:"shown,omitempty"`
	// Said are the person's own words about it, the oldest first, without the folders of their computer.
	Said []string `json:"said,omitempty"`
	// Crash is the error the program stopped with on the person's computer, nil when none was kept (crash.go).
	Crash *Crash `json:"crash,omitempty"`
	// Data are the files of the program that hold no code, as they were written. One of them is read again only
	// while it is still the same: after that it holds what the person has put in it.
	Data []File `json:"data,omitempty"`
	// NoData: the person keeps nothing in the folder yet, so there is nothing to copy and to promise about.
	NoData bool `json:"noData,omitempty"`
	// Was are the files as they were in the folder before the change.
	Was []File `json:"was,omitempty"`
	// Why is the reason of the fault in the words of the model that mended it.
	Why string `json:"why,omitempty"`
}

// Tried is how a changed program stands against the old one.
type Tried struct {
	// Proof is how many checks do not pass with the old program: they are the ones that see the change.
	Proof int `json:"proof"`
	// Old is how the old checks ended with the new program, nil when there were none.
	Old *Checks `json:"old,omitempty"`
	// Broke are the old checks that passed with the old program and do not with the new one.
	Broke []string `json:"broke,omitempty"`
	// Asked: the model was already told of what is above, and Good are the files it had made before that.
	Asked bool   `json:"asked,omitempty"`
	Good  []File `json:"good,omitempty"`
	// Data is how it went over a copy of the data of the person, nil before that (trial.go), DataCopied how many
	// of their files stand copied in Version.
	Data       *Data `json:"data,omitempty"`
	DataCopied int   `json:"dataCopied,omitempty"`
	// Version is the folder the files of the old program were put aside in, Left the files that were not
	// written because the person's own are there.
	Version string   `json:"version,omitempty"`
	Left    []string `json:"left,omitempty"`
}

// codeFile is a file that holds code: what is read again from the folder of a program. The others may hold
// what the person has written in the program, and stay on the computer.
var codeFile = regexp.MustCompile(`(?i)\.(?:py|html|css|js|sql)$`)

// HoldsCode tells whether a file of a program is code or its README, and not data.
func HoldsCode(name string) bool {
	return codeFile.MatchString(name) || strings.EqualFold(name, ReadmeFile)
}

// SameText tells whether two texts are the same but for the ends of their lines.
func SameText(a, b string) bool { return plainLines(a) == plainLines(b) }

func plainLines(s string) string {
	return strings.TrimRight(strings.ReplaceAll(strings.TrimPrefix(s, "\ufeff"), "\r\n", "\n"), "\n")
}

// Changed is the order of a program that is ready, with a new change to it: the last one is by now a part of
// what the program does.
func (o Order) Changed(change *Change) *Order {
	if last := o.Change; last != nil {
		o.Said = append(slices.Clone(o.Said), last.Said...)
		if !last.Fault {
			o.Wants = append(slices.Clone(o.Wants), last.Wants...)
		}
	}
	o.Change, o.Others = change, 0
	return &o
}

var (
	// homeFolder is the folder of a person on Windows, on Linux and on a Mac: their name is in it.
	homeFolder = regexp.MustCompile(`(?i)(?:[a-z]:[\\/]+users|/home|/users)[\\/]+[^\\/\s"'<>|:*?]+(?:[^\\/\r\n"'<>|:*?]*([\\/]))?`)
	// folders are the folders before a name: all of a path but its last part.
	folders = regexp.MustCompile(`(?i)(?:\b[a-z]:|…)(?:\\+(?:[^\\/\r\n"'<>|:*?]+\\+)*|/(?:[^\\/\s"'<>|:*?]+/)*)`)
)

// WithoutFolders is a text without the folders of the paths in it: of "C:\Users\<name>\…\main.py" the file is
// left. The words of the person go to the paid model, the name of their computer's user does not.
func WithoutFolders(text string) string {
	return folders.ReplaceAllString(homeFolder.ReplaceAllString(text, "…$1"), "")
}
