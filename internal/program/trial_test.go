package program

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestATrialHasBothVersionsAndTheData(t *testing.T) {
	was := []File{{Name: MainFile, Text: "старо"}, {Name: "vaprosi.json", Text: "[1]"}}
	now := []File{{Name: MainFile, Text: "import tkinter\n"}, {Name: "vaprosi.json", Text: "[2]"}, {Name: "ceni.json", Text: "{}"}, {Name: "novo.json", Text: "{}"}}
	data := []File{{Name: "vaprosi.json", Text: "[1]"}, {Name: "ceni.json", Text: "негови"}, {Name: "snimki/a.txt", Text: "а"}}
	files, err := ForTrial(was, now, data, []Start{{}, {Args: "list", Typed: "2\n"}})
	require.NoError(t, err)
	names := map[string]string{}
	for _, f := range files {
		names[f.Name] = f.Text
	}
	assert.Equal(t, "старо", names["old/main.py"])
	assert.Equal(t, "[2]", names["new/vaprosi.json"], "a file of the program is changed with it")
	assert.NotContains(t, names, "new/ceni.json", "a file of the person with the name of a new one stays theirs")
	assert.Contains(t, names, "new/novo.json")
	assert.Equal(t, "негови", names["data/ceni.json"])
	assert.Contains(t, names, "data/snimki/a.txt")
	assert.JSONEq(t, `{"starts": [{"args": "", "typed": ""}, {"args": "list", "typed": "2\n"}], "windows": ["new"], "seconds": 5}`, names[trialSpec])
}

func TestWhatATrialShowed(t *testing.T) {
	const (
		well    = `{"how": "ok", "error": "", "at": []}`
		late    = `{"how": "late", "error": "", "at": []}`
		refused = `{"how": "code", "error": "", "at": []}`
		broke   = `{"how": "error", "error": "KeyError: 'discount'", "at": [{"file": "main.py", "line": 4, "in": "load", "code": "x"}]}`
	)
	at := []Place{{File: "main.py", Line: 4, In: "load", Code: "x"}}
	starts := []Start{{}, {Args: "list"}}
	read := func(gone string, rows ...string) Data {
		d := Data{Files: 2, Starts: starts, Asked: true, Stopped: "from before", Why: "from before"}
		require.NoError(t, d.Read("noise\nLILI-DATA {} \nLILI-DATA "+`{"starts": [`+strings.Join(rows, ", ")+`], "gone": `+gone+`}`))
		assert.Equal(t, 2, d.Files)
		assert.True(t, d.Asked)
		d.Files, d.Starts, d.Asked = 0, nil, false
		return d
	}
	row := func(old, now, shown, lost string) string {
		return `{"old": ` + old + `, "new": ` + now + `, "shown": ` + shown + `, "lost": ` + lost + `}`
	}
	assert.Equal(t, Data{Shown: 7}, read("0", row(refused, refused, "0", "0"), row(well, late, "7", "0")))
	assert.Equal(t, Data{Shown: 7, Lost: 3, Where: "python main.py list", Gone: 2}, read("2", row(well, well, "2", "1"), row(well, well, "7", "3")))
	assert.Equal(t, Data{Shown: 7, Lost: 7, Where: "python main.py list"}, read("0", row(well, well, "2", "0"), row(well, refused, "7", "7")), "it refused with words")
	assert.Equal(t, Data{Stopped: "python main.py", Error: "KeyError: 'discount'", At: at, Shown: 7}, read("0", row(well, broke, "0", "0"), row(well, well, "7", "0")))
	assert.Equal(t, Data{Still: "python main.py list", Error: "KeyError: 'discount'", At: at}, read("0", row(well, well, "0", "0"), row(broke, broke, "0", "0")))
	assert.Equal(t, Data{Mended: "python main.py list"}, read("0", row(refused, well, "0", "0"), row(broke, well, "0", "0")))
	assert.NotEmpty(t, read("0", row(refused, well, "0", "0"), row(refused, refused, "0", "0")).Why, "there is nothing to compare with")

	d := Data{}
	require.Error(t, d.Read("Killed"))
	require.Error(t, d.Read("\nLILI-DATA {"))
	raw, err := json.Marshal(Data{})
	require.NoError(t, err)
	assert.Equal(t, "{}", string(raw))
}
