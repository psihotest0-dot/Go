package codebox

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/program"
)

func fromBase64(t *testing.T, text string) string {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(text))
	require.NoError(t, err)
	return string(raw)
}

func code(text string) []program.File { return []program.File{{Name: program.MainFile, Text: text}} }

// The trial of a changed program over a copy of the data (program/trial.go) in the real place.
func TestAChangedProgramIsTriedOverACopyOfTheData(t *testing.T) {
	box, ctx := Box{}, context.Background()
	if !box.Ready(ctx) {
		t.Skip("no Docker or no image " + Image)
	}
	try := func(t *testing.T, was, now string, data []program.File, starts ...program.Start) program.Data {
		t.Helper()
		files, err := program.ForTrial(code(was), code(now), data, starts)
		require.NoError(t, err)
		out, err := box.Run(ctx, files, program.TrialCommand, program.TrialLimit)
		require.NoError(t, err)
		for _, secret := range []string{"Мляко", "Петров", "18.35", "18,35"} {
			assert.NotContains(t, out, secret, "nothing of the data comes out")
		}
		d := program.Data{Files: len(data), Starts: starts}
		require.NoError(t, d.Read(out), out)
		return d
	}

	// The way json.dump writes it by default: every letter as \u041c.
	goods := []program.File{{Name: "stoki.json", Text: `[{"name": "\u041c\u043b\u044f\u043a\u043e", "price": 18.35}, {"name": "\u041f\u0435\u0442\u0440\u043e\u0432", "price": 40}]`}}
	list := program.Start{Args: "list"}
	const store = `import json, sys
def load(): return json.load(open("stoki.json", encoding="utf-8"))
if sys.argv[1:] != ["list"]: sys.exit("Команди: list")
for row in load(): print(row["name"], str(row["price"]).replace(".", ","))
`
	t.Run("a new version that reads the old data", func(t *testing.T) {
		t.Parallel()
		now := strings.Replace(store, `print(`, `print("*", row.get("discount", 0), `, 1)
		assert.Equal(t, program.Data{Files: 1, Starts: []program.Start{{}, list}, Shown: 4}, try(t, store, now, goods, program.Start{}, list))
	})
	t.Run("one that stops at them", func(t *testing.T) {
		t.Parallel()
		d := try(t, store, strings.Replace(store, `print(`, `print(row["discount"], `, 1), goods, list)
		assert.Equal(t, "python main.py list", d.Stopped)
		assert.Equal(t, "KeyError: 'discount'", d.Error, "a word of the code may be told")
		require.Len(t, d.At, 1)
		assert.Equal(t, program.Place{File: "main.py", Line: 4, In: "<module>", Code: `for row in load(): print(row["discount"], row["name"], str(row["price"]).replace(".", ","))`}, d.At[0])
	})
	t.Run("an error with a word of the person", func(t *testing.T) {
		t.Parallel()
		d := try(t, store, strings.Replace(store, `print(`, `{}[row["name"]]; print(`, 1), goods, list)
		assert.Equal(t, "KeyError", d.Error)
	})
	t.Run("one that shows nothing and empties the file", func(t *testing.T) {
		t.Parallel()
		d := try(t, store, `import json
try: rows = [r for r in json.load(open("stoki.json", encoding="utf-8")) if r["discount"] >= 0]
except KeyError: rows = []
json.dump(rows, open("stoki.json", "w", encoding="utf-8"))
print("Няма стоки.")
`, goods, list)
		assert.Equal(t, program.Data{Files: 1, Starts: []program.Start{list}, Shown: 4, Lost: 4, Where: "python main.py list", Gone: 4}, d)
	})
	t.Run("a fault that only the data show", func(t *testing.T) {
		t.Parallel()
		was := strings.Replace(store, `print(`, `print(row["name"] + row["price"], `, 1)
		assert.Equal(t, "python main.py list", try(t, was, store, goods, list).Mended)
		assert.Equal(t, "python main.py list", try(t, was, was, goods, list).Still)
	})
	t.Run("a database and a page in the browser", func(t *testing.T) {
		t.Parallel()
		const page = `import sqlite3, http.server
db = sqlite3.connect("m.db", check_same_thread=False)
db.execute("create table if not exists goods (name text, price real)")
class H(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        rows = db.execute("select name from goods").fetchall()
        self.send_response(200); self.send_header("Content-Type", "text/html; charset=utf-8"); self.end_headers()
        self.wfile.write(("<ul>" + "".join(f"<li>{r[0]}</li>" for r in rows) + "</ul>").encode())
http.server.HTTPServer(("127.0.0.1", 8000), H).serve_forever()
`
		out, err := box.Run(ctx, code(`import sqlite3, base64
db = sqlite3.connect("m.db")
db.execute("create table goods (name text, price real)")
db.execute("insert into goods values ('Мляко', 18.35)")
db.commit(); db.close()
print(base64.b64encode(open("m.db", "rb").read()).decode())`), "python main.py", program.TrialLimit)
		require.NoError(t, err)
		data := []program.File{{Name: "m.db", Text: fromBase64(t, out)}}
		assert.Equal(t, program.Data{Files: 1, Starts: []program.Start{{}}, Shown: 1}, try(t, page, strings.Replace(page, "<ul>", "<h1>Стоки</h1><ul>", 1), data, program.Start{}))
		d := try(t, page, strings.Replace(page, "select name", "select discount, name", 1), data, program.Start{})
		assert.Equal(t, "python main.py", d.Stopped)
		assert.Equal(t, "sqlite3.OperationalError: no such column: discount", d.Error)
	})
	t.Run("a window, over data in a folder below", func(t *testing.T) {
		t.Parallel()
		const window = `import json, tkinter
from tkinter import ttk
root = tkinter.Tk()
tree = ttk.Treeview(root, columns=("a",)); tree.pack()
for row in json.load(open("danni/stoki.json", encoding="utf-8")): tree.insert("", "end", values=(row["name"],))
root.mainloop()
`
		data := []program.File{{Name: "danni/stoki.json", Text: goods[0].Text}}
		assert.Equal(t, program.Data{Files: 1, Starts: []program.Start{{}}, Shown: 2}, try(t, window, window, data, program.Start{}))
		assert.Equal(t, "KeyError: 'discount'", try(t, window, strings.Replace(window, `row["name"]`, `row["discount"]`, 1), data, program.Start{}).Error)
	})
}
