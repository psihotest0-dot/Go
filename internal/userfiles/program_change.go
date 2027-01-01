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

const (
	// OldVersionsDir holds, in the folder of a program, the files its changes have replaced: a folder for each
	// change, named by its time.
	OldVersionsDir = "стари версии"
	// addedFile lists, in the folder of a change, the files that were new with it. A file of a program cannot
	// have this name (program.GoodName).
	addedFile = "нови файлове.txt"
	// versionBack is at the end of the name of a version that was put back, versionLeft of the files that were
	// there until then: neither is put back again.
	versionBack, versionLeft = " (върната)", " (отменена)"
)

var (
	// ErrProgramTooBig: the folder of the program holds more code than can be changed.
	ErrProgramTooBig = errors.New("the program is too big to be changed")
	// ErrNoOldVersion: the program was not changed, or all its old versions were put back.
	ErrNoOldVersion = errors.New("the program has no older version")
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
	return readCode(root, data)
}

// readCode is ReadProgram in the open folder of the program.
func readCode(root *os.Root, data []program.File) ([]program.File, error) {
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
	var added []string
	old := map[string][]byte{}
	for _, f := range files {
		began := slices.ContainsFunc(was, func(w program.File) bool { return strings.EqualFold(w.Name, f.Name) })
		raw, err := readBounded(root, f.Name, program.MaxFileBytes)
		switch {
		case errors.Is(err, ErrNotFound):
			fresh, added = append(fresh, f), append(added, f.Name)
		case err != nil && began:
			return "", "", nil, err
		case err != nil, !began && !program.SameText(string(raw), f.Text):
			left = append(left, f.Name)
		case !program.SameText(string(raw), f.Text):
			fresh, old[f.Name] = append(fresh, f), raw
		}
	}
	if len(fresh) > 0 {
		if version, err = putAside(root, old, added, ""); err != nil {
			return "", "", nil, err
		}
	}
	if err := replaceAll(root, fresh, old); err != nil {
		return "", "", nil, err
	}
	writeStarter(root, folder, files)
	return path, version, left, nil
}

// writeStarter writes the file that starts the program, unless the person has put another in its place. The
// program works without it, so a failure is only logged.
func writeStarter(root *os.Root, folder string, files []program.File) {
	was, err := readBounded(root, program.StartFile, program.MaxFileBytes)
	if err != nil && !errors.Is(err, ErrNotFound) || err == nil && !program.OurStart(string(was)) {
		return
	}
	if err := writeStart(root, ".", program.Starter(ProgramFolder(folder), files)); err != nil {
		slog.Warn("the starter of a program was not written", "error", err)
	}
}

// ProgramCrash is the last error the program in folder stopped with on this computer, nil for none and for one
// from before its code was changed.
func (s *Store) ProgramCrash(userID uuid.UUID, folder string) (*program.Crash, error) {
	root, err := s.programRoot(userID, folder)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	kept, err := root.Stat(program.ErrorFile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("userfiles: failed to look at the last error of a program: %w", err)
	}
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, fmt.Errorf("userfiles: failed to read the folder of a program: %w", err)
	}
	for _, e := range entries {
		// Only .py: the others the program may write itself.
		if !strings.HasSuffix(strings.ToLower(e.Name()), ".py") {
			continue
		}
		if info, err := e.Info(); err == nil && info.ModTime().After(kept.ModTime()) {
			return nil, nil
		}
	}
	raw, err := readBounded(root, program.ErrorFile, program.MaxFileBytes)
	if err != nil {
		return nil, err
	}
	return program.ReadCrash(string(raw)), nil
}

// putAside keeps the old files in a new folder of OldVersionsDir, named by the time and mark, and returns its
// name. added are the names of the files that were not there before.
func putAside(root *os.Root, old map[string][]byte, added []string, mark string) (string, error) {
	if err := root.Mkdir(OldVersionsDir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", fmt.Errorf("userfiles: failed to make the folder of the old versions: %w", err)
	}
	at := time.Now().Format("2006-01-02 15.04.05")
	for n := 1; n <= MaxPrograms; n++ {
		name := at
		if n > 1 {
			name = fmt.Sprintf("%s (%d)", at, n)
		}
		if slices.ContainsFunc([]string{"", versionBack, versionLeft}, func(m string) bool {
			_, err := root.Lstat(filepath.Join(OldVersionsDir, name+m))
			return err == nil
		}) {
			continue // the name of a version stays its own, however it is marked
		}
		version := filepath.Join(OldVersionsDir, name+mark)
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
		if len(added) > 0 {
			if err := root.WriteFile(filepath.Join(version, addedFile), []byte(strings.Join(added, "\r\n")+"\r\n"), 0o600); err != nil {
				return "", fmt.Errorf("userfiles: failed to list the new files: %w", err)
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
		err := rename(root, temps[i], f.Name)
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

// versions are the folders of OldVersionsDir, the newest first; back are the names of those put back.
func versions(root *os.Root) (left, back []string, err error) {
	entries, err := fs.ReadDir(root.FS(), OldVersionsDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("userfiles: failed to read the old versions: %w", err)
	}
	for _, e := range slices.Backward(entries) { // ReadDir sorts them, and the names are times
		name, wasBack := strings.CutSuffix(e.Name(), versionBack)
		switch {
		case !e.IsDir() || strings.HasSuffix(name, versionLeft):
		case wasBack:
			back = append(back, name)
		default:
			left = append(left, name)
		}
	}
	return left, back, nil
}

// UndoneVersions are the versions of ChangeProgram that were put back: the changes that made them are no more
// in the program.
func (s *Store) UndoneVersions(userID uuid.UUID, folder string) ([]string, error) {
	root, err := s.programRoot(userID, folder)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	_, back, err := versions(root)
	for i := range back {
		back[i] = filepath.Join(OldVersionsDir, back[i])
	}
	return back, err
}

// RestoreProgram puts back the files the last change of the program has replaced, and takes out the code that
// was new with it. version is the folder they came from; what was there until now is put aside too, in the
// folder aside. A second call goes one change further back. The data of the person are not touched.
func (s *Store) RestoreProgram(userID uuid.UUID, folder string) (path, version, aside string, err error) {
	unlock := s.lock(userID)
	defer unlock()
	root, err := s.programRoot(userID, folder)
	if err != nil {
		return "", "", "", err
	}
	defer root.Close()
	sweep(root)
	left, _, err := versions(root)
	if err != nil {
		return "", "", "", err
	}
	if len(left) == 0 {
		return "", "", "", ErrNoOldVersion
	}
	version = filepath.Join(OldVersionsDir, left[0])
	files, added, err := readVersion(root, version)
	if err != nil {
		return "", "", "", err
	}

	now := map[string][]byte{}
	keep := func(name string) error {
		raw, err := readBounded(root, name, program.MaxFileBytes)
		if err == nil {
			now[name] = raw
		} else if !errors.Is(err, ErrNotFound) {
			return err
		}
		return nil
	}
	for _, f := range files {
		if err := keep(f.Name); err != nil {
			return "", "", "", err
		}
	}
	var out []string
	for _, name := range added {
		if !program.HoldsCode(name) {
			continue // the person may have written in it
		}
		if err := keep(name); err != nil {
			return "", "", "", err
		}
		if now[name] != nil {
			out = append(out, name)
		}
	}
	if len(now) > 0 {
		if aside, err = putAside(root, now, nil, versionLeft); err != nil {
			return "", "", "", err
		}
	}
	if err := replaceAll(root, files, now); err != nil {
		return "", "", "", err
	}
	for _, name := range out {
		if err := root.Remove(name); err != nil {
			slog.Warn("a new file of a change that was undone stays", "error", err)
		}
	}
	if err := rename(root, version, version+versionBack); err != nil {
		return "", "", "", fmt.Errorf("userfiles: failed to mark the version that was put back: %w", err)
	}
	if code, err := readCode(root, nil); err == nil {
		writeStarter(root, folder, code)
	}
	return filepath.Join(s.base.Name(), userID.String(), ProgramsDir, folder), version, aside, nil
}

// readVersion reads the files of an old version as they are, and the names of those that were new after it.
func readVersion(root *os.Root, version string) (files []program.File, added []string, err error) {
	entries, err := fs.ReadDir(root.FS(), filepath.ToSlash(version))
	if err != nil {
		return nil, nil, fmt.Errorf("userfiles: failed to read an old version: %w", err)
	}
	for _, e := range entries {
		if !e.Type().IsRegular() || e.Name() != addedFile && !program.GoodName(e.Name()) {
			continue
		}
		raw, err := readBounded(root, filepath.Join(version, e.Name()), program.MaxFileBytes)
		if err != nil {
			return nil, nil, err
		}
		if e.Name() != addedFile {
			files = append(files, program.File{Name: e.Name(), Text: string(raw)})
			continue
		}
		for _, name := range strings.Fields(string(raw)) {
			if program.GoodName(name) {
				added = append(added, name)
			}
		}
	}
	return files, added, nil
}

// ProgramsPath is the folder of the programs of the person on this computer.
func (s *Store) ProgramsPath(userID uuid.UUID) string {
	return filepath.Join(s.base.Name(), userID.String(), ProgramsDir)
}
