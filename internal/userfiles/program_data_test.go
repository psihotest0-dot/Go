package userfiles

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/program"
)

func TestTheDataOfAProgramAreAllButItsCode(t *testing.T) {
	s, user, dir := programStore(t)
	for _, d := range []string{"snimki", "__pycache__", ".git", OldVersionsDir} {
		require.NoError(t, os.MkdirAll(filepath.Join(dir, d), 0o700))
		put(t, dir, filepath.Join(d, "a.txt"), d)
	}
	put(t, dir, "stoki.json", "\xff\x00данни")
	put(t, dir, program.ErrorFile, "Traceback")
	put(t, dir, tempPrefix+"1", "наш")
	want := []program.File{{Name: "snimki/a.txt", Text: "snimki"}, {Name: "stoki.json", Text: "\xff\x00данни"}, {Name: "vaprosi.json", Text: "[1]\n"}}
	data, err := s.ProgramData(user, "Склад")
	require.NoError(t, err)
	assert.Equal(t, want, data, "as they are, to the last byte")

	_, version, _, err := s.ChangeProgram(user, "Склад", []program.File{{Name: "main.py", Text: "старо\n"}}, []program.File{{Name: "main.py", Text: "ново\n"}})
	require.NoError(t, err)
	n, err := s.CopyProgramData(user, "Склад", version)
	require.NoError(t, err)
	assert.Equal(t, 3, n)
	assert.Equal(t, "\xff\x00данни", got(t, dir, version, DataCopyDir, "stoki.json"))
	assert.Equal(t, "snimki", got(t, dir, version, DataCopyDir, "snimki", "a.txt"))
	data, err = s.ProgramData(user, "Склад")
	require.NoError(t, err)
	assert.Equal(t, want, data, "a copy is no data")

	// The old version is put back as before: the copy is not a part of it.
	put(t, dir, "stoki.json", "от новата")
	_, _, _, err = s.RestoreProgram(user, "Склад")
	require.NoError(t, err)
	assert.Equal(t, "старо\n", got(t, dir, "main.py"))
	assert.Equal(t, "от новата", got(t, dir, "stoki.json"))
	assert.Equal(t, "\xff\x00данни", got(t, dir, version+versionBack, DataCopyDir, "stoki.json"))
}

func TestTooMuchDataAreNotCopied(t *testing.T) {
	s, user, dir := programStore(t)
	put(t, dir, "a.db", strings.Repeat("а", program.MaxTrialBytes/2-2))
	_, err := s.ProgramData(user, "Склад")
	require.NoError(t, err)
	put(t, dir, "b.db", "още малко")
	_, err = s.ProgramData(user, "Склад")
	require.ErrorIs(t, err, ErrTooMuchData)
	n, err := s.CopyProgramData(user, "Склад", OldVersionsDir)
	require.ErrorIs(t, err, ErrTooMuchData)
	assert.Zero(t, n)

	require.NoError(t, os.Remove(filepath.Join(dir, "b.db")))
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "1", "2", "3", "4"), 0o700))
	_, err = s.ProgramData(user, "Склад")
	require.ErrorIs(t, err, ErrTooMuchData, "this is no small program")
	_, err = s.ProgramData(uuid.New(), "Склад")
	require.ErrorIs(t, err, ErrNotFound)
}
