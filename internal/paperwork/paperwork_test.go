package paperwork

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// asProgram is the argument with which the test runs itself as the program.
const asProgram = "as-the-program"

func TestMain(m *testing.M) {
	if os.Args[len(os.Args)-1] == asProgram {
		in, _ := io.ReadAll(os.Stdin)
		var j job
		_ = json.Unmarshal(in, &j)
		switch j.Subject {
		case "refuse":
			_, _ = os.Stdout.WriteString(`{"ok":false,"why":"pages","message":"Документът има 2 страници."}`)
			os.Exit(1)
		case "nothing":
			_, _ = os.Stderr.WriteString("it fell")
			os.Exit(2)
		}
		// What it got comes back as what was lost.
		out, _ := json.Marshal(map[string]any{"ok": true, "pages": 3, "bytes": 7, "copied": j.Do == "mail" || j.Do == "copy",
			"lost": []string{string(in), os.Getenv("TMP"), os.Getenv("LILI_TEST_KEY")}})
		_, _ = os.Stdout.Write(out)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func itself(t *testing.T) *Tool {
	t.Helper()
	exe, err := os.Executable()
	require.NoError(t, err)
	tool, err := New(exe)
	require.NoError(t, err)
	tool.args = []string{asProgram}
	return tool
}

func TestAJobIsGivenAndItsAnswerRead(t *testing.T) {
	t.Setenv("LILI_TEST_KEY", "secret")
	made, err := itself(t).Make(context.Background(), []Part{{File: `C:\a.pdf`, Pages: "1-3", Turn: 1}}, `C:\b.pdf`, 500)

	require.NoError(t, err)
	assert.Equal(t, 3, made.Pages)
	assert.EqualValues(t, 7, made.Bytes)
	require.Len(t, made.Lost, 3)
	assert.JSONEq(t, `{"do":"make","parts":[{"file":"C:\\a.pdf","pages":"1-3","turn":1}],"to":"C:\\b.pdf","max_bytes":500}`, made.Lost[0])
	assert.Contains(t, made.Lost[1], "lili-paper-", "temporary files of its own")
	assert.NoDirExists(t, made.Lost[1], "and gone after it")
	assert.Empty(t, made.Lost[2], "the keys of the server stay with it")
}

func TestALetterKeepsTheOrdinaryTemporaryFolder(t *testing.T) {
	made, err := itself(t).Mail(context.Background(), []string{`C:\a.pdf`, `C:\b.docx`}, "x@example.com", "План")

	require.NoError(t, err)
	assert.True(t, made.Copied)
	assert.JSONEq(t, `{"do":"mail","parts":[{"file":"C:\\a.pdf"},{"file":"C:\\b.docx"}],"address":"x@example.com","subject":"План"}`, made.Lost[0])
	assert.NotContains(t, made.Lost[1], "lili-paper-", "the browser it opens outlives the job")
}

func TestFilesAreCopied(t *testing.T) {
	made, err := itself(t).Copy(context.Background(), []string{`C:\a.pdf`, `C:\b.docx`})

	require.NoError(t, err)
	assert.True(t, made.Copied)
	assert.JSONEq(t, `{"do":"copy","parts":[{"file":"C:\\a.pdf"},{"file":"C:\\b.docx"}]}`, made.Lost[0])
}

func TestARefusalSaysWhyAndAFallIsAnError(t *testing.T) {
	_, err := itself(t).Mail(context.Background(), []string{"a"}, "", "refuse")
	var refusal *Refusal
	require.ErrorAs(t, err, &refusal)
	assert.Equal(t, Refusal{Why: "pages", Message: "Документът има 2 страници."}, *refusal)

	_, err = itself(t).Mail(context.Background(), []string{"a"}, "", "nothing")
	require.Error(t, err)
	assert.NotErrorAs(t, err, &refusal)
	assert.Contains(t, err.Error(), "it fell")
}

func TestTheProgramMustBeThere(t *testing.T) {
	_, err := New(filepath.Join(t.TempDir(), "IvodQuiet.exe"))
	assert.Error(t, err)
	_, err = New(t.TempDir())
	assert.Error(t, err)
}

func TestOnlyWhatWindowsNeedsIsPassed(t *testing.T) {
	out := environment([]string{"Path=C:\\Windows", "DEEPSEEK_API_KEY=k", "TEMP=C:\\old", "=C:=C:\\x"}, "D:\\new")
	assert.Equal(t, "Path=C:\\Windows|TMP=D:\\new|TEMP=D:\\new", strings.Join(out, "|"))
}
