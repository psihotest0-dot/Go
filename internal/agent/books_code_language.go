package agent

import (
	"regexp"
	"strings"
)

// A search of the books about attached code gets the language of the code (2026-11-28). In the Flet
// chat of 2026-11-26 "кажи ми според книгите как е по-добре да го преструктурирам" about main.py
// read the file and searched the library, but the model's query had no language ("software
// engineering principles clean code architecture"): the passages came from books on FastAPI, Node.js,
// Rust, Go and hacking. The three queries of that turn against the owner's library, read-only
// (go-monolith-backups\measurements\books_code_lang_2026-11-28): passages from books on Python 4 of
// 24 as written, 18 of 24 with " Python" at the end, 14 of 24 with "Python " in front.

var (
	// programmingWords: a query about writing software, in English or Bulgarian.
	programmingWords = regexp.MustCompile(`(?i)(?:^|\P{L})(?:code|codes|coding|codebase|software|programming|refactor\p{L}*|architecture|design\s+patterns?|functions?|modules?|api|apis|framework\p{L}*|debug\p{L}*|` +
		`код|кода|кодът|програмир\p{L}*|софтуер\p{L}*|рефактор\p{L}*|архитектур\p{L}*|функци\p{L}*|модул\p{L}*)(?:\P{L}|$)`)
	// languageNames: a query that already names a language (or a runtime or a framework of one)
	// is left as it is, whichever language it names.
	// "go" and "node" alone are common English words ("how the parts go together", "a node of the
	// tree"), so they name a language only as goNames and nodeNames say (P143).
	languageNames = regexp.MustCompile(`(?i)(?:^|[^\p{L}#+])(?:python|golang|rust|javascript|typescript|node\.?js|npm|java|kotlin|c#|c\+\+|ruby|php|swift|dart|scala|lua|bash|powershell|sql|flet|django|flask|fastapi|react)(?:[^\p{L}#+]|$)`)
	// goNames: "Go" written as a name, or "go" next to a word of the language.
	goNames = regexp.MustCompile(`(?:^|[^\p{L}#+])(?:Go|GO)(?:[^\p{L}#+]|$)|(?i)(?:^|\P{L})(?:go\s+(?:language|lang|code|programming|modules?|routines?|concurrency|generics|channels?)|(?:in|with|на|с|за)\s+go)(?:\P{L}|$)`)
	// nodeNames: "Node" next to a word of the runtime.
	nodeNames = regexp.MustCompile(`(?i)(?:^|\P{L})node\s+(?:runtime|server|modules?|packages?|backend|application|app)(?:\P{L}|$)`)
)

// namesALanguage tells whether a query already names a language, a runtime or a framework of one.
func namesALanguage(query string) bool {
	return languageNames.MatchString(query) || goNames.MatchString(query) || nodeNames.MatchString(query)
}

// attachedCodeLanguage is the language of the attached code files, or "" when none of the files is
// code or they are in more than one language.
func attachedCodeLanguage(names []string) string {
	language := ""
	for _, name := range names {
		// The table of the analysis of a file (analyze.go).
		lang, _ := languageOf(name)
		if lang == "" {
			continue
		}
		if language != "" && language != lang {
			return ""
		}
		language = lang
	}
	return language
}

// withCodeLanguage adds the language to a query about programming that names none.
func withCodeLanguage(query, language string) string {
	if language == "" || query == "" || !programmingWords.MatchString(query) || namesALanguage(query) {
		return query
	}
	return query + " " + language
}

// setCodeLanguage records the language of the code attached to the conversation (attachedCodeLanguage).
func (t *turnState) setCodeLanguage(language string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.codeLanguage = language
}

// attachedLanguage is the language of the code attached to the conversation, or "".
func (t *turnState) attachedLanguage() string {
	if t == nil {
		return ""
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.codeLanguage
}

// A search whose query is only the name of an attached file of code searches the subject of the
// file instead (P63, 2026-12-04). In a conversation pinned to a Python book, a question about the
// attached main.py was searched for "main.py" (2026-11-29, 17:15): the passages were about nothing,
// and the answer still said it rested on the principles of the book. The subject is the language
// and the packages the file imports ("Python flet asyncio httpx"), read by the code: no call of a
// model. A file that is not code keeps the query.

// maxSubjectPackages is how many imported packages the subject keeps, the first ones of the file.
const maxSubjectPackages = 5

var (
	// pythonImport: "import a, b as c" and "from a.b import c" - the first name of the module.
	pythonImport = regexp.MustCompile(`(?m)^\s*(?:from\s+([A-Za-z_][\w.]*)\s+import|import\s+([A-Za-z_][\w., ]*))`)
	// goImport: a quoted path in an import line or block - its last part.
	goImport = regexp.MustCompile(`(?m)^\s*(?:import\s+)?(?:[\w.]+\s+)?"([\w./-]+)"\s*$`)
	// jsImport: from '...' and require('...').
	jsImport = regexp.MustCompile(`(?:\bfrom\s+|\brequire\(\s*)['"]([^'"]+)['"]`)
	// commonPackages say nothing of the subject: the standard ones every file imports.
	commonPackages = map[string]bool{
		"os": true, "sys": true, "re": true, "json": true, "time": true, "typing": true, "logging": true, "datetime": true,
		"pathlib": true, "collections": true, "functools": true, "itertools": true, "math": true, "random": true,
		"dataclasses": true, "enum": true, "abc": true, "io": true, "__future__": true, "fmt": true, "strings": true,
		"errors": true, "context": true, "sync": true, "bytes": true, "strconv": true, "sort": true, "path": true,
		"filepath": true, "slices": true, "maps": true, "unicode": true, "utf8": true, "regexp": true, "log": true,
		"slog": true, "testing": true, "fs": true,
	}
)

// codeSubject is the subject of a file of code for a search: its language and the first packages it
// imports; "" for a file that is not code.
func codeSubject(name, content string) string {
	// A file that is not code has no language, and no imports are read: "".
	language, _ := languageOf(name)
	var found []string
	seen := map[string]bool{}
	add := func(pkg string) {
		pkg = strings.TrimSpace(pkg)
		if pkg == "" || strings.HasPrefix(pkg, ".") || len(found) >= maxSubjectPackages {
			return
		}
		switch language {
		case "Python":
			pkg = strings.Fields(strings.Split(pkg, ".")[0] + " ")[0]
		case "JavaScript":
			pkg = strings.Split(strings.TrimPrefix(strings.TrimPrefix(pkg, "node:"), "@"), "/")[0]
		default:
			pkg = pkg[strings.LastIndex(pkg, "/")+1:]
		}
		if pkg = strings.ToLower(pkg); pkg != "" && !commonPackages[pkg] && !seen[pkg] {
			seen[pkg] = true
			found = append(found, pkg)
		}
	}
	switch language {
	case "Python":
		for _, m := range pythonImport.FindAllStringSubmatch(content, -1) {
			if m[1] != "" {
				add(m[1])
				continue
			}
			for _, part := range strings.Split(m[2], ",") {
				add(part)
			}
		}
	case "Go":
		for _, m := range goImport.FindAllStringSubmatch(content, -1) {
			add(m[1])
		}
	case "JavaScript":
		for _, m := range jsImport.FindAllStringSubmatch(content, -1) {
			add(m[1])
		}
	}
	return strings.TrimSpace(language + " " + strings.Join(found, " "))
}
