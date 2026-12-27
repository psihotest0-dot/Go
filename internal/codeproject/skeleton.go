package codeproject

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Skeleton is what the model knows of the project before it asks for code: a line for every file with its size, the
// files it uses and those that use it, and under it its functions with the line each begins on.
func (p *Project) Skeleton() string {
	usedBy := map[string][]string{}
	for _, f := range p.Files {
		for _, u := range f.Uses {
			usedBy[u] = append(usedBy[u], f.Path)
		}
	}
	var b strings.Builder
	for i, f := range p.Files {
		if i > 0 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "## %s (%d lines)", f.Path, strings.Count(f.Text, "\n"))
		if len(f.Uses) > 0 {
			b.WriteString("; uses " + strings.Join(f.Uses, ", "))
		}
		if by := usedBy[f.Path]; len(by) > 0 {
			b.WriteString("; used by " + strings.Join(by, ", "))
		}
		b.WriteByte('\n')
		for j, x := range f.Parts {
			if j > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "%s:%d", x.Name, x.First)
		}
	}
	return b.String()
}

// minNamed is the shortest name of a function that is looked for in a message.
const minNamed = 5

// Named are the files of the project a message names, and the functions and classes it names by a name that is no
// ordinary word: "load_settings", "ChatView", not "run".
func (p *Project) Named(message string) []string {
	words := map[string]bool{}
	for _, w := range strings.FieldsFunc(message, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("_./-", r)
	}) {
		w = strings.Trim(w, "./-")
		words[w] = true
		for _, part := range strings.Split(w, ".") { // "Settings.restore"
			words[part] = true
		}
	}
	var out []string
	add := func(name string) {
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	for _, f := range p.Files {
		if words[f.Path] || words[f.Path[strings.LastIndexByte(f.Path, '/')+1:]] {
			add(f.Path)
		}
		for _, x := range f.Parts {
			if name := x.Name[strings.LastIndexByte(x.Name, '.')+1:]; words[name] && noWord(name) {
				add(name)
			}
		}
	}
	return out
}

// noWord tells whether a name is written as only code is: with a "_" inside or a capital past the first letter.
func noWord(name string) bool {
	if utf8.RuneCountInString(name) < minNamed || strings.HasPrefix(name, "__") {
		return false
	}
	if strings.Contains(strings.Trim(name, "_"), "_") {
		return true
	}
	capitals, small := 0, false
	for i, r := range name {
		if unicode.IsUpper(r) && i > 0 {
			capitals++
		}
		small = small || unicode.IsLower(r)
	}
	return small && capitals > 0
}
