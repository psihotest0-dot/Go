package userfiles

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/google/uuid"

	"go-monolith/internal/program"
)

// The programs the person ordered (P194): each in a folder of its own under ProgramsDir, with real files that
// can be started (.py), which the folder of the file tools does not take on purpose (AllowedExtensions). Only
// the runner of the tasks writes here, after a yes of the person; the model has no tool that names a file of
// it, and the lists and the limits of the other files do not count it.
//
// A program that is changed stays in its folder, where the data of the person are (program_change.go).

const (
	// ProgramsDir holds the folders of the programs, in the folder of the user.
	ProgramsDir = "Програми"
	// MaxPrograms bounds them; a program is bounded by package program.
	MaxPrograms     = 100
	maxProgramRunes = 50
)

// ErrTooManyPrograms: there is no room for another program.
var ErrTooManyPrograms = errors.New("too many programs")

// ProgramFolder is the name of the folder of a program called name.
func ProgramFolder(name string) string {
	name = strings.Join(strings.FieldsFunc(name, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_'
	}), " ")
	name = strings.Trim(name, " -_")
	if r := []rune(name); len(r) > maxProgramRunes {
		name = strings.TrimSpace(string(r[:maxProgramRunes]))
	}
	if name == "" || reservedDeviceNames[strings.ToUpper(name)] {
		return "програма"
	}
	return name
}

// SaveProgram keeps the files of a program in a new folder and returns its name and its path on this
// computer. A folder that is there is never written in: the name gets a number.
func (s *Store) SaveProgram(userID uuid.UUID, name string, files []program.File) (folder, path string, err error) {
	if err := canBeKept(files); err != nil {
		return "", "", err
	}
	unlock := s.lock(userID)
	defer unlock()
	user, err := s.userRoot(userID)
	if err != nil {
		return "", "", err
	}
	defer user.Close()
	if err := user.Mkdir(ProgramsDir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", "", fmt.Errorf("userfiles: failed to make the folder of the programs: %w", err)
	}
	root, err := user.OpenRoot(ProgramsDir)
	if err != nil {
		return "", "", fmt.Errorf("userfiles: failed to open the folder of the programs: %w", err)
	}
	defer root.Close()
	there, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return "", "", fmt.Errorf("userfiles: failed to read the folder of the programs: %w", err)
	}
	if len(there) >= MaxPrograms {
		return "", "", ErrTooManyPrograms
	}

	// Written aside first, so that a folder with a name has all the files.
	aside, err := writeProgram(root, files)
	if err != nil {
		if aside != "" {
			_ = root.RemoveAll(aside)
		}
		return "", "", err
	}
	base := ProgramFolder(name)
	if err := writeStart(root, aside, program.Starter(base, files)); err != nil {
		_ = root.RemoveAll(aside)
		return "", "", err
	}
	for n := 1; n <= MaxPrograms; n++ {
		folder = base
		if n > 1 {
			folder = fmt.Sprintf("%s %d", base, n)
		}
		if _, err := root.Lstat(folder); err == nil {
			continue
		}
		if err := rename(root, aside, folder); err != nil {
			_ = root.RemoveAll(aside)
			return "", "", fmt.Errorf("userfiles: failed to name the folder of a program: %w", err)
		}
		return folder, filepath.Join(s.base.Name(), userID.String(), ProgramsDir, folder), nil
	}
	_ = root.RemoveAll(aside)
	return "", "", ErrTooManyPrograms
}

// writeStart writes, in the folder dir of root, the file that starts a program and the one that keeps its errors.
func writeStart(root *os.Root, dir, starter string) error {
	hooks := filepath.Join(dir, program.HooksDir)
	if err := root.Mkdir(hooks, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("userfiles: failed to make the folder for the errors of a program: %w", err)
	}
	if err := root.WriteFile(filepath.Join(hooks, program.HookFile), []byte(program.HookText), 0o600); err != nil {
		return fmt.Errorf("userfiles: failed to write what keeps the errors of a program: %w", err)
	}
	if err := root.WriteFile(filepath.Join(dir, program.StartFile), []byte(starter), 0o600); err != nil {
		return fmt.Errorf("userfiles: failed to write the starter of a program: %w", err)
	}
	return nil
}

// canBeKept tells why the files cannot be the files of a program, nil when they can.
func canBeKept(files []program.File) error {
	if len(files) == 0 || len(files) > program.MaxFiles {
		return fmt.Errorf("userfiles: a program of %d files", len(files))
	}
	for _, f := range files {
		if !program.GoodName(f.Name) || len(f.Text) > program.MaxFileBytes {
			return fmt.Errorf("userfiles: a file of a program cannot be kept: %q, %d bytes", f.Name, len(f.Text))
		}
	}
	return nil
}

// writeProgram writes the files in a new folder with a temporary name, which it returns.
func writeProgram(root *os.Root, files []program.File) (string, error) {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("userfiles: no random name for a temporary folder: %w", err)
	}
	aside := tempPrefix + hex.EncodeToString(raw[:])
	if err := root.Mkdir(aside, 0o700); err != nil {
		return "", fmt.Errorf("userfiles: failed to make a temporary folder: %w", err)
	}
	dir, err := root.OpenRoot(aside)
	if err != nil {
		return aside, fmt.Errorf("userfiles: failed to open a temporary folder: %w", err)
	}
	defer dir.Close()
	for _, f := range files {
		if err := dir.WriteFile(f.Name, []byte(f.Text), 0o600); err != nil {
			return aside, fmt.Errorf("userfiles: failed to write %s: %w", f.Name, err)
		}
	}
	return aside, nil
}
