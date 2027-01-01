// Package paperwork makes and changes documents - PDF, Word, ODT, RTF - with IvodQuiet, the windowless part of the
// person's own program Ивод Офис (P202, 2026-12-31). The program takes one job as JSON and gives one answer; it never
// writes over a file and never touches the one it reads.
//
// Which files are meant is decided elsewhere (agent/codeanswers/papers.go); where they are kept is userfiles.
package paperwork

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	// jobTimeout bounds one job: a long scanned document is read by OCR when it becomes a Word file.
	jobTimeout = 4 * time.Minute
	// afterTimeout is how long the pipes are waited for once the program is gone.
	afterTimeout = 5 * time.Second
)

// Part is a file the pages of a new document come from. Pages are written as "1-3,5"; "last" is the last page, "last 2"
// the last two.
type Part struct {
	File string `json:"file"`
	// Pages are the ones taken, all when empty; Without are left out of them.
	Pages   string `json:"pages,omitempty"`
	Without string `json:"without,omitempty"`
	// Turn is how many quarters to the right the pages Turned (all when empty) are turned.
	Turn   int    `json:"turn,omitempty"`
	Turned string `json:"turned,omitempty"`
}

// Made is what came of a job.
type Made struct {
	// Pages is the number of pages of a new PDF; the other kinds have none before they are opened.
	Pages int   `json:"pages"`
	Bytes int64 `json:"bytes"`
	// Lost names, in Bulgarian, what of the source did not go into the new file.
	Lost []string `json:"lost"`
	// WasSigned: the source had a digital signature, which is not valid for the new file.
	WasSigned bool `json:"was_signed"`
	// Unread is the number of scanned pages with no text that could be read.
	Unread int `json:"unread"`
	// Copied: the files are in the clipboard (Mail, Copy).
	Copied bool `json:"copied"`
}

// Refusal is a job the program could not do, with a reason for the person in Bulgarian.
type Refusal struct{ Why, Message string }

func (r *Refusal) Error() string { return "paperwork: " + r.Why + ": " + r.Message }

// The reasons of a Refusal the callers tell apart.
const (
	WhyExists   = "exists"
	WhyPassword = "password"
)

// job is what the program reads.
type job struct {
	Do       string `json:"do"`
	Parts    []Part `json:"parts"`
	To       string `json:"to,omitempty"`
	MaxBytes int64  `json:"max_bytes,omitempty"`
	Address  string `json:"address,omitempty"`
	Subject  string `json:"subject,omitempty"`
}

// Tool is the program on this computer.
type Tool struct {
	exe string
	// args: only the tests, whose program is the test itself, have some.
	args []string
}

// New finds the program at exe.
func New(exe string) (*Tool, error) {
	info, err := os.Stat(exe)
	if err != nil {
		return nil, fmt.Errorf("paperwork: the program is not there: %w", err)
	}
	if !filepath.IsAbs(exe) || info.IsDir() {
		return nil, fmt.Errorf("paperwork: %q is not the full path of a program", exe)
	}
	return &Tool{exe: exe}, nil
}

// Make makes the new file to from parts, in their order; its kind is that of its name. maxBytes, when not 0, is
// the size the pictures of a PDF are made smaller for.
func (t *Tool) Make(ctx context.Context, parts []Part, to string, maxBytes int64) (Made, error) {
	// A folder of its own: Ивод Офис clears the temporary files of other programs when it starts.
	dir, err := os.MkdirTemp("", "lili-paper-")
	if err != nil {
		return Made{}, fmt.Errorf("paperwork: no temporary folder: %w", err)
	}
	defer os.RemoveAll(dir)
	return t.run(ctx, job{Do: "make", Parts: parts, To: to, MaxBytes: maxBytes}, dir)
}

// Mail opens a new letter in the browser of this computer, with files in the clipboard for it. It is the person who
// sends the letter; address may be empty.
func (t *Tool) Mail(ctx context.Context, files []string, address, subject string) (Made, error) {
	return t.run(ctx, job{Do: "mail", Parts: partsOf(files), Address: address, Subject: subject}, "")
}

// Copy puts files in the clipboard of this computer, as the Explorer does: they can be pasted into a letter, a chat or a
// folder, and have to stay where they are until then.
func (t *Tool) Copy(ctx context.Context, files []string) (Made, error) {
	return t.run(ctx, job{Do: "copy", Parts: partsOf(files)}, "")
}

// partsOf are files as the parts of a job.
func partsOf(files []string) []Part {
	parts := make([]Part, len(files))
	for i, file := range files {
		parts[i].File = file
	}
	return parts
}

// run gives the program one job; temp, when not empty, is its folder for temporary files.
func (t *Tool) run(ctx context.Context, j job, temp string) (Made, error) {
	in, err := json.Marshal(j)
	if err != nil {
		return Made{}, fmt.Errorf("paperwork: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, jobTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, t.exe, t.args...) //nolint:gosec // G204: the program is the one of the settings
	cmd.Stdin = bytes.NewReader(in)
	cmd.Env = environment(os.Environ(), temp)
	cmd.WaitDelay = afterTimeout
	var out, problems bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &problems
	runErr := cmd.Run()
	if ctx.Err() != nil {
		return Made{}, fmt.Errorf("paperwork: the program was stopped: %w", ctx.Err())
	}
	var answer struct {
		Made
		OK      bool   `json:"ok"`
		Why     string `json:"why"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(out.Bytes(), &answer); err != nil {
		return Made{}, fmt.Errorf("paperwork: no answer of the program (%w): %w: %.300s", err, errors.Join(runErr), problems.String())
	}
	if !answer.OK {
		return Made{}, &Refusal{Why: answer.Why, Message: answer.Message}
	}
	return answer.Made, nil
}

// kept are the variables of Windows a program needs. The rest stay here: the browser a letter opens in inherits
// what the program has, and the keys of the server are among its variables.
var kept = []string{
	"SYSTEMROOT", "SYSTEMDRIVE", "WINDIR", "COMSPEC", "PATH", "PATHEXT", "OS", "TMP", "TEMP",
	"USERPROFILE", "USERNAME", "USERDOMAIN", "COMPUTERNAME", "HOMEDRIVE", "HOMEPATH", "APPDATA", "LOCALAPPDATA", "PUBLIC", "ALLUSERSPROFILE",
	"PROGRAMDATA", "PROGRAMFILES", "PROGRAMFILES(X86)", "PROGRAMW6432", "COMMONPROGRAMFILES", "COMMONPROGRAMFILES(X86)", "COMMONPROGRAMW6432",
	"NUMBER_OF_PROCESSORS", "PROCESSOR_ARCHITECTURE", "PROCESSOR_IDENTIFIER", "PROCESSOR_LEVEL", "PROCESSOR_REVISION", "SESSIONNAME", "DOTNET_ROOT",
	"IVOD_QUIET_DRY", // of the trials: a letter is not opened, only its address is given
}

// environment is all without what the program does not need, with its temporary files in temp when it is given.
func environment(all []string, temp string) []string {
	var out []string
	for _, one := range all {
		name, _, _ := strings.Cut(one, "=")
		name = strings.ToUpper(name)
		if !slices.Contains(kept, name) || temp != "" && (name == "TMP" || name == "TEMP") {
			continue
		}
		out = append(out, one)
	}
	if temp != "" {
		out = append(out, "TMP="+temp, "TEMP="+temp)
	}
	return out
}
