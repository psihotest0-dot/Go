// Package codeproject holds a whole project of code the person attached to a conversation, so that Lili can be
// asked about it: "къде се решава …?", "какво става, ако …?" (the owner, 2026-12-27).
//
// The model never gets the project whole. The code gives it a skeleton (skeleton.go): every file, which files it
// uses and is used by, and its functions with the line each begins on. The model names the places it wants to see
// and the words to search for (Want), the code shows them with the numbers of their lines (excerpt.go), and the
// model answers from that. The talk itself is in agent/codeanswers/code_project.go.
//
// The app reads the folder and finds the functions, because the exact reader of Python is in Python; nothing here
// knows the language.
//
// Measured on 2026-12-27 over the Flet client, 60 files (go-monolith-backups\measurements\code_project_2026-12-27):
// 26 of 30 answers of the paid model right, both questions about things that are not there known, about 0.1 cent
// and 4 s a question; the local model 11 of 20, so it does not answer these.
package codeproject

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	MaxFiles     = 400
	MaxFileBytes = 512 << 10
	MaxBytes     = 4 << 20
	// MaxSkeletonRunes bounds what goes out with every question: about five times the Flet client.
	MaxSkeletonRunes = 160_000

	maxNameRunes   = 120
	maxFolderRunes = 1024
	maxPathRunes   = 300
	maxParts       = 20_000

	// StaleAfter is how long a project lives without being read or asked about.
	StaleAfter = 30 * 24 * time.Hour
)

// The reasons a project is refused; each is a mistake of the caller.
var (
	ErrBadSession  = errors.New("the session id is not valid")
	ErrBadName     = fmt.Errorf("name must be 1 to %d characters, folder 1 to %d", maxNameRunes, maxFolderRunes)
	ErrNoFiles     = errors.New("the project has no files")
	ErrBadFile     = errors.New("a file of the project is not valid")
	ErrTooLarge    = fmt.Errorf("the project is too large (the limit is %d files, %d MB of code)", MaxFiles, MaxBytes>>20)
	ErrTooManyDefs = errors.New("the project is too large: the list of its functions would not fit into a question")
	ErrNotFound    = errors.New("no project is attached to this conversation")
)

// Part is a class, a method or a function of a file, or a name given a value outside every function, with its first
// and last line.
type Part struct {
	Name  string `json:"name"`
	First int    `json:"first"`
	Last  int    `json:"last"`
	Class bool   `json:"class,omitempty"`
}

// File is a file of the project. Its path is inside the folder of the project, with "/".
type File struct {
	Path string `json:"path"`
	Text string `json:"text"`
	// Parts are the functions and classes, "Class.method" for a method, in the order of the file.
	Parts []Part `json:"parts,omitempty"`
	// Values are the names given a value outside every function.
	Values []Part `json:"values,omitempty"`
	// Uses are the files of the project it imports.
	Uses []string `json:"uses,omitempty"`
}

// Project is a project as the app read it.
type Project struct {
	Name    string `json:"name"`
	Folder  string `json:"folder"`
	Digest  string `json:"digest"`
	Files   []File `json:"files"`
	LeftOut int    `json:"left_out"`

	// Allowed: the person said yes to sending parts of its code to the paid model.
	Allowed bool      `json:"-"`
	ReadAt  time.Time `json:"-"`
}

// clean checks a project that came from the app and puts it in the shape the rest expects: sorted files, LF line
// breaks, lines that exist.
func (p *Project) clean() error {
	p.Name, p.Folder = strings.TrimSpace(p.Name), strings.TrimSpace(p.Folder)
	if n := utf8.RuneCountInString(p.Name); n == 0 || n > maxNameRunes || strings.ContainsFunc(p.Name, unicode.IsControl) {
		return ErrBadName
	}
	if n := utf8.RuneCountInString(p.Folder); n == 0 || n > maxFolderRunes || strings.ContainsFunc(p.Folder, unicode.IsControl) {
		return ErrBadName
	}
	if len(p.Files) == 0 {
		return ErrNoFiles
	}
	if len(p.Files) > MaxFiles {
		return ErrTooLarge
	}
	p.LeftOut = max(0, p.LeftOut)
	slices.SortFunc(p.Files, func(a, b File) int { return strings.Compare(a.Path, b.Path) })
	paths := make(map[string]bool, len(p.Files))
	for _, f := range p.Files {
		if !validPath(f.Path) || paths[f.Path] {
			return fmt.Errorf("%w: its path", ErrBadFile)
		}
		paths[f.Path] = true
	}
	size, parts := 0, 0
	for i := range p.Files {
		f := &p.Files[i]
		f.Text = strings.ReplaceAll(strings.TrimPrefix(f.Text, "\ufeff"), "\r\n", "\n")
		if strings.IndexByte(f.Text, 0) >= 0 || !utf8.ValidString(f.Text) {
			return fmt.Errorf("%w: it is not text", ErrBadFile)
		}
		if size += len(f.Text); len(f.Text) > MaxFileBytes || size > MaxBytes {
			return ErrTooLarge
		}
		if parts += len(f.Parts) + len(f.Values); parts > maxParts {
			return ErrTooManyDefs
		}
		last := strings.Count(f.Text, "\n") + 1
		for _, x := range slices.Concat(f.Parts, f.Values) {
			if x.Name == "" || x.First < 1 || x.Last < x.First || x.Last > last {
				return fmt.Errorf("%w: the lines of a function", ErrBadFile)
			}
		}
		f.Uses = slices.DeleteFunc(f.Uses, func(u string) bool { return !paths[u] || u == f.Path })
	}
	if utf8.RuneCountInString(p.Skeleton()) > MaxSkeletonRunes {
		return ErrTooManyDefs
	}
	return nil
}

func validPath(p string) bool {
	return p != "" && utf8.RuneCountInString(p) <= maxPathRunes && !strings.ContainsFunc(p, unicode.IsControl) &&
		!strings.Contains(p, `\`) && !strings.HasPrefix(p, "/") && path.Clean(p) == p && !strings.HasPrefix(p, "../") && p != ".."
}

// Lines and Bytes are the size of the project.
func (p *Project) Lines() (n int) {
	for _, f := range p.Files {
		n += strings.Count(f.Text, "\n")
	}
	return n
}

func (p *Project) Bytes() (n int) {
	for _, f := range p.Files {
		n += len(f.Text)
	}
	return n
}

// file is the file of a path, also when only the end of the path is given and one file has it.
func (p *Project) file(name string) *File {
	name = strings.TrimPrefix(strings.TrimSpace(strings.ReplaceAll(name, `\`, "/")), "./")
	if name == "" {
		return nil
	}
	var found *File
	for i := range p.Files {
		switch f := &p.Files[i]; {
		case f.Path == name:
			return f
		case strings.HasSuffix(f.Path, "/"+name):
			if found != nil {
				return nil
			}
			found = f
		}
	}
	return found
}
