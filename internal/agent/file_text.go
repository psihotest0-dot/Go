package agent

import (
	"encoding/json"
	"path"
	"strings"
)

// What the model writes into a file it has just read (P176, 2026-12-22). "Купих хляба, махни го от
// списъка" - the file is read, and in 2 of 3 answers the new text came inside a copy of the result of
// read_file: {"content":"сирене\nдомати","end_line":2,"name":"списък.txt",…}. After the "yes" the list
// would have been that.

// readResultKeys are the fields of a result of read_file.
var readResultKeys = map[string]bool{
	"content": true, "name": true, "status": true, "message": true, "size_bytes": true,
	"start_line": true, "end_line": true, "total_lines": true, "next_start_line": true,
}

// textForFile is the text the model means by content: what is inside such a copy, else content itself. A
// file of JSON is written as it is given.
func textForFile(name, content string) string {
	trimmed := strings.TrimSpace(content)
	if !strings.HasPrefix(trimmed, "{") || strings.EqualFold(path.Ext(name), ".json") {
		return content
	}
	var copied map[string]json.RawMessage
	if err := json.Unmarshal([]byte(trimmed), &copied); err != nil {
		return content
	}
	for key := range copied {
		if !readResultKeys[key] {
			return content
		}
	}
	var text string
	if err := json.Unmarshal(copied["content"], &text); err != nil || strings.TrimSpace(text) == "" {
		return content
	}
	return text
}
