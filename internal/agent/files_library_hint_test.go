package agent

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/db"
)

// addLibraryDocs puts documents into the user's library, with the given status.
func addLibraryDocs(t *testing.T, e *toolEnv, status string, names ...string) {
	t.Helper()
	for _, name := range names {
		_, err := e.db.Queries.CreateIngestedFile(context.Background(), db.CreateIngestedFileParams{
			UserID: e.userID, FileName: name, FileHash: "hash-" + uuid.NewString(),
			MimeType: "text/plain", FileSize: 1, Status: status, LocalPath: "storage/none",
		})
		require.NoError(t, err)
	}
}

// P110: the two notes were documents of the library; the model looked for them in its own
// folder, was told "no file" and "no files yet", and asked the person to attach them. The results
// of the folder now point to the library.
func TestTheFileToolsPointToTheLibrary(t *testing.T) {
	e, _ := newFilesToolEnv(t)
	ctx, _ := e.turn("s", false)
	addLibraryDocs(t, e, "completed", "Стоицизъм - бележки.txt", "Епикурейство - бележки.txt")
	addLibraryDocs(t, e, "processing", "Скептицизъм - бележки.txt")

	list, err := e.callFile(t, ctx, listFilesTool, nil)
	require.NoError(t, err)
	assert.Contains(t, list["message"], "There are no files yet.")
	assert.Contains(t, list["message"], "it has 2 document(s)", "a file still being read is not counted")
	assert.Contains(t, list["message"], listDocumentsTool)
	assert.Contains(t, list["message"], searchDocumentsTool)

	for _, name := range []string{"Стоицизъм - бележки.txt", "стоицизъм.txt", "Стоицизъм - бележки.md"} {
		read, err := e.callFile(t, ctx, readFileTool, map[string]interface{}{"name": name})
		require.NoError(t, err)
		assert.Equal(t, statusNotFound, read["status"])
		assert.Contains(t, read["message"], "„Стоицизъм - бележки.txt“", name)
		assert.NotContains(t, read["message"], "Епикурейство", name)
		assert.Contains(t, read["message"], "Read it with "+searchDocumentsTool, name)
	}

	both, err := e.callFile(t, ctx, readFileTool, map[string]interface{}{"name": "бележки.txt"})
	require.NoError(t, err)
	assert.Contains(t, both["message"], "„Стоицизъм - бележки.txt“")
	assert.Contains(t, both["message"], "„Епикурейство - бележки.txt“")
	assert.NotContains(t, both["message"], "Скептицизъм", "a file still being read is not named")

	other, err := e.callFile(t, ctx, readFileTool, map[string]interface{}{"name": "отчет.md"})
	require.NoError(t, err)
	assert.Contains(t, other["message"], "it has 2 document(s)", "no document of that name: how many there are")
}

func TestAHintNamesAFewDocumentsAtMost(t *testing.T) {
	e, _ := newFilesToolEnv(t)
	ctx, _ := e.turn("s", false)
	for i := range maxLibraryHintNames + 1 {
		addLibraryDocs(t, e, "completed", fmt.Sprintf("Бележки %d.txt", i))
	}

	read, err := e.callFile(t, ctx, readFileTool, map[string]interface{}{"name": "бележки.txt"})
	require.NoError(t, err)
	assert.NotContains(t, read["message"], "„Бележки")
	assert.Contains(t, read["message"], fmt.Sprintf("it has %d document(s)", maxLibraryHintNames+1))
}

// Without documents in the library nothing is added.
func TestNoHintWithoutALibrary(t *testing.T) {
	e, _ := newFilesToolEnv(t)
	ctx, _ := e.turn("s", false)

	list, err := e.callFile(t, ctx, listFilesTool, nil)
	require.NoError(t, err)
	assert.Equal(t, "There are no files yet.", list["message"])
	read, err := e.callFile(t, ctx, readFileTool, map[string]interface{}{"name": "x.md"})
	require.NoError(t, err)
	assert.Equal(t, "No file with this name. Files: none", read["message"])
}
