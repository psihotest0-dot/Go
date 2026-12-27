// Command functions writes docs/functions.md: every type and function of the Go code, file by file, with what
// its comment says of it.
//
//	go run ./cmd/functions            after a change of the code; the test of this package fails while the file is old
//	go run ./cmd/functions -missing   lists the names nothing is said of
//
// The code is parsed, not built. What cannot be read from it, which part does what and why it is made so, is
// written by hand in function.md.
package main

import (
	"bytes"
	"errors"
	"flag"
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

// roots is where the Go code is; what else lies in the folder of the project is not read.
var roots = []string{"main.go", "cmd", "internal", "metrics"}

func main() {
	missing := flag.Bool("missing", false, "list the names nothing is said of")
	flag.Parse()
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
	fmt.Printf("%s is written; nothing is said of %d names (-missing lists them)\n", target, len(without))
	if *missing {
		fmt.Println(strings.Join(without, "\n"))
	}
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

// wholeText is what docs/functions.md has to be now, and the names nothing is said of, as file: name.
func wholeText(root string) (string, []string, error) {
	var text strings.Builder
	var without []string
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
			for _, name := range bare {
				without = append(without, path+": "+name)
			}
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
func fileText(name string, src []byte) (string, []string, error) {
	// As git gives the file on Windows and as it stands in the repository: the same list.
	src = bytes.ReplaceAll(src, []byte("\r\n"), []byte("\n"))
	file, err := parser.ParseFile(token.NewFileSet(), name, src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		return "", nil, err
	}
	if ast.IsGenerated(file) {
		return "", nil, nil
	}
	var lines, without []string
	add := func(name, shown string, comment *ast.CommentGroup) {
		words := said(name, comment)
		if words == "" {
			without = append(without, name)
			lines = append(lines, "- "+shown)
			return
		}
		lines = append(lines, "- "+shown+" — "+words)
	}
	for _, decl := range file.Decls {
		switch decl := decl.(type) {
		case *ast.FuncDecl:
			add(decl.Name.Name, "`"+signature(decl)+"`", decl.Doc)
		case *ast.GenDecl:
			for _, spec := range decl.Specs {
				if spec, ok := spec.(*ast.TypeSpec); ok {
					comment := spec.Doc
					if comment == nil && !decl.Lparen.IsValid() {
						comment = decl.Doc
					}
					add(spec.Name.Name, "**`"+spec.Name.Name+"`**", comment)
				}
			}
		}
	}
	if len(lines) == 0 {
		return "", nil, nil
	}
	title := fmt.Sprintf("\n## [%s](../%s)\n\n", name, name)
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
