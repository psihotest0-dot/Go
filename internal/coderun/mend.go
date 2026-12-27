package coderun

import (
	"regexp"
	"slices"
	"strings"
)

// The code Lili corrected in an answer, made whole so that it can be run (2026-12-25). Most often she writes
// only the function she changed, or one method of a class: it takes the place of what has the same name in the
// code of the person. A block that is the whole program takes the place of all of it. What was put together is
// only run, nobody reads it, so the comments between two statements may get lost.

// Version is the code of the person as she corrected it.
type Version struct {
	Text string
	// Parts are the names of what was put into his code, nil when she wrote the whole of it.
	Parts []string
	whole bool
}

// likeness is what part of the words of the code a block needs to be the whole of it.
const likeness = 0.6

// Mend makes the version out of the blocks of code of her answers, the oldest first. ok is false when they hold
// none: an example, a line or two, the code as it was.
func Mend(code string, blocks []string) (v Version, ok bool) {
	v.Text = code
	for _, block := range blocks {
		block = Dedent(strings.Split(strings.ReplaceAll(block, "\r\n", "\n"), "\n"))
		if isWhole(code, block) {
			v = Version{Text: block, whole: true}
			continue
		}
		merged, changed := put(pieces(v.Text), pieces(block), false)
		if len(changed) == 0 {
			continue
		}
		v.Text = join(merged)
		for _, name := range changed {
			if !v.whole && !slices.Contains(v.Parts, name) {
				v.Parts = append(v.Parts, name)
			}
		}
	}
	return v, !Same(v.Text, code)
}

// Together makes one program of blocks written one after another: a later one corrects what stands before it, or
// goes on after it, as an example of its use does.
func Together(blocks []string) string {
	code := ""
	for _, block := range blocks {
		block = Dedent(strings.Split(strings.ReplaceAll(block, "\r\n", "\n"), "\n"))
		if v, ok := Mend(code, []string{block}); ok && code != "" {
			code = v.Text
		} else if code == "" || !Same(code, block) {
			code += block
		}
	}
	return code
}

// Uses tells whether code needs something that only earlier code defines.
func Uses(code, earlier string) bool {
	own, words := map[string]bool{}, map[string]bool{}
	for _, p := range pieces(code) {
		own[p.name] = true
	}
	for _, w := range aWord.FindAllString(bare(code), -1) {
		words[w] = true
	}
	return slices.ContainsFunc(pieces(earlier), func(p piece) bool {
		return (p.kind == define || p.kind == class) && words[p.name] && !own[p.name]
	})
}

// Same tells whether two texts are the same code: comments on lines of their own and empty lines do not count.
func Same(a, b string) bool { return bare(a) == bare(b) }

func bare(code string) string {
	var kept []string
	for line := range strings.SplitSeq(strings.ReplaceAll(code, "\r\n", "\n"), "\n") {
		if text := strings.TrimSpace(line); text != "" && text[0] != '#' {
			kept = append(kept, strings.TrimRight(line, " \t"))
		}
	}
	return strings.Join(kept, "\n")
}

// Dedent takes away the blanks every line begins with: code copied out of a list or a function.
func Dedent(lines []string) string {
	common, seen := "", false
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		blanks := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
		if !seen {
			common, seen = blanks, true
		}
		for !strings.HasPrefix(blanks, common) {
			common = common[:len(common)-1]
		}
	}
	out := make([]string, len(lines))
	for i, line := range lines {
		out[i] = strings.TrimPrefix(line, common)
	}
	return strings.Trim(strings.Join(out, "\n"), "\n") + "\n"
}

// kind is what a piece of a Python file is.
type kind int

const (
	loose   kind = iota // any other statement
	text                // a text that stands alone, such as the one that says what the file is
	imports             // import and from
	value               // name = …
	define              // def
	class               // class
	mainIf              // if __name__ == "__main__"
)

// piece is a statement at the left end of the code with all that belongs to it.
type piece struct {
	kind  kind
	name  string
	lines []string
	// head is how many of the lines come before its body: the decorators and the line of the statement.
	head int
}

var (
	aWord     = regexp.MustCompile(`[\p{L}\p{N}_]+`)
	aDef      = regexp.MustCompile(`^(?:async\s+)?(def|class)\s+([\p{L}_][\p{L}\p{N}_]*)`)
	aValue    = regexp.MustCompile(`^([\p{L}_][\p{L}\p{N}_]*)\s*(?::[^=]*)?=[^=]`)
	anImport  = regexp.MustCompile(`^(?:import|from)\s`)
	aText     = regexp.MustCompile(`^[rRbBuU]?(?:"|')`)
	theMain   = regexp.MustCompile(`^if\s+__name__\s*==`)
	goesOn    = regexp.MustCompile(`^(?:[)\]}]|(?:else|elif|except|finally)\b)`)
	aMethod   = regexp.MustCompile(`^(?:async\s+)?def\s+[\p{L}\p{N}_]+\s*\(\s*(?:self|cls)\b`)
	blanksAt  = regexp.MustCompile(`^[ \t]+`)
	shortened = regexp.MustCompile(`(?i)^\s*(?:(?:\.\.\.|…)\s*(?:#.*)?|#\s*(?:\.\.\.|…).*|#.*(?:\.\.\.|…)\s*|#\s*(?:тук\s+)?(?:останал|(?:the\s+)?rest\s+of).*)$`)
)

// pieceOf tells what a line at the left edge of a Python file begins.
func pieceOf(line string) piece {
	switch {
	case theMain.MatchString(line):
		return piece{kind: mainIf, name: "if __name__"}
	case anImport.MatchString(line):
		return piece{kind: imports}
	case aText.MatchString(line):
		return piece{kind: text}
	}
	if m := aDef.FindStringSubmatch(line); m != nil {
		return piece{kind: map[string]kind{"def": define, "class": class}[m[1]], name: m[2]}
	}
	if m := aValue.FindStringSubmatch(line); m != nil {
		return piece{kind: value, name: m[1]}
	}
	return piece{kind: loose}
}

// pieces parts code into its statements.
func pieces(code string) []piece {
	var out []piece
	var in nesting
	decorated := false
	for line := range strings.SplitSeq(strings.TrimRight(code, "\n"), "\n") {
		if in.quote == "" && aDef.MatchString(line) {
			in.depth = 0 // a bracket above was never closed
		}
		starts := in.quote == "" && in.depth == 0 && line != "" && !strings.ContainsAny(line[:1], " \t#") && !goesOn.MatchString(line)
		if starts && !decorated {
			out = append(out, piece{})
		}
		if len(out) > 0 {
			last := &out[len(out)-1]
			last.lines = append(last.lines, line)
			if starts {
				of := pieceOf(line)
				last.kind, last.name, last.head = of.kind, of.name, len(last.lines)
			}
		}
		decorated = starts && line[0] == '@' || decorated && !starts
		in.read(line)
	}
	return out
}

// nesting is what is still open at the end of a line: brackets and a long text.
type nesting struct {
	quote string
	depth int
}

// read follows the brackets and the quotes of a line, to know whether the next one goes on with it.
func (n *nesting) read(line string) {
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case n.quote != "":
			if c == '\\' {
				i++
			} else if strings.HasPrefix(line[i:], n.quote) {
				i += len(n.quote) - 1
				n.quote = ""
			}
		case strings.HasPrefix(line[i:], `"""`) || strings.HasPrefix(line[i:], `'''`):
			n.quote = line[i : i+3]
			i += 2
		case c == '"' || c == '\'':
			n.quote = line[i : i+1]
		case c == '#':
			return
		case strings.IndexByte("([{", c) >= 0:
			n.depth++
		case strings.IndexByte(")]}", c) >= 0:
			n.depth = max(0, n.depth-1)
		}
	}
	if len(n.quote) == 1 {
		n.quote = "" // a short text ends with its line
	}
}

func join(all []piece) string {
	var lines []string
	for _, p := range all {
		lines = append(lines, p.lines...)
	}
	return strings.Join(lines, "\n") + "\n"
}

// cut tells whether a part of the piece was left out: "...", "# останалото е същото".
func (p piece) cut() bool {
	return slices.ContainsFunc(p.lines, func(l string) bool { return blanksAt.MatchString(l) && shortened.MatchString(l) })
}

// body is what a class holds, and the blanks before it.
func (p piece) body() (inside []piece, blanks string) {
	if p.kind != class {
		return nil, ""
	}
	lines := p.lines[p.head:]
	for _, l := range lines {
		if strings.TrimSpace(l) != "" {
			blanks = blanksAt.FindString(l)
			break
		}
	}
	if blanks == "" {
		return nil, ""
	}
	in := make([]string, len(lines))
	for i, l := range lines {
		in[i] = strings.TrimPrefix(l, blanks)
	}
	return pieces(strings.Join(in, "\n")), blanks
}

// with is the class with another body.
func (p piece) with(body []piece, blanks string) piece {
	lines := slices.Clone(p.lines[:p.head])
	for line := range strings.SplitSeq(strings.TrimRight(join(body), "\n"), "\n") {
		if line != "" {
			line = blanks + line
		}
		lines = append(lines, line)
	}
	p.lines = lines
	return p
}

func find(all []piece, k kind, name string) int {
	return slices.IndexFunc(all, func(p piece) bool { return p.kind == k && p.name == name })
}

// hasAll tells whether hers has every function and class of his, whole.
func hasAll(his, hers []piece) bool {
	for _, p := range his {
		if p.kind != define && p.kind != class {
			continue
		}
		at := find(hers, p.kind, p.name)
		if at < 0 || hers[at].cut() {
			return false
		}
		old, _ := p.body()
		now, _ := hers[at].body()
		if !hasAll(old, now) {
			return false
		}
	}
	return true
}

// isWhole tells whether a block is the whole program: it has all that the code defines, does something on its own
// when the code does, and most of its words.
func isWhole(code, block string) bool {
	if slices.ContainsFunc(strings.Split(block, "\n"), shortened.MatchString) {
		return false
	}
	his, hers := pieces(code), pieces(block)
	acts := func(p piece) bool { return p.kind == loose || p.kind == mainIf }
	if !hasAll(his, hers) || slices.ContainsFunc(his, acts) && !slices.ContainsFunc(hers, acts) {
		return false
	}
	has, words, kept := map[string]bool{}, map[string]bool{}, 0
	for _, w := range aWord.FindAllString(bare(block), -1) {
		has[w] = true
	}
	for _, w := range aWord.FindAllString(bare(code), -1) {
		if !words[w] && has[w] {
			kept++
		}
		words[w] = true
	}
	return len(words) > 0 && float64(kept) >= likeness*float64(len(words))
}

// put puts what hers defines in the place of what has the same name in his, and gives the names of what changed.
// Of the rest she wrote next to it the new functions, imports and constants come too, and an example of its use
// does not. inClass: his is the body of a class, and a function that is new there is a change of it.
func put(his, hers []piece, inClass bool) (merged []piece, changed []string) {
	out := slices.Clone(his)
	before, after := make([][]piece, len(his)), make([][]piece, len(his))
	defines := slices.ContainsFunc(hers, func(p piece) bool { return p.kind >= define })
	var top, waiting []piece
	last := -1
	placed := func(at int, p piece, names ...string) {
		if last < 0 {
			before[at], waiting = waiting, nil
		}
		last = at
		if !Same(join([]piece{out[at]}), join([]piece{p})) {
			out[at] = p
			changed = append(changed, names...)
		}
	}
	for _, p := range hers {
		at := find(his, p.kind, p.name)
		switch {
		case p.kind == loose && !defines:
			return his, nil // where it belongs cannot be known
		case p.kind == imports:
			if !strings.Contains("\n"+join(his), "\n"+strings.TrimSpace(p.lines[0])+"\n") {
				top = append(top, p)
			}
		case p.kind <= imports, p.kind != class && p.cut():
		case p.kind == value && defines:
			if at < 0 && last < 0 {
				waiting = append(waiting, p) // a constant; what stands after the function shows its use
			}
		case p.kind == value:
			if at >= 0 && find(his[at+1:], value, p.name) < 0 {
				placed(at, p, p.name)
			}
		case at >= 0:
			old, blanks := out[at].body()
			now, _ := p.body()
			if len(old) == 0 || !p.cut() && hasAll(old, now) {
				placed(at, p, p.name)
			} else if body, names := put(old, now, true); len(names) > 0 {
				placed(at, out[at].with(body, blanks), names...)
			}
		case !inClass && aMethod.MatchString(p.lines[p.head-1]):
			// A method without its class.
			if at = onlyClassWith(his, p.name); at >= 0 {
				old, blanks := out[at].body()
				if body, names := put(old, []piece{p}, true); len(names) > 0 {
					placed(at, out[at].with(body, blanks), names...)
				}
			}
		default:
			if inClass {
				changed = append(changed, p.name)
			}
			if last < 0 {
				waiting = append(waiting, p)
			} else {
				after[last] = append(after[last], p)
			}
		}
	}
	if len(changed) == 0 {
		return his, nil
	}
	first := slices.IndexFunc(his, func(p piece) bool { return p.kind != text && p.kind != imports })
	for i := range out {
		if i == first {
			merged = append(merged, top...)
		}
		merged = append(append(append(merged, before[i]...), out[i]), after[i]...)
	}
	return append(merged, waiting...), changed
}

// onlyClassWith is the one class that has a function of this name, -1 for none or several.
func onlyClassWith(all []piece, name string) int {
	at := -1
	for i, p := range all {
		if body, _ := p.body(); find(body, define, name) >= 0 {
			if at >= 0 {
				return -1
			}
			at = i
		}
	}
	return at
}
