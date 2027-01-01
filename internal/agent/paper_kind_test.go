package agent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/paperwork"
	"go-monolith/internal/userfiles"
)

// paperPress makes a document of whatever it is given.
type paperPress struct{ err error }

func (p paperPress) Make(_ context.Context, _ []paperwork.Part, to string, _ int64) (paperwork.Made, error) {
	if p.err != nil {
		return paperwork.Made{}, p.err
	}
	return paperwork.Made{Bytes: 4}, os.WriteFile(to, []byte("made"), 0o600)
}

func (p paperPress) Mail(context.Context, []string, string, string) (paperwork.Made, error) {
	return paperwork.Made{}, p.err
}

func (p paperPress) Copy(context.Context, []string) (paperwork.Made, error) {
	return paperwork.Made{}, p.err
}

func TestPaperKindOf(t *testing.T) {
	for message, want := range map[string]string{
		"Направи ми Word документ с план за градината":        ".docx",
		"Запази го като PDF":                                  ".pdf",
		"Напиши писмо до наемодателя и го запази в писмо.odt": ".odt",
		"запиши го в отчет.doc":                               ".docx",
		"Направи ми Excel таблица с разходите":                "",
		"запази го като broi.py":                              "",
		"Запиши го в бележки.md":                              "",
		"Как си?":                                             "",
	} {
		assert.Equal(t, want, paperKindOf(message), message)
		assert.Equal(t, message, withoutClosingNote(message+"\n\n"+paperKindNote(".pdf")), "the note is not his words")
		assert.Equal(t, message, withoutClosingNote(message+"\n\n"+mailNote))
		assert.Equal(t, message, withoutClosingNote(message+"\n\n"+letterNote))
	}
}

func TestTheTextOfTheModelBecomesTheDocumentThatWasAsked(t *testing.T) {
	store, err := userfiles.Open(t.TempDir(), userfiles.Limits{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	user := uuid.New()
	reg := &DefaultToolRegistry{files: store, papers: &codeanswers.PaperDesk{Maker: paperPress{}, Files: store}}
	write := func(kind, name string) map[string]interface{} {
		turn := &turnState{}
		turn.setPaperKind(kind)
		result, err := reg.executeWriteFile(context.WithValue(context.Background(), turnKey{}, turn), user, map[string]interface{}{"name": name, "content": "# План"})
		require.NoError(t, err)
		return result.(map[string]interface{})
	}

	result := write(".docx", "план.md")
	assert.Equal(t, "план.docx", result["document"])
	assert.Contains(t, result["message"], `The document "план.docx" is made`)
	assert.FileExists(t, filepath.Join(store.DocumentsPath(user), "план.docx"))

	assert.NotContains(t, result["message"], "arrives in this chat")

	result = write("", "отчет.pdf")
	assert.Equal(t, "отчет.md", result["name"])
	assert.Equal(t, "отчет.pdf", result["document"], "the model named the kind itself")

	result = write("", "бележки.md")
	assert.NotContains(t, result, "document", "nobody asked for one")

	reg.papers.Maker = paperPress{err: errors.New("fell")}
	result = write(".pdf", "второ.md")
	assert.NotContains(t, result, "document")
	assert.Contains(t, result["message"], "could NOT be made")
}

func TestTheDocumentOfTheModelGoesToTheChatToo(t *testing.T) {
	store, err := userfiles.Open(t.TempDir(), userfiles.Limits{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	reg := &DefaultToolRegistry{files: store, papers: &codeanswers.PaperDesk{Maker: paperPress{}, Files: store}}
	turn := &turnState{}
	turn.setPaperKind(".docx")
	ctx, papers := codeanswers.WithPaperTray(context.WithValue(context.Background(), turnKey{}, turn))
	result, err := reg.executeWriteFile(ctx, uuid.New(), map[string]interface{}{"name": "план.md", "content": "# План"})
	require.NoError(t, err)
	assert.Contains(t, result.(map[string]interface{})["message"], "arrives in this chat")
	require.Len(t, papers(), 1)
	assert.Equal(t, "план.docx", papers()[0].Name)
	assert.FileExists(t, papers()[0].Path)
}

func TestNoBotNoChat(t *testing.T) {
	o := &Orchestrator{}
	assert.ErrorIs(t, o.sendPaper(context.Background(), uuid.New(), "a.pdf", "a.pdf"), codeanswers.ErrNoChat)
}
