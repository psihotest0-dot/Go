package codeproject

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	maxPlaces   = 8
	maxSearches = 3
	// ExcerptRunes bounds the code shown at once.
	ExcerptRunes = 26_000
	// maxClassLines is how much of a class is shown when the whole of it is asked for.
	maxClassLines = 60
	// wholeFileRunes: a file longer than that is shown without its functions.
	wholeFileRunes = 9000
	maxHits        = 60
	maxHitRunes    = 140
)

// Want is what the model asks to see.
type Want struct {
	// Places are "path/file.py::Class.function" or "path/file.py".
	Places []string `json:"places"`
	// Search are words to be looked for in all the files.
	Search []string `json:"search"`
}

var jsonObject = regexp.MustCompile(`(?s)\{.*\}`)

// ReadWant reads the answer of the model; ok is false when it is not one.
func ReadWant(text string) (want Want, ok bool) {
	var raw map[string]json.RawMessage
	object := jsonObject.FindString(text)
	if object == "" || json.Unmarshal([]byte(object), &raw) != nil || json.Unmarshal([]byte(object), &want) != nil {
		return Want{}, false
	}
	_, places := raw["places"]
	_, search := raw["search"]
	return want, places || search
}

// Hit is a line with a searched word.
type Hit struct {
	Path string
	Line int
	Text string
}

// Search finds the lines with a word, whatever its letter case.
func (p *Project) Search(word string) []Hit {
	word = strings.ToLower(word)
	if strings.TrimSpace(word) == "" {
		return nil
	}
	var hits []Hit
	for _, f := range p.Files {
		for i, line := range strings.Split(f.Text, "\n") {
			if strings.Contains(strings.ToLower(line), word) {
				hits = append(hits, Hit{Path: f.Path, Line: i + 1, Text: cut(strings.TrimSpace(line), maxHitRunes)})
			}
		}
	}
	return hits
}

func cut(s string, runes int) string {
	if r := []rune(s); len(r) > runes {
		return string(r[:runes])
	}
	return s
}

// Excerpt is the code of the places and the lines with the words, at most ExcerptRunes long; what did not fit is
// named at the end.
func (p *Project) Excerpt(want Want) string {
	var out, missing []string
	size := 0
	add := func(text string) {
		if n := utf8.RuneCountInString(text); size+n < ExcerptRunes {
			out, size = append(out, text), size+n
			return
		}
		title, _, _ := strings.Cut(text, "\n")
		missing = append(missing, title)
	}
	for _, word := range want.Search[:min(len(want.Search), maxSearches)] {
		hits := p.Search(word)
		text := fmt.Sprintf("=== търсене „%s“: %d реда", word, len(hits))
		for _, h := range hits[:min(len(hits), maxHits)] {
			text += fmt.Sprintf("\n%s:%d %s", h.Path, h.Line, h.Text)
		}
		if len(hits) > maxHits {
			text += "\n…"
		}
		add(text)
	}
	shown := map[string]bool{}
	for _, place := range want.Places[:min(len(want.Places), maxPlaces)] {
		name, part, _ := strings.Cut(place, "::")
		f := p.file(name)
		if f == nil {
			add("=== " + place + ": няма такъв файл")
			continue
		}
		for _, text := range f.place(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(part), "()"))) {
			if !shown[text] {
				shown[text] = true
				add(text)
			}
		}
	}
	text := strings.Join(out, "\n\n")
	if len(missing) > 0 {
		text += "\n\nНе се побраха: " + strings.Join(missing, ", ")
	}
	return text
}

// place is the code of a part of the file, "" for the file itself.
func (f *File) place(part string) []string {
	lines := strings.Split(f.Text, "\n")
	if part == "" {
		if whole := numbered(lines, 1, len(lines), nil); utf8.RuneCountInString(whole) < wholeFileRunes {
			return []string{"=== " + f.Path + "\n" + whole}
		}
		inside := func(line int) bool {
			return slices.ContainsFunc(f.Parts, func(x Part) bool { return x.First <= line && line <= x.Last })
		}
		return []string{"=== " + f.Path + "\n(извън функциите)\n" + numbered(lines, 1, len(lines), inside)}
	}
	last := func(name string) string { return name[strings.LastIndexByte(name, '.')+1:] }
	exact := slices.ContainsFunc(f.Parts, func(x Part) bool { return x.Name == part })
	var out []string
	for _, x := range f.Parts {
		if x.Name != part && (exact || last(x.Name) != last(part)) || len(out) == 2 {
			continue
		}
		end := x.Last
		if x.Class {
			end = min(end, x.First+maxClassLines)
		}
		code := numbered(lines, x.First, end, nil)
		// A function is not whole without the constants it stands on.
		var values []string
		for _, v := range f.Values {
			if holdsName(code, v.Name) {
				values = append(values, numbered(lines, v.First, v.Last, nil))
			}
		}
		if len(values) > 0 {
			code = strings.Join(values, "\n") + "\n…\n" + code
		}
		out = append(out, "=== "+f.Path+"::"+x.Name+"\n"+code)
	}
	if len(out) == 0 {
		return []string{"=== " + f.Path + "::" + part + ": няма такава функция"}
	}
	return out
}

func holdsName(code, name string) bool {
	return regexp.MustCompile(`\b` + regexp.QuoteMeta(name) + `\b`).MatchString(code)
}

// numbered are the lines from first to last with their numbers, without the empty ones and those skip says.
func numbered(lines []string, first, last int, skip func(line int) bool) string {
	var out []string
	for i := max(1, first); i <= min(last, len(lines)); i++ {
		if strings.TrimSpace(lines[i-1]) != "" && (skip == nil || !skip(i)) {
			out = append(out, strconv.Itoa(i)+" "+lines[i-1])
		}
	}
	return strings.Join(out, "\n")
}

var (
	fileNamed = regexp.MustCompile(`[\w/.-]*\w\.py\b`)
	lineNamed = regexp.MustCompile(`([\w/.-]*\w\.py):(\d+)`)
)

// NotThere are the files an answer names that the project does not have, and the lines past the end of one it has.
func (p *Project) NotThere(answer string) []string {
	var out []string
	add := func(what string) {
		if !slices.Contains(out, what) {
			out = append(out, what)
		}
	}
	for _, name := range fileNamed.FindAllString(answer, -1) {
		if !slices.ContainsFunc(p.Files, func(f File) bool { return f.Path == name || strings.HasSuffix(f.Path, "/"+name) }) {
			add(name)
		}
	}
	for _, m := range lineNamed.FindAllStringSubmatch(answer, -1) {
		line, err := strconv.Atoi(m[2])
		if f := p.file(m[1]); f != nil && (err != nil || line > strings.Count(f.Text, "\n")+1) {
			add(m[0])
		}
	}
	return out
}
