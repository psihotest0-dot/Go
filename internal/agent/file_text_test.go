package agent

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/proposals"
)

func TestTextForFile(t *testing.T) {
	const list = "сирене\nдомати"
	for name, content := range map[string]string{
		"the whole result":  `{"content":"сирене\nдомати","end_line":2,"name":"списък.txt","next_start_line":0,"start_line":1,"status":"success","total_lines":2}`,
		"the text and name": ` {"content":"сирене\nдомати","name":"списък.txt"} `,
		"the text alone":    `{"content":"сирене\nдомати"}`,
		"as it should be":   list,
	} {
		assert.Equal(t, list, textForFile("списък.txt", content), name)
	}
	for _, content := range []string{
		`{"content":"a","port":8080}`, `{"name":"списък.txt"}`, `{"content":""}`, `{"content":["a"]}`, `{"content":"a"`, "{}", "",
		`["a"]`, "{ не е JSON }", " хляб\n",
	} {
		assert.Equal(t, content, textForFile("списък.txt", content), "left as it is")
	}
	assert.Equal(t, `{"content":"a"}`, textForFile("настройки.JSON", `{"content":"a"}`), "a file of JSON")
}

func TestACopyOfTheReadingIsNotWrittenIntoTheFile(t *testing.T) {
	e, store := newFilesToolEnv(t)
	_, err := store.Create(e.userID, "списък.txt", "хляб\nсирене\nдомати")
	require.NoError(t, err)
	const copied = `{"content":"сирене\nдомати","name":"списък.txt","start_line":1,"total_lines":2}`

	ctx, _ := e.turn("s", false)
	_, err = e.callFile(t, ctx, writeFileTool, map[string]interface{}{"name": "списък.txt", "content": copied})
	require.NoError(t, err)
	waiting := e.pending(t)
	require.Len(t, waiting, 1)
	assert.Equal(t, "сирене\nдомати", waiting[0].Content)
	assert.Equal(t, proposals.WriteReplace, waiting[0].FileMode)

	_, err = e.callFile(t, ctx, writeFileTool, map[string]interface{}{"name": "нов.txt", "content": copied})
	require.NoError(t, err)
	assert.Equal(t, "сирене\nдомати", e.fileText(t, store, "нов.txt"))
	_, err = e.callFile(t, ctx, appendFileTool, map[string]interface{}{"name": "нов.txt", "content": `{"content":"мляко"}`})
	require.NoError(t, err)
	assert.Equal(t, "сирене\nдомати\nмляко", e.fileText(t, store, "нов.txt"))
}
