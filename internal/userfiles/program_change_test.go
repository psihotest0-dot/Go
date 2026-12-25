package userfiles

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/program"
)

func programStore(t *testing.T) (s *Store, user uuid.UUID, dir string) {
	t.Helper()
	base := t.TempDir()
	s, err := Open(base, Limits{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	user = uuid.New()
	_, dir, err = s.SaveProgram(user, "Склад", []program.File{{Name: "main.py", Text: "старо\n"}, {Name: "db.py", Text: "база\n"}, {Name: "vaprosi.json", Text: "[1]\n"}, {Name: "README.txt", Text: "Склад\n"}})
	require.NoError(t, err)
	return s, user, dir
}

func put(t *testing.T, dir, name, text string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600))
}

func got(t *testing.T, path ...string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(path...))
	require.NoError(t, err)
	return string(raw)
}

func TestOfAProgramOnlyTheCodeIsRead(t *testing.T) {
	s, user, dir := programStore(t)
	put(t, dir, "main.py", "\ufeffпроменено от човека\r\n")
	put(t, dir, "stoki.json", "ЕГН")
	put(t, dir, "sales.csv", "тайна")
	put(t, dir, "notes.txt", "бележка")
	put(t, dir, "копие.py", "1")
	put(t, dir, "empty.py", "\n")
	require.NoError(t, os.Mkdir(filepath.Join(dir, "lib.py"), 0o700))
	written := []program.File{{Name: "vaprosi.json", Text: "[1]\n"}, {Name: "stoki.json", Text: "{}"}}

	files, err := s.ReadProgram(user, "Склад", written)
	require.NoError(t, err)
	assert.ElementsMatch(t, []program.File{{Name: "main.py", Text: "променено от човека\n"}, {Name: "db.py", Text: "база\n"}, {Name: "README.txt", Text: "Склад\n"}, {Name: "vaprosi.json", Text: "[1]\n"}}, files,
		"the data the program came with is read while nobody has written in it")
	files, err = s.ReadProgram(user, "Склад", nil)
	require.NoError(t, err)
	assert.Len(t, files, 3)
}

func TestAProgramThatCannotBeChangedIsSaidToBeSo(t *testing.T) {
	s, user, dir := programStore(t)
	for _, folder := range []string{"", ".", "..", "няма", `..\..`, "../Склад", "Склад/..", "C:"} {
		_, err := s.ReadProgram(user, folder, nil)
		assert.ErrorIs(t, err, ErrNotFound, folder)
		_, _, _, err = s.ChangeProgram(user, folder, nil, []program.File{{Name: "main.py", Text: "1"}})
		assert.ErrorIs(t, err, ErrNotFound, folder)
	}
	_, err := s.ReadProgram(uuid.New(), "Склад", nil)
	assert.ErrorIs(t, err, ErrNotFound, "another person's")
	put(t, dir, "big.py", strings.Repeat("a", program.MaxFileBytes+1))
	_, err = s.ReadProgram(user, "Склад", nil)
	assert.ErrorIs(t, err, ErrProgramTooBig)
	require.NoError(t, os.Remove(filepath.Join(dir, "big.py")))
	for _, n := range "abcdef" {
		put(t, dir, string(n)+".py", "1")
	}
	_, err = s.ReadProgram(user, "Склад", nil)
	assert.ErrorIs(t, err, ErrProgramTooBig, "nine files")
	require.NoError(t, os.Remove(filepath.Join(dir, "a.py")))
	require.NoError(t, os.Remove(filepath.Join(dir, "main.py")))
	_, err = s.ReadProgram(user, "Склад", nil)
	assert.ErrorIs(t, err, ErrNoMainFile)
}

func TestAProgramIsChangedInItsFolder(t *testing.T) {
	s, user, dir := programStore(t)
	put(t, dir, "stoki.json", "моите стоки")
	was, err := s.ReadProgram(user, "Склад", nil)
	require.NoError(t, err)
	files := program.Merge(was, []program.File{{Name: "main.py", Text: "ново\n"}, {Name: "otstapki.py", Text: "нов файл\n"}, {Name: "stoki.json", Text: "[]"}})

	path, version, left, err := s.ChangeProgram(user, "Склад", was, files)
	require.NoError(t, err)
	assert.Equal(t, dir, path)
	assert.Equal(t, []string{"stoki.json"}, left)
	assert.Equal(t, "ново\n", got(t, dir, "main.py"))
	assert.Equal(t, "нов файл\n", got(t, dir, "otstapki.py"))
	assert.Equal(t, "моите стоки", got(t, dir, "stoki.json"), "the data of the person stay")
	assert.Equal(t, OldVersionsDir, filepath.Dir(version))
	old, err := os.ReadDir(filepath.Join(dir, version))
	require.NoError(t, err)
	require.Len(t, old, 2, "only what was replaced, and what is new")
	assert.Equal(t, "otstapki.py\r\n", got(t, dir, version, addedFile))
	assert.Equal(t, "старо\n", got(t, dir, version, "main.py"))

	// Once more, as after a restart in the middle.
	_, again, _, err := s.ChangeProgram(user, "Склад", was, files)
	require.NoError(t, err)
	assert.Empty(t, again)
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 9, "six files, the starter, what keeps the errors and the old versions; nothing is left aside")

	_, second, _, err := s.ChangeProgram(user, "Склад", files, []program.File{{Name: "main.py", Text: "трето\n"}})
	require.NoError(t, err)
	assert.NotEqual(t, version, second, "each change has its own")
	assert.Equal(t, "ново\n", got(t, dir, second, "main.py"))
	assert.Equal(t, "старо\n", got(t, dir, version, "main.py"))

	for name, files := range map[string][]program.File{"none": nil, "a path": {{Name: "../x.py", Text: "1"}}} {
		_, _, _, err := s.ChangeProgram(user, "Склад", was, files)
		assert.Error(t, err, name)
	}
}

func TestAProgramIsNeverHalfChanged(t *testing.T) {
	s, user, dir := programStore(t)
	was, err := s.ReadProgram(user, "Склад", nil)
	require.NoError(t, err)
	// A folder with the name of a new file: it cannot be put there.
	require.NoError(t, os.Mkdir(filepath.Join(dir, "new.py"), 0o700))
	put(t, filepath.Join(dir, "new.py"), "x", "1")
	root, err := s.programRoot(user, "Склад")
	require.NoError(t, err)
	defer root.Close()
	err = replaceAll(root, []program.File{{Name: "main.py", Text: "ново"}, {Name: "fresh.py", Text: "1"}, {Name: "new.py", Text: "1"}}, map[string][]byte{"main.py": []byte("старо\n")})
	require.Error(t, err)
	assert.Equal(t, "старо\n", got(t, dir, "main.py"))
	assert.NoFileExists(t, filepath.Join(dir, "fresh.py"))
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, len(was)+4, "the files, their data, the starter, what keeps the errors and the folder; nothing is left aside")
}

// The error a program kept is of its code as it is now, and is none of its files.
func TestTheLastErrorOfAProgramIsRead(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root, Limits{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	user := uuid.New()
	was := []program.File{{Name: "main.py", Text: "int('а')\n"}}
	_, dir, err := s.SaveProgram(user, "Склад", was)
	require.NoError(t, err)
	assert.Equal(t, program.HookText, got(t, dir, program.HooksDir, program.HookFile))
	crash, err := s.ProgramCrash(user, "Склад")
	require.NoError(t, err)
	assert.Nil(t, crash)
	_, err = s.ProgramCrash(user, "Няма")
	assert.ErrorIs(t, err, ErrNotFound)

	kept := filepath.Join(dir, program.ErrorFile)
	later := time.Now().Add(time.Minute)
	require.NoError(t, os.WriteFile(kept, []byte("x\r\nКога: 2026-12-25 19:40:12\r\nКоманда: python main.py\r\n\r\nTraceback (most recent call last):\r\n  File \"C:\\Users\\ivan\\main.py\", line 1\r\nValueError: а\r\n"), 0o600))
	require.NoError(t, os.Chtimes(kept, later, later))
	crash, err = s.ProgramCrash(user, "Склад")
	require.NoError(t, err)
	require.NotNil(t, crash)
	assert.Equal(t, "ValueError: а", crash.Last())
	assert.NotContains(t, crash.Text, "ivan")
	files, err := s.ReadProgram(user, "Склад", nil)
	require.NoError(t, err)
	assert.Equal(t, was, files)

	// The code was changed after it: the error is of the one before.
	require.NoError(t, os.Chtimes(kept, later.Add(-time.Hour), later.Add(-time.Hour)))
	crash, err = s.ProgramCrash(user, "Склад")
	require.NoError(t, err)
	assert.Nil(t, crash)
}

func TestTheProgramsAreListedTheLastUsedFirst(t *testing.T) {
	s, user, dir := programStore(t)
	names, err := s.ProgramFolders(uuid.New())
	require.NoError(t, err)
	assert.Empty(t, names)
	_, _, err = s.SaveProgram(user, "Кредит", []program.File{{Name: "main.py", Text: "1"}})
	require.NoError(t, err)
	parent := filepath.Dir(dir)
	require.NoError(t, os.Mkdir(filepath.Join(parent, tempPrefix+"aa"), 0o700))
	put(t, parent, "файл.txt", "1")
	now := time.Now()
	require.NoError(t, os.Chtimes(filepath.Join(parent, "Кредит"), now, now.Add(-time.Hour)))
	require.NoError(t, os.Chtimes(dir, now, now))
	names, err = s.ProgramFolders(user)
	require.NoError(t, err)
	assert.Equal(t, []string{"Склад", "Кредит"}, names)
	require.NoError(t, os.Chtimes(filepath.Join(parent, "Кредит"), now, now.Add(time.Hour)))
	names, _ = s.ProgramFolders(user)
	assert.Equal(t, "Кредит", names[0])
}

func TestTheVersionBeforeTheLastChangeComesBack(t *testing.T) {
	s, user, dir := programStore(t)
	_, _, _, err := s.RestoreProgram(user, "Склад")
	assert.ErrorIs(t, err, ErrNoOldVersion, "it was never changed")
	put(t, dir, "stoki.json", "моите стоки")
	change := func(files ...program.File) string {
		t.Helper()
		was, err := s.ReadProgram(user, "Склад", nil)
		require.NoError(t, err)
		_, version, _, err := s.ChangeProgram(user, "Склад", was, program.Merge(was, files))
		require.NoError(t, err)
		return version
	}
	first := change(program.File{Name: "main.py", Text: "второ\n"})
	second := change(program.File{Name: "main.py", Text: "трето\n"}, program.File{Name: "extra.py", Text: "import tkinter\n"}, program.File{Name: "new.json", Text: "{}"})
	put(t, dir, "new.json", "писано от човека")
	put(t, dir, "main.py", "трето, пипнато от човека\n")
	assert.NotContains(t, got(t, dir, program.StartFile), "type README.txt", "a program with a window")

	path, version, aside, err := s.RestoreProgram(user, "Склад")
	require.NoError(t, err)
	assert.Equal(t, dir, path)
	assert.Equal(t, second, version)
	assert.Equal(t, "второ\n", got(t, dir, "main.py"))
	assert.NoFileExists(t, filepath.Join(dir, "extra.py"), "it came with the change")
	assert.Equal(t, "писано от човека", got(t, dir, "new.json"), "the data of the person stay")
	assert.Equal(t, "моите стоки", got(t, dir, "stoki.json"))
	assert.Equal(t, "трето, пипнато от човека\n", got(t, dir, aside, "main.py"), "nothing is lost")
	assert.Equal(t, "import tkinter\n", got(t, dir, aside, "extra.py"))
	assert.Contains(t, got(t, dir, program.StartFile), "type README.txt", "no window any more")
	undone, err := s.UndoneVersions(user, "Склад")
	require.NoError(t, err)
	assert.Equal(t, []string{second}, undone)

	_, version, _, err = s.RestoreProgram(user, "Склад")
	require.NoError(t, err)
	assert.Equal(t, first, version, "one change further back, and not the one that was put aside")
	assert.Equal(t, "старо\n", got(t, dir, "main.py"))
	_, _, _, err = s.RestoreProgram(user, "Склад")
	assert.ErrorIs(t, err, ErrNoOldVersion)

	third := change(program.File{Name: "main.py", Text: "пак ново\n"})
	undone, err = s.UndoneVersions(user, "Склад")
	require.NoError(t, err)
	assert.NotContains(t, undone, third, "a change after them is a new one")
	_, _, _, err = s.RestoreProgram(user, "Склад")
	require.NoError(t, err)
	assert.Equal(t, "старо\n", got(t, dir, "main.py"))
	for _, folder := range []string{"", "..", "няма"} {
		_, _, _, err = s.RestoreProgram(user, folder)
		assert.ErrorIs(t, err, ErrNotFound, folder)
	}
}

func TestTheStarterOfThePersonIsNotWrittenOver(t *testing.T) {
	s, user, dir := programStore(t)
	assert.True(t, program.OurStart(got(t, dir, program.StartFile)))
	put(t, dir, program.StartFile, "мой файл")
	was, err := s.ReadProgram(user, "Склад", nil)
	require.NoError(t, err)
	_, _, _, err = s.ChangeProgram(user, "Склад", was, program.Merge(was, []program.File{{Name: "main.py", Text: "2\n"}}))
	require.NoError(t, err)
	assert.Equal(t, "мой файл", got(t, dir, program.StartFile))
	require.NoError(t, os.Remove(filepath.Join(dir, program.StartFile)))
	_, _, _, err = s.RestoreProgram(user, "Склад")
	require.NoError(t, err)
	assert.True(t, program.OurStart(got(t, dir, program.StartFile)), "one that is missing is written")
}
