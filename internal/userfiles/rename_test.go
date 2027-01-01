package userfiles

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Somebody reads a file of the new folder for a moment, as an antivirus does: Windows refuses the name until then.
func TestAFolderSomebodyLooksIntoIsRenamed(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	require.NoError(t, err)
	defer root.Close()
	require.NoError(t, root.Mkdir(".tmp-1", 0o700))
	require.NoError(t, root.WriteFile(filepath.Join(".tmp-1", "main.py"), []byte("x"), 0o600))
	held, err := os.Open(filepath.Join(dir, ".tmp-1", "main.py"))
	require.NoError(t, err)
	time.AfterFunc(100*time.Millisecond, func() { _ = held.Close() })

	require.NoError(t, rename(root, ".tmp-1", "Склад"))

	_, err = root.Lstat(filepath.Join("Склад", "main.py"))
	assert.NoError(t, err)
}

// What waiting does not help is told at once.
func TestAMissingFolderIsNotWaitedFor(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	require.NoError(t, err)
	defer root.Close()
	start := time.Now()
	assert.ErrorIs(t, rename(root, "няма", "Склад"), fs.ErrNotExist)
	assert.Less(t, time.Since(start), 500*time.Millisecond)
}
