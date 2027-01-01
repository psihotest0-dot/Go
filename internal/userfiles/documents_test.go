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
)

func documentStore(t *testing.T) (*Store, uuid.UUID) {
	t.Helper()
	store, err := Open(t.TempDir(), Limits{})
	require.NoError(t, err)
	t.Cleanup(func() { store.Close() })
	return store, uuid.New()
}

func TestANewDocumentNeverTakesANameThatIsThere(t *testing.T) {
	store, user := documentStore(t)

	name, path, err := store.NewDocument(user, "План: градина/2027", ".pdf")
	require.NoError(t, err)
	assert.Equal(t, "План градина 2027.pdf", name)
	assert.Equal(t, filepath.Join(store.DocumentsPath(user), name), path)
	require.NoError(t, os.WriteFile(path, []byte("a"), 0o600))

	name, _, err = store.NewDocument(user, "План: градина/2027", ".pdf")
	require.NoError(t, err)
	assert.Equal(t, "План градина 2027 2.pdf", name)

	for _, stem := range []string{"", "...", "CON"} {
		name, _, err = store.NewDocument(user, stem, ".docx")
		require.NoError(t, err)
		assert.Equal(t, "документ.docx", name, stem)
	}
}

func TestAFileForTheClipboardHasItsOwnName(t *testing.T) {
	store, user := documentStore(t)
	kept := func(name, text string) Named {
		id := uuid.New()
		require.NoError(t, store.KeepOriginal(user, id, name, []byte(text)))
		path, err := store.PathOfOriginal(user, id)
		require.NoError(t, err)
		return Named{Name: name, Path: path}
	}
	_, ready, err := store.NewDocument(user, "План", ".pdf")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(ready, []byte("plan"), 0o600))

	paths, err := store.ForPasting(user, []Named{kept("Оферта.pdf", "one"), {Name: "План.pdf", Path: ready}, kept("Оферта.pdf", "two")})
	require.NoError(t, err)
	assert.Equal(t, ready, paths[1], "a document that has its name stays where it is")
	assert.Equal(t, []string{"Оферта.pdf", "Оферта 2.pdf"}, []string{filepath.Base(paths[0]), filepath.Base(paths[2])})
	text, err := os.ReadFile(paths[2])
	require.NoError(t, err)
	assert.Equal(t, "two", string(text))

	again, err := store.ForPasting(user, []Named{kept("скан.jpg", "three")})
	require.NoError(t, err)
	assert.FileExists(t, again[0])
	assert.NoFileExists(t, paths[0], "the copies of the time before are gone")
	assert.FileExists(t, ready)

	_, err = store.ForPasting(user, []Named{{Name: "няма.pdf", Path: filepath.Join(t.TempDir(), "x.pdf")}})
	assert.Error(t, err)
}

func TestTheDocumentsAreListedApartFromTheFiles(t *testing.T) {
	store, user := documentStore(t)
	none, err := store.Documents(user)
	require.NoError(t, err)
	assert.Empty(t, none)

	for i, one := range []string{"стар.pdf", "нов.docx", "бележка.exe"} {
		_, path, err := store.NewDocument(user, "x", ".pdf")
		require.NoError(t, err)
		path = filepath.Join(filepath.Dir(path), one)
		require.NoError(t, os.WriteFile(path, []byte("a"), 0o600))
		at := time.Now().Add(time.Duration(i-5) * time.Hour)
		require.NoError(t, os.Chtimes(path, at, at))
	}
	list, err := store.Documents(user)
	require.NoError(t, err)
	require.Len(t, list, 2, "what cannot be worked on is left out")
	assert.Equal(t, "нов.docx", list[0].Name)

	files, err := store.List(user)
	require.NoError(t, err)
	assert.Empty(t, files, "the model has no tool for them")

	_, err = store.PathOfDocument(user, "нов.docx")
	require.NoError(t, err)
	for _, name := range []string{"няма.pdf", `..\нов.docx`, "../нов.docx", ""} {
		_, err = store.PathOfDocument(user, name)
		assert.ErrorIs(t, err, ErrNotFound, name)
	}
}

func TestAnAttachedDocumentIsKeptForAWhile(t *testing.T) {
	store, user := documentStore(t)
	id := uuid.New()
	require.NoError(t, store.KeepOriginal(user, id, "Договор.PDF", []byte("one")))
	require.NoError(t, store.KeepOriginal(user, id, "Договор.PDF", []byte("two")))
	require.NoError(t, store.KeepOriginal(user, uuid.New(), "code.go", []byte("x")), "its text is all there is of it")

	path, err := store.PathOfOriginal(user, id)
	require.NoError(t, err)
	assert.True(t, strings.HasSuffix(path, id.String()+".pdf"))
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "two", string(data))

	old := time.Now().Add(-originalsAge - time.Hour)
	require.NoError(t, os.Chtimes(path, old, old))
	second := uuid.New()
	require.NoError(t, store.KeepOriginal(user, second, "b.docx", []byte("b")))
	_, err = store.PathOfOriginal(user, id)
	require.ErrorIs(t, err, ErrNotFound, "the old one is gone")

	require.NoError(t, store.DropOriginal(user, second))
	require.NoError(t, store.DropOriginal(user, second), "a second time is no mistake")
	_, err = store.PathOfOriginal(user, second)
	assert.ErrorIs(t, err, ErrNotFound)
}
