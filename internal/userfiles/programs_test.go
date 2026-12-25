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

func TestAProgramHasAFolderOfItsOwn(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, Limits{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	user := uuid.New()
	files := []program.File{{Name: "main.py", Text: "print('здравей')\n"}, {Name: "README.txt", Text: "Пуска се\n"}}

	folder, path, err := s.SaveProgram(user, "Склад: „малък“", files)
	require.NoError(t, err)
	assert.Equal(t, "Склад малък", folder)
	assert.Equal(t, filepath.Join(dir, user.String(), ProgramsDir, "Склад малък"), path)
	raw, err := os.ReadFile(filepath.Join(path, "main.py"))
	require.NoError(t, err)
	assert.Equal(t, "print('здравей')\n", string(raw))
	raw, err = os.ReadFile(filepath.Join(path, program.StartFile))
	require.NoError(t, err)
	assert.Contains(t, string(raw), "title Склад малък\r\n")

	again, other, err := s.SaveProgram(user, "Склад малък", []program.File{{Name: "main.py", Text: "2"}})
	require.NoError(t, err)
	assert.Equal(t, "Склад малък 2", again)
	assert.NotEqual(t, path, other)
	raw, _ = os.ReadFile(filepath.Join(path, "main.py"))
	assert.Equal(t, "print('здравей')\n", string(raw), "a folder that is there is not written in")

	there, err := os.ReadDir(filepath.Join(dir, user.String(), ProgramsDir))
	require.NoError(t, err)
	assert.Len(t, there, 2, "nothing is left aside")
	list, bytes, err := s.Listing(user)
	require.NoError(t, err)
	assert.Empty(t, list, "the files of a program are not files of the tools")
	assert.Zero(t, bytes)
}

func TestAProgramThatCannotBeKeptLeavesNothing(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, Limits{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	user := uuid.New()
	for name, files := range map[string][]program.File{
		"none":     nil,
		"a path":   {{Name: "../main.py", Text: "1"}},
		"too big":  {{Name: "main.py", Text: strings.Repeat("a", program.MaxFileBytes+1)}},
		"too many": make([]program.File, program.MaxFiles+1),
	} {
		_, _, err := s.SaveProgram(user, "x", files)
		assert.Error(t, err, name)
	}
	_, err = os.Stat(filepath.Join(dir, user.String()))
	assert.ErrorIs(t, err, os.ErrNotExist)

	programs := filepath.Join(dir, user.String(), ProgramsDir)
	for n := range MaxPrograms {
		require.NoError(t, os.MkdirAll(filepath.Join(programs, strings.Repeat("p", n+1)), 0o700))
	}
	_, _, err = s.SaveProgram(user, "още една", []program.File{{Name: "main.py", Text: "1"}})
	assert.ErrorIs(t, err, ErrTooManyPrograms)
}

func TestTheFolderOfAProgramHasAnOrdinaryName(t *testing.T) {
	for name, want := range map[string]string{
		"Списък със задачи": "Списък със задачи", "../..": "програма", "": "програма", "CON": "програма", "a/b\\c": "a b c", ".скрита": "скрита", "Край. ": "Край",
	} {
		assert.Equal(t, want, ProgramFolder(name), name)
	}
	assert.LessOrEqual(t, len([]rune(ProgramFolder(strings.Repeat("дума ", 40)))), maxProgramRunes)
}
