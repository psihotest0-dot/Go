// Command functions writes docs/functions.md: every type and function of the Go code, file by file, with what
// its comment says of it.
//
//	go run ./cmd/functions
//
// after a change of the code. The test of this package fails while the file is old, and when a type or a function
// of more than 15 lines has no comment; a shorter function may be left to its name. The code is parsed, not
// built. What cannot be read from it, which part does what and why it is made so, is written by hand in
// function.md.
package main

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	target = "docs/functions.md"
	head   = `# Типове и функции по файлове

Този файл се прави от кода: ` + "`go run ./cmd/functions`" + `. Не го пиши на ръка: промени коментара над функцията и го
направи наново. Кое къде е и защо е така: [function.md](../function.md).

Показано е първото изречение от коментара; останалото, типовете на аргументите и резултатите са в кода. Няма ги тестовете и
кодът, който sqlc прави от ` + "`internal/db/queries`" + `.
`
)

// longFunction is how many lines a function may have before something has to be said of it.
const longFunction = 15

// unsaid is a type or a function without a comment.
type unsaid struct {
	file, name  string
	line, lines int
	isType      bool
}

// needsWords tells whether it may not stay so.
func (u unsaid) needsWords() bool { return u.isType || u.lines > longFunction }

func (u unsaid) String() string {
	if u.isType {
		return fmt.Sprintf("%s:%d: type %s", u.file, u.line, u.name)
	}
	return fmt.Sprintf("%s:%d: %s, %d lines", u.file, u.line, u.name, u.lines)
}

// roots is where the Go code is; what else lies in the folder of the project is not read.
var roots = []string{"main.go", "cmd", "internal", "metrics"}

// main writes the list, and ends with an error when a name that needs a comment has none.
func main() {
	root, err := projectRoot()
	if err != nil {
		log.Fatal(err)
	}
	text, without, err := wholeText(root)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, target), []byte(text), 0o644); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%s is written\n", target)
	if bare := withoutNeeded(without); len(bare) > 0 {
		log.Fatalf("write a comment for these %d:\n%s", len(bare), strings.Join(bare, "\n"))
	}
}

// withoutNeeded are the names that have to get a comment.
func withoutNeeded(without []unsaid) []string {
	var bare []string
	for _, one := range without {
		if one.needsWords() {
			bare = append(bare, one.String())
		}
	}
	return bare
}

// projectRoot is the nearest folder upwards that has a go.mod.
func projectRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("there is no go.mod here or above")
		}
		dir = parent
	}
}

// wholeText is what docs/functions.md has to be now, and the names nothing is said of.
func wholeText(root string) (string, []unsaid, error) {
	var text strings.Builder
	var without []unsaid
	text.WriteString(head)
	tree := os.DirFS(root)
	for _, start := range roots {
		// WalkDir goes in the order of the names, the same on every system.
		err := fs.WalkDir(tree, start, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() && entry.Name() == "testdata" {
				return fs.SkipDir
			}
			if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			src, err := fs.ReadFile(tree, path)
			if err != nil {
				return err
			}
			part, bare, err := fileText(path, src)
			if err != nil {
				return err
			}
			text.WriteString(part)
			without = append(without, bare...)
			return nil
		})
		if err != nil {
			return "", nil, err
		}
	}
	return text.String(), without, nil
}

// fileText is the part of the list about one file, "" for a file that was generated or declares nothing to list,
// and the names in it nothing is said of.
func fileText(path string, src []byte) (string, []unsaid, error) {
	// As git gives the file on Windows and as it stands in the repository: the same list.
	src = bytes.ReplaceAll(src, []byte("\r\n"), []byte("\n"))
	places := token.NewFileSet()
	file, err := parser.ParseFile(places, path, src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		return "", nil, err
	}
	if ast.IsGenerated(file) {
		return "", nil, nil
	}
	var lines []string
	var without []unsaid
	add := func(name, shown string, node ast.Node, comment *ast.CommentGroup) {
		words := said(name, comment)
		if words == "" {
			first, last := places.Position(node.Pos()).Line, places.Position(node.End()).Line
			_, isType := node.(*ast.TypeSpec)
			without = append(without, unsaid{file: path, name: name, line: first, lines: last - first + 1, isType: isType})
			lines = append(lines, "- "+shown)
			return
		}
		lines = append(lines, "- "+shown+" — "+words)
	}
	for _, decl := range file.Decls {
		switch decl := decl.(type) {
		case *ast.FuncDecl:
			add(decl.Name.Name, "`"+signature(decl)+"`", decl, decl.Doc)
		case *ast.GenDecl:
			for _, spec := range decl.Specs {
				if spec, ok := spec.(*ast.TypeSpec); ok {
					comment := spec.Doc
					if comment == nil && !decl.Lparen.IsValid() {
						comment = decl.Doc
					}
					add(spec.Name.Name, "**`"+spec.Name.Name+"`**", spec, comment)
				}
			}
		}
	}
	if len(lines) == 0 {
		return "", nil, nil
	}
	title := fmt.Sprintf("\n## [%s](../%s)\n\n", path, path)
	return title + strings.Join(lines, "\n") + "\n", without, nil
}

// signature is Type.name(what, it, takes), without the types.
func signature(fn *ast.FuncDecl) string {
	name := fn.Name.Name
	if fn.Recv != nil && len(fn.Recv.List) > 0 {
		name = receiver(fn.Recv.List[0].Type) + "." + name
	}
	var args []string
	for _, field := range fn.Type.Params.List {
		many := ""
		if _, ok := field.Type.(*ast.Ellipsis); ok {
			many = "..."
		}
		for _, arg := range field.Names {
			args = append(args, arg.Name+many)
		}
		if len(field.Names) == 0 {
			args = append(args, "_"+many)
		}
	}
	return name + "(" + strings.Join(args, ", ") + ")"
}

// receiver is the name of the type a method belongs to, without its star and its type parameters.
func receiver(expr ast.Expr) string {
	switch expr := expr.(type) {
	case *ast.StarExpr:
		return receiver(expr.X)
	case *ast.IndexExpr:
		return receiver(expr.X)
	case *ast.IndexListExpr:
		return receiver(expr.X)
	case *ast.Ident:
		return expr.Name
	}
	return "?"
}

var (
	codeSpan = regexp.MustCompile("`[^`]*`")
	// markup is what Markdown would read as a tag, a link or emphasis.
	markup = regexp.MustCompile(`[<*_\[]`)
	// shortened words end with a full stop that does not end the sentence.
	shortened = regexp.MustCompile(`(?i)(^|[\s(])(e\.g|i\.e|etc|vs|cf|напр|т\.е|т\.н|вж|др|ч)\.$`)
)

// said is the first sentence of a comment, on one line and as Markdown. The name of what it is about, with which
// a comment in Go begins ("open is the..."), is left out: it stands right before it.
func said(name string, comment *ast.CommentGroup) string {
	first, _, _ := strings.Cut(comment.Text(), "\n\n")
	text := firstSentence(strings.Join(strings.Fields(first), " "))
	if rest, ok := strings.CutPrefix(text, name); ok {
		if rest, ok := strings.CutPrefix(strings.TrimPrefix(rest, ":"), " "); ok {
			text = strings.TrimPrefix(strings.TrimPrefix(rest, "is "), "are ")
		}
	}
	var out strings.Builder
	escape := func(s string) { out.WriteString(markup.ReplaceAllString(s, `\$0`)) }
	at := 0
	for _, span := range codeSpan.FindAllStringIndex(text, -1) {
		escape(text[at:span[0]])
		out.WriteString(text[span[0]:span[1]])
		at = span[1]
	}
	escape(text[at:])
	return out.String()
}

// firstSentence ends at a full stop, a question or an exclamation mark before a new sentence: one that does not
// begin with a small letter.
func firstSentence(text string) string {
	for i, r := range text {
		if r != '.' && r != '!' && r != '?' {
			continue
		}
		end := i + 1
		rest, ok := strings.CutPrefix(text[end:], " ")
		if !ok || shortened.MatchString(text[:end]) {
			continue
		}
		if next, _ := utf8.DecodeRuneInString(rest); !unicode.IsLower(next) {
			return text[:end]
		}
	}
	return text
}
