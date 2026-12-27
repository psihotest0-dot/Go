package program

import (
	_ "embed" // what runs the two versions
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// A program that was changed is tried over a copy of what the person keeps in it, before it takes the place of
// the old one (2026-12-25): its own checks know only the data they make. The two versions are started the same
// way in the closed place, each over a copy of its own. Of the data nothing comes out of there, only how many of
// the values the old version shows the new one does not, and the kind and the place of an error: that is what the
// paid model may be told, and what is kept and written in a report.

const (
	trialFile = "lili_data.py"
	trialSpec = "lili_data.json"
	trialMark = "\nLILI-DATA "
	// TrialCommand runs the files of ForTrial.
	TrialCommand = "python -I " + trialFile
	// MaxTrialBytes bounds the copy of the data: two of them have to fit in the closed place.
	MaxTrialBytes = 8 << 20
	trialSeconds  = 5
	// TrialLimit is the time of a whole trial.
	TrialLimit = 60 * time.Second
)

//go:embed lili_data.py
var trialText string

var servesPage = regexp.MustCompile(`(?m)^\s*(?:import|from)\s+(?:http\.server|socketserver|wsgiref|http\s+import\s+server)\b`)

// ServesPage tells whether the program is a page in the browser.
func ServesPage(files []File) bool {
	return slices.ContainsFunc(files, func(f File) bool {
		return strings.HasSuffix(f.Name, ".py") && f.Name != CheckFile && servesPage.MatchString(f.Text)
	})
}

// Start is one start of a program: what stands after its name, and what is typed in it, a line for each question.
type Start struct {
	Args  string `json:"args,omitempty"`
	Typed string `json:"typed,omitempty"`
}

// Command is the start as the person would type it.
func (s Start) Command() string { return strings.TrimSpace("python " + MainFile + " " + s.Args) }

// Place is a line of the program an error went through.
type Place struct {
	File string `json:"file"`
	Line int    `json:"line"`
	In   string `json:"in"`
	Code string `json:"code"`
}

// Data is how a changed program went over a copy of the data of the person.
type Data struct {
	// Files is how many files were copied, 0 when the person keeps nothing in the folder of the program.
	Files  int     `json:"files,omitempty"`
	Starts []Start `json:"starts,omitempty"`
	// Why it was not tried, in the person's words, "" when it was.
	Why string `json:"why,omitempty"`
	// Asked: the model was already told of what is below.
	Asked bool `json:"asked,omitempty"`
	// Stopped is the start the new version stops at with an error, where the old one did not; Error is the kind of
	// the error and At its places.
	Stopped string  `json:"stopped,omitempty"`
	Error   string  `json:"error,omitempty"`
	At      []Place `json:"at,omitempty"`
	// Mended is a start the old version stopped at and the new one does not, Still one at which both do.
	Mended string `json:"mended,omitempty"`
	Still  string `json:"still,omitempty"`
	// Shown is how many of the values the old version showed, Lost how many of them the new one does not, at the
	// start Where; Gone how many are no more in the files after the new version was started.
	Shown int    `json:"shown,omitempty"`
	Lost  int    `json:"lost,omitempty"`
	Where string `json:"where,omitempty"`
	Gone  int    `json:"gone,omitempty"`
}

// ForTrial are the files of a trial: the program as it was, as it would be after the change, and the copy of the
// data.
func ForTrial(was, files, data []File, starts []Start) ([]File, error) {
	windows := []string{}
	if HasWindow(was) {
		windows = append(windows, "old")
	}
	if HasWindow(files) {
		windows = append(windows, "new")
	}
	spec, err := json.Marshal(struct {
		Starts []trialStart `json:"starts"`
		// Windows are the versions with a window: the change may be that it gets one.
		Windows []string `json:"windows"`
		Seconds int      `json:"seconds"`
	}{trialStarts(starts), windows, trialSeconds})
	if err != nil {
		return nil, fmt.Errorf("program: %w", err)
	}
	out := []File{{Name: trialFile, Text: trialText}, {Name: trialSpec, Text: string(spec)}, {Name: runnerFile, Text: runnerText}}
	add := func(folder string, files []File) {
		for _, f := range files {
			out = append(out, File{Name: folder + "/" + f.Name, Text: f.Text})
		}
	}
	add("old", was)
	add("new", slices.DeleteFunc(slices.Clone(files), func(f File) bool {
		// A file of the person with the name of a new one stays theirs (userfiles.ChangeProgram).
		named := func(o File) bool { return strings.EqualFold(o.Name, f.Name) }
		return slices.ContainsFunc(data, named) && !slices.ContainsFunc(was, named)
	}))
	add("data", data)
	return out, nil
}

// trialStart is one start of the trial: the arguments and what is typed in.
type trialStart struct {
	Args  string `json:"args"`
	Typed string `json:"typed"`
}

func trialStarts(starts []Start) []trialStart {
	out := make([]trialStart, len(starts))
	for i, s := range starts {
		out[i] = trialStart(s)
	}
	return out
}

// How a start ended.
const (
	endedWell = "ok"
	// endedLate: it still worked when its time ended.
	endedLate  = "late"
	endedError = "error"
)

// ended is how a start ended: in which way, with what error and at which places.
type ended struct {
	How   string  `json:"how"`
	Error string  `json:"error"`
	At    []Place `json:"at"`
}

func (e ended) well() bool { return e.How == endedWell || e.How == endedLate }

// Read puts the output of TrialCommand in d, over what a trial before it has left there.
func (d *Data) Read(output string) error {
	at := strings.LastIndex(output, trialMark)
	if at < 0 {
		return errors.New("program: the trial over the data gave no report")
	}
	var report struct {
		Starts []struct {
			Old   ended `json:"old"`
			New   ended `json:"new"`
			Shown int   `json:"shown"`
			Lost  int   `json:"lost"`
		} `json:"starts"`
		Gone int `json:"gone"`
	}
	if err := json.Unmarshal([]byte(output[at+len(trialMark):]), &report); err != nil {
		return fmt.Errorf("program: the report of the trial over the data cannot be read: %w", err)
	}
	*d = Data{Files: d.Files, Starts: d.Starts, Asked: d.Asked, Gone: report.Gone}
	well := false
	for i, s := range report.Starts[:min(len(report.Starts), len(d.Starts))] {
		command := d.Starts[i].Command()
		switch stops := s.New.How == endedError; {
		case s.Old.well() && stops:
			if d.Stopped == "" {
				d.Stopped, d.Error, d.At = command, s.New.Error, s.New.At
			}
		case s.Old.How == endedError && stops:
			if d.Still == "" {
				d.Still = command
				if d.Stopped == "" {
					d.Error, d.At = s.New.Error, s.New.At
				}
			}
		case s.Old.How == endedError && s.New.well():
			d.Mended = command
		case s.Old.well(): // the new one may have refused with words: what it does not show is counted
			well = true
			d.Shown = max(d.Shown, s.Shown)
			if s.Lost > d.Lost {
				d.Lost, d.Where = s.Lost, command
			}
		}
	}
	if !well && d.Stopped == "" && d.Still == "" && d.Mended == "" {
		d.Why = "старата версия не тръгна сама с тях и няма с какво да сравня"
	}
	return nil
}
