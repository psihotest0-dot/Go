package userfiles

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"go-monolith/internal/program"
)

// A program that is ready is changed in its own folder (P194, the second stage, 2026-12-25): what the person
// has written in it is there. So of the folder only the code is read, a file the change did not begin from is
// never written over, and what is replaced is put aside first.

// OldVersionsDir holds, in the folder of a program, the files its changes have replaced: a folder for each change.
const OldVersionsDir = "стари версии"

var (
	// ErrProgramTooBig: the folder of the program holds more code than can be changed.
	ErrProgramTooBig = errors.New("the program is too big to be changed")
	// ErrNoMainFile: the folder holds no program that can be started.
	ErrNoMainFile = errors.New("the program has no main file")
)

// ProgramFolders are the names of the folders of the programs, the last used first.
func (s *Store) ProgramFolders(userID uuid.UUID) ([]string, error) {
	root, err := s.existingRoot(userID)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), ProgramsDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("userfiles: failed to read the folder of the programs: %w", err)
	}
	used := map[string]time.Time{}
	var names []string
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), tempPrefix) {
			continue
		}
		if info, err := e.Info(); err == nil {
			names, used[e.Name()] = append(names, e.Name()), info.ModTime()
		}
	}
	slices.SortStableFunc(names, func(a, b string) int { return used[b].Compare(used[a]) })
	return names, nil
}

// programRoot opens the folder of a program that is there.
func (s *Store) programRoot(userID uuid.UUID, folder string) (*os.Root, error) {
	if folder == "" || folder == "." || folder == ".." || strings.ContainsAny(folder, `/\:`) {
		return nil, ErrNotFound
	}
	user, err := s.existingRoot(userID)
	if err != nil {
		return nil, err
	}
	defer user.Close()
	root, err := user.OpenRoot(filepath.Join(ProgramsDir, folder))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("userfiles: failed to open the folder of a program: %w", err)
	}
	return root, nil
}

// ReadProgram reads the code of a program and its README. A file that holds no code is read only when it is
// one of data, word for word: such a file was written with the program and the person has put nothing in it.
func (s *Store) ReadProgram(userID uuid.UUID, folder string, data []program.File) ([]program.File, error) {
	root, err := s.programRoot(userID, folder)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, fmt.Errorf("userfiles: failed to read the folder of a program: %w", err)
	}
	var files []program.File
	for _, e := range entries {
		name := e.Name()
		if !e.Type().IsRegular() || !program.GoodName(name) {
			continue
		}
		written := program.Text(data, name)
		if !program.HoldsCode(name) && written == "" {
			continue
		}
		info, err := e.Info()
		if err != nil {
			return nil, fmt.Errorf("userfiles: failed to read %s: %w", name, err)
		}
		if info.Size() > program.MaxFileBytes {
			if program.HoldsCode(name) {
				return nil, ErrProgramTooBig
			}
			continue
		}
		raw, err := readBounded(root, name, program.MaxFileBytes)
		if err != nil {
			return nil, err
		}
		text := strings.ReplaceAll(strings.TrimPrefix(string(raw), "\ufeff"), "\r\n", "\n")
		if !program.HoldsCode(name) && !program.SameText(text, written) {
			continue
		}
		if !utf8.ValidString(text) || strings.TrimSpace(text) == "" {
			continue // an empty __init__.py says nothing; what is not text is not shown
		}
		files = append(files, program.File{Name: name, Text: text})
	}
	if len(files) > program.MaxFiles {
		return nil, ErrProgramTooBig
	}
	if program.Text(files, program.MainFile) == "" {
		return nil, ErrNoMainFile
	}
	return files, nil
}

// ChangeProgram puts the files of a changed program in its folder and returns the path of it. was are the
// files the change began from. What is replaced is first put aside in a folder of OldVersionsDir (version, ""
// when nothing was replaced). A file that is not among was and is there with another text is the person's
// and stays as it is (left). Files that are the same already are not written: doing it twice changes nothing.
func (s *Store) ChangeProgram(userID uuid.UUID, folder string, was, files []program.File) (path, version string, left []string, err error) {
	if err := canBeKept(files); err != nil {
		return "", "", nil, err
	}
	unlock := s.lock(userID)
	defer unlock()
	root, err := s.programRoot(userID, folder)
	if err != nil {
		return "", "", nil, err
	}
	defer root.Close()
	sweep(root)
	path = filepath.Join(s.base.Name(), userID.String(), ProgramsDir, folder)

	var fresh []program.File
	old := map[string][]byte{}
	for _, f := range files {
		began := slices.ContainsFunc(was, func(w program.File) bool { return strings.EqualFold(w.Name, f.Name) })
		raw, err := readBounded(root, f.Name, program.MaxFileBytes)
		switch {
		case errors.Is(err, ErrNotFound):
			fresh = append(fresh, f)
		case err != nil && began:
			return "", "", nil, err
		case err != nil, !began && !program.SameText(string(raw), f.Text):
			left = append(left, f.Name)
		case !program.SameText(string(raw), f.Text):
			fresh, old[f.Name] = append(fresh, f), raw
		}
	}
	if len(old) > 0 {
		if version, err = putAside(root, old); err != nil {
			return "", "", nil, err
		}
	}
	if err := replaceAll(root, fresh, old); err != nil {
		return "", "", nil, err
	}
	return path, version, left, nil
}

// putAside keeps the old files in a new folder of OldVersionsDir, named by the time, and returns its name.
func putAside(root *os.Root, old map[string][]byte) (string, error) {
	if err := root.Mkdir(OldVersionsDir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", fmt.Errorf("userfiles: failed to make the folder of the old versions: %w", err)
	}
	at := time.Now().Format("2006-01-02 15.04.05")
	for n := 1; n <= MaxPrograms; n++ {
		name := at
		if n > 1 {
			name = fmt.Sprintf("%s (%d)", at, n)
		}
		version := filepath.Join(OldVersionsDir, name)
		err := root.Mkdir(version, 0o700)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("userfiles: failed to make a folder for the old version: %w", err)
		}
		for file, raw := range old {
			if err := root.WriteFile(filepath.Join(version, file), raw, 0o600); err != nil {
				return "", fmt.Errorf("userfiles: failed to put %s aside: %w", file, err)
			}
		}
		return version, nil
	}
	return "", errors.New("userfiles: no name for the old version")
}

// replaceAll puts the files in the folder. They are all written under other names first and renamed after
// that; when one cannot be renamed, those before it go back, so the program is never half of each version.
func replaceAll(root *os.Root, files []program.File, old map[string][]byte) error {
	temps := make([]string, 0, len(files))
	defer func() {
		for _, tmp := range temps {
			_ = root.Remove(tmp) // gone already when it was renamed
		}
	}()
	for _, f := range files {
		tmp, err := writeTemp(root, f.Text)
		if err != nil {
			return err
		}
		temps = append(temps, tmp)
	}
	for i, f := range files {
		err := root.Rename(temps[i], f.Name)
		if err == nil {
			continue
		}
		for _, done := range files[:i] {
			raw, there := old[done.Name]
			if !there {
				_ = root.Remove(done.Name)
			} else if back := root.WriteFile(done.Name, raw, 0o600); back != nil {
				slog.Error("a file of a program could not be put back; it is in the folder of the old versions", "error", back)
			}
		}
		return fmt.Errorf("userfiles: failed to replace %s: %w", f.Name, err)
	}
	return nil
}
