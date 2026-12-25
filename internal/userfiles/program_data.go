package userfiles

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"strings"

	"github.com/google/uuid"

	"go-monolith/internal/program"
)

// What the person keeps in the folder of a program (P194, 2026-12-25): it is read only to be copied, for the
// trial of a changed program (program/trial.go) and next to the version a change has replaced.

const (
	// DataCopyDir holds, in the folder of a version, the data as they were when the version was replaced.
	DataCopyDir = "данни"
	// maxDataFiles and maxDataDepth bound them with program.MaxTrialBytes: more is no data of a small program.
	maxDataFiles = 200
	maxDataDepth = 4
)

// ErrTooMuchData: the person keeps more in the folder of the program than is copied.
var ErrTooMuchData = errors.New("too much data in the folder of the program")

// ProgramData is what the person keeps in the folder of a program: every file but its code and what Lili has
// written there. The names of those in the folders below it have their folders, with "/".
func (s *Store) ProgramData(userID uuid.UUID, folder string) ([]program.File, error) {
	root, err := s.programRoot(userID, folder)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	var data []program.File
	size := 0
	err = fs.WalkDir(root.FS(), ".", func(name string, e fs.DirEntry, err error) error {
		if err != nil || name == "." {
			return err
		}
		top := !strings.Contains(name, "/")
		switch {
		case e.IsDir():
			if top && (name == OldVersionsDir || name == program.HooksDir) || e.Name() == "__pycache__" || strings.HasPrefix(e.Name(), ".") {
				return fs.SkipDir
			}
			if strings.Count(name, "/")+1 >= maxDataDepth {
				return ErrTooMuchData
			}
			return nil
		case !e.Type().IsRegular(), strings.HasPrefix(e.Name(), tempPrefix),
			top && (name == program.StartFile || name == program.ErrorFile || program.HoldsCode(name)):
			return nil
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		if len(data) >= maxDataFiles || info.Size() > int64(program.MaxTrialBytes-size) {
			return ErrTooMuchData
		}
		raw, err := readBounded(root, filepath.FromSlash(name), program.MaxTrialBytes)
		if err != nil {
			return err
		}
		size += len(raw)
		data = append(data, program.File{Name: name, Text: string(raw)})
		return nil
	})
	if errors.Is(err, ErrTooMuchData) {
		return nil, ErrTooMuchData
	}
	if err != nil {
		return nil, fmt.Errorf("userfiles: failed to read the data of a program: %w", err)
	}
	return data, nil
}

// CopyProgramData puts a copy of the data next to the files a change has replaced, in the folder version of
// ChangeProgram, and returns how many files it copied.
func (s *Store) CopyProgramData(userID uuid.UUID, folder, version string) (int, error) {
	data, err := s.ProgramData(userID, folder)
	if err != nil || len(data) == 0 {
		return 0, err
	}
	unlock := s.lock(userID)
	defer unlock()
	root, err := s.programRoot(userID, folder)
	if err != nil {
		return 0, err
	}
	defer root.Close()
	for _, f := range data {
		to := filepath.Join(version, DataCopyDir, filepath.FromSlash(f.Name))
		if err := root.MkdirAll(filepath.Join(version, DataCopyDir, filepath.FromSlash(path.Dir(f.Name))), 0o700); err != nil {
			return 0, fmt.Errorf("userfiles: failed to make a folder for the copy of the data: %w", err)
		}
		if err := root.WriteFile(to, []byte(f.Text), 0o600); err != nil {
			return 0, fmt.Errorf("userfiles: failed to copy the data of a program: %w", err)
		}
	}
	return len(data), nil
}
