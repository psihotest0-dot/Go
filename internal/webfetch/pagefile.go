package webfetch

import (
	"bufio"
	"bytes"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
)

// The file of a page (plan item P61, 2026-12-05). A link to the page of a book - archive.org,
// Project Gutenberg, Standard Ebooks, Читанка - gave the page itself (archive.org: its metadata
// taken as the book) or was refused as an abstract, while the page links the book in a file the
// library reads. Measured on 13 real pages (measurements\p61_2026-12-05): the file is the
// page's own when its address goes on from the address of the page (/book/12100-x ->
// /book/12100-x.epub, /ebooks/1342 -> /ebooks/1342.epub.images) or carries the page's id
// (archive.org /details/<id> -> /download/<id>/<id>.epub); a page of a publication
// (citation_title) that links a single document gives that one. A page of many unrelated
// documents (the front page of a library, a course) does not get a guess.
//
// P190 (2026-12-23), 45 pages of books: the page of a book in chapters gave its first chapter under the
// title of the book, another one its front matter, a third the llms.txt of the site; and the pages of
// four books were refused though all their files were one book. Now a part of a book (partOfWork) is no
// file of the page, several files count as the page's when they are one work (oneWork), and a file with
// the name of the page or of the site is its own. When nothing is taken, the names of the files are
// told (Error.Files), so that the person can give the link of the one wanted.

// Kinds of a file a page links; KindPDF and KindHTML are in fetch.go.
const (
	KindEPUB Kind = "epub"
	KindDOCX Kind = "docx"
	KindTXT  Kind = "txt"
)

// fileKinds are the kinds of file taken from a page, the best for the library first: an EPUB is
// clean text, a PDF may need OCR.
var fileKinds = []Kind{KindEPUB, KindPDF, KindDOCX, KindTXT}

// maxFileTries bounds the files of a page that are tried when the first does not come.
const maxFileTries = 3

// How surely a file belongs to its page (see the top of the file).
const (
	notOwn = iota
	// ownFolder: the file is in a folder under the page (".../george-long/downloads/x.epub"). Taken
	// only for a short page: an article with its slides in a folder of its own stays the article.
	ownFolder
	// ownName: the address of the page with a format after it, or the page's id as a part.
	ownName
)

// pageFile is a link of a page to a file of a kind the library reads.
type pageFile struct {
	url  string
	kind Kind
	own  int
}

// pageFiles are the links of the page to files the library reads, on the page's own site, each once.
func pageFiles(page []byte, base *url.URL) []pageFile {
	var files []pageFile
	seen := map[string]bool{}
	z := html.NewTokenizer(bytes.NewReader(page))
	for {
		switch z.Next() {
		case html.ErrorToken:
			return files
		case html.StartTagToken, html.SelfClosingTagToken:
			tok := z.Token()
			if tok.Data != "a" && tok.Data != "link" {
				continue
			}
			var href, typ string
			for _, a := range tok.Attr {
				switch strings.ToLower(a.Key) {
				case "href":
					href = strings.TrimSpace(a.Val)
				case "type":
					typ = strings.ToLower(strings.TrimSpace(a.Val))
				}
			}
			if href == "" {
				continue
			}
			u, err := base.Parse(href)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || !sameSite(u, base) {
				continue
			}
			u.Fragment = ""
			kind := linkKind(u, typ)
			if kind == "" || seen[u.String()] {
				continue
			}
			seen[u.String()] = true
			files = append(files, pageFile{url: u.String(), kind: kind, own: ownFile(base, u)})
		}
	}
}

// sameSite: the same host, "www." aside. A file on another site is somebody else's document.
func sameSite(a, b *url.URL) bool {
	return strings.TrimPrefix(strings.ToLower(a.Hostname()), "www.") == strings.TrimPrefix(strings.ToLower(b.Hostname()), "www.")
}

// linkKind is the kind of file a link names by its type attribute or by its last part
// ("x.epub", "1342.epub.images", "x.pdf"), "" for any other link.
func linkKind(u *url.URL, typ string) Kind {
	switch typ {
	case "application/epub+zip":
		return KindEPUB
	case "application/pdf":
		return KindPDF
	}
	name := strings.ToLower(path.Base(u.Path))
	for _, k := range fileKinds {
		ext := "." + string(k)
		if strings.HasSuffix(name, ext) {
			return k
		}
	}
	// Project Gutenberg: 1342.epub.images, 1342.epub.noimages. A page that only looks so (a viewer)
	// is refused by its bytes (isKind).
	if strings.Contains(name, ".epub.") {
		return KindEPUB
	}
	return ""
}

// ownFile says how surely the file belongs to the page: the address of the page with a format
// after it (ownName), the last part of the page's path - an id of at least 4 characters - as one
// of the file's parts (ownName), or a folder under the page (ownFolder). The page's path is tried
// without its extension ("book.html" -> "book.pdf") and whole: the id of an archive.org item may
// have dots ("in.ernet.dli.2015.89021"), and its "extension" is a part of the id (review
// 2026-12-19, #33).
func ownFile(page, file *url.URL) int {
	full := strings.TrimSuffix(page.Path, "/")
	if site := plainName(siteName(page)); (full == "" || full == "/index.html") && len(site) >= 4 && plainName(fileStem(file)) == site {
		return ownName // mml-book.github.io -> /book/mml-book.pdf, eloquentjavascript.net -> /Eloquent_JavaScript.epub
	}
	return max(ownFileOf(strings.TrimSuffix(full, path.Ext(full)), file), ownFileOf(full, file))
}

// ownFileOf is ownFile for one form of the page's path.
func ownFileOf(pagePath string, file *url.URL) int {
	if pagePath == "" {
		return notOwn
	}
	if strings.HasPrefix(file.Path, pagePath) && len(file.Path) > len(pagePath) {
		switch file.Path[len(pagePath)] {
		case '.', '_', '-':
			return ownName
		case '/':
			return ownFolder
		}
	}
	// A short id ("11", "a") is a part of too many addresses to say anything.
	id := path.Base(pagePath)
	if utf8.RuneCountInString(id) < 4 {
		return notOwn
	}
	for _, part := range strings.Split(file.Path, "/") {
		if part == id {
			return ownName
		}
	}
	if fileStem(file) == id { // /the-time-machine/ -> /free-ebooks/the-time-machine.epub
		return ownName
	}
	return notOwn
}

// fileStem is the name of a linked file without its format: "35" of "35.epub3.images".
func fileStem(u *url.URL) string {
	name := path.Base(u.Path)
	lower := strings.ToLower(name)
	for _, k := range fileKinds {
		if i := strings.Index(lower, "."+string(k)); i > 0 && i < len(name) {
			return name[:i]
		}
	}
	return strings.TrimSuffix(name, path.Ext(name))
}

// siteName is the name of a site: "mml-book" of mml-book.github.io, "eloquentjavascript" of
// www.eloquentjavascript.net.
func siteName(u *url.URL) string {
	name, _, _ := strings.Cut(strings.TrimPrefix(strings.ToLower(u.Hostname()), "www."), ".")
	return name
}

// plainName keeps the letters and the digits of a name, in small letters.
func plainName(s string) string {
	return strings.Map(func(r rune) rune {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, s)
}

// partWords are the words in the name of a file that is a part of a book, or goes with it, or is a
// file of the site itself.
var partWords = map[string]bool{
	"frontmatter": true, "backmatter": true, "matter": true, "toc": true, "contents": true, "preface": true, "foreword": true,
	"cover": true, "index": true, "errata": true, "erratum": true, "sample": true, "excerpt": true, "preview": true,
	"chapter": true, "appendix": true, "slides": true, "license": true, "licence": true, "readme": true, "requirements": true,
	"robots": true, "humans": true, "llms": true, "ads": true, "flyer": true, "brochure": true, "syllabus": true,
	"съдържание": true, "предговор": true, "корица": true, "откъс": true, "глава": true, "лиценз": true,
}

// chapterName: a file named by the number of a chapter: "ch03", "lec-12".
var chapterName = regexp.MustCompile(`(?i)^(?:ch|chap|chapter|lec|lecture|part|unit|week|глава|част)[-_ .]*\d{1,3}[a-z]?$`)

// bareNumber: a number or a letter alone, "7", "A". Among other files it is a chapter; alone it may be the document.
var bareNumber = regexp.MustCompile(`^(?:\d{1,3}|\pL)$`)

// partOfWork tells whether a file is by its name a part of a book, or something beside it.
func partOfWork(f pageFile) bool {
	u, err := url.Parse(f.url)
	if err != nil {
		return true
	}
	stem := fileStem(u)
	if chapterName.MatchString(stem) {
		return true
	}
	for _, word := range strings.FieldsFunc(strings.ToLower(stem), func(r rune) bool { return !unicode.IsLetter(r) }) {
		if partWords[word] {
			return true
		}
	}
	return false
}

// oneWork gives the files when they are one work in its formats and sizes ("x.epub", "x.pdf",
// "x_small.pdf"), the plain ones first; nil when they are more works than one.
func oneWork(files []pageFile) []pageFile {
	names := make([]string, len(files))
	shortest := ""
	for i, f := range files {
		u, err := url.Parse(f.url)
		if err != nil {
			return nil
		}
		names[i] = plainName(fileStem(u))
		if i == 0 || len(names[i]) < len(shortest) {
			shortest = names[i]
		}
	}
	plain, others := []pageFile{}, []pageFile{}
	for i, f := range files {
		switch {
		case names[i] == shortest:
			plain = append(plain, f)
		case strings.HasPrefix(names[i], shortest):
			others = append(others, f)
		default:
			return nil
		}
	}
	return append(bestFirst(plain), bestFirst(others)...)
}

// bookTitle: the title of a page says that it is the page of a book.
var bookTitle = regexp.MustCompile(`(?i)(?:^|\P{L})(?:e-?book|book|textbook|handbook|книга|учебник|електронна\s+книга)(?:\P{L}|$)`)

// filesToTry are the files of a page worth taking, the best first, or nil: the page's own files; those
// in a folder under a short page, or under the page of a book, when they are one work; else the one
// work a page of a publication (citationTitle) links, or a page too short to be the article. Several
// unrelated files are not guessed between, and a part of a book is not the book.
func filesToTry(files []pageFile, title string, citationTitle, shortPage bool) []pageFile {
	var own, folder, all []pageFile
	for _, f := range files {
		if f.own == ownName {
			own = append(own, f)
			continue
		}
		if partOfWork(f) {
			continue
		}
		all = append(all, f)
		if f.own == ownFolder {
			folder = append(folder, f)
		}
	}
	try := bestFirst(own)
	if shortPage || bookTitle.MatchString(title) {
		try = append(try, oneWork(folder)...)
	}
	if len(try) == 0 && (citationTitle || shortPage) {
		try = oneWork(all)
	}
	if len(try) == 0 {
		return nil
	}
	return try[:min(len(try), maxFileTries)]
}

// maxFileNames bounds the names of the files told of a page that gave none.
const maxFileNames = 5

// fileNames are the names of the files of a page, those that look like a whole work first.
func fileNames(files []pageFile) []string {
	var whole, parts []string
	for _, f := range files {
		u, err := url.Parse(f.url)
		if err != nil {
			continue
		}
		ext := "." + string(f.kind)
		name := CutName(safeName(fileStem(u)), maxNameRunes-len(ext)) + ext
		if partOfWork(f) || bareNumber.MatchString(fileStem(u)) {
			parts = append(parts, name)
		} else {
			whole = append(whole, name)
		}
	}
	names := append(whole, parts...)
	return names[:min(len(names), maxFileNames)]
}

// bestFirst sorts files by their kind and size, the best for the library first.
func bestFirst(own []pageFile) []pageFile {
	rank := map[Kind]int{}
	for i, k := range fileKinds {
		rank[k] = i
	}
	sort.SliceStable(own, func(i, j int) bool {
		if rank[own[i].kind] != rank[own[j].kind] {
			return rank[own[i].kind] < rank[own[j].kind]
		}
		// The same text without pictures: Project Gutenberg's 1342.epub.noimages is 0.6 MB, its
		// .epub.images 24.9 MB.
		if a, b := noImages(own[i].url), noImages(own[j].url); a != b {
			return a
		}
		return len(own[i].url) < len(own[j].url) // "x.epub" before "x.kepub.epub", "x_advanced.epub"
	})
	return own
}

// linkedFile is the kind of file a link gives directly, when the library reads it: an EPUB by its bytes,
// a DOCX by its bytes and its name or type, a text by its name (".txt", ".md"). A text without such a
// name is not taken: it may be a log or data (nor is a short one, see textLength). "" for anything else.
func linkedFile(u *url.URL, contentType string, head []byte) Kind {
	name := strings.ToLower(path.Base(u.Path))
	switch {
	case isKind(KindEPUB, contentType, head):
		return KindEPUB
	case isKind(KindDOCX, contentType, head) && (strings.HasSuffix(name, ".docx") || strings.Contains(strings.ToLower(contentType), "wordprocessingml")):
		return KindDOCX
	case isPlainText(contentType, head) && (strings.Contains(name, ".txt") || strings.HasSuffix(name, ".md")):
		return KindTXT
	}
	return ""
}

// textLength reads how long a text is, up to enough characters, and gives the reader of the whole of it.
func textLength(body *bufio.Reader, enough int) (int, *bufio.Reader) {
	whole := bufio.NewReaderSize(body, enough*utf8.UTFMax)
	start, _ := whole.Peek(enough * utf8.UTFMax)
	return utf8.RuneCount(start), whole
}

// archiveItem is the page of an item of archive.org for a link into it - a page of its reader
// (/details/<id>/page/n5/mode/2up), its text (/stream/<id>/...), its folder (/download/<id>) -, "" for
// any other link and for the page of the item itself.
func archiveItem(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || !isArchiveHost(u) {
		return ""
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 2 || parts[1] == "" {
		return ""
	}
	switch {
	case parts[0] == "details" && len(parts) > 2, parts[0] == "stream", parts[0] == "embed", parts[0] == "download" && len(parts) == 2:
		return "https://archive.org/details/" + url.PathEscape(parts[1])
	}
	return ""
}

func isArchiveHost(u *url.URL) bool {
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.") == "archive.org"
}

// isCatalogPage: the page describes a book and is never its text, however long it is.
func isCatalogPage(u *url.URL) bool {
	return isArchiveHost(u) && strings.HasPrefix(u.Path, "/details/")
}

// gutenbergNumber is the number of a book of Project Gutenberg in the address of one of its files:
// /ebooks/35.epub3.images, /cache/epub/35/pg35.txt, /files/35/35-0.txt.
var gutenbergNumber = regexp.MustCompile(`^/(?:ebooks|cache/epub|files)/(\d+)[./]`)

// gutenbergPage is the page of the book a file of Project Gutenberg belongs to, "" for any other link.
func gutenbergPage(u *url.URL) string {
	m := gutenbergNumber.FindStringSubmatch(u.Path)
	if m == nil || strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.") != "gutenberg.org" {
		return ""
	}
	return "https://www.gutenberg.org/ebooks/" + m[1]
}

// noImages: the address names a version of the file without pictures.
func noImages(u string) bool {
	u = strings.ToLower(u)
	return strings.Contains(u, "noimages") || strings.Contains(u, "no-images") || strings.Contains(u, "no_images")
}

// refreshPageBytes bounds a page read for its <meta http-equiv="refresh"> (Standard Ebooks: 10 KB).
const refreshPageBytes = 256 << 10

// refreshURL is the address in the content of a refresh: "0; url=/x.epub?token=1".
var refreshURL = regexp.MustCompile(`(?i)url\s*=\s*(.+)$`)

// refreshTarget is where a page's <meta http-equiv="refresh" content="0; url=..."> sends, when it
// is on the same site; nil otherwise.
func refreshTarget(page []byte, base *url.URL) *url.URL {
	z := html.NewTokenizer(bytes.NewReader(page))
	for {
		switch z.Next() {
		case html.ErrorToken:
			return nil
		case html.StartTagToken, html.SelfClosingTagToken:
			tok := z.Token()
			if tok.Data == "body" {
				return nil
			}
			if tok.Data != "meta" {
				continue
			}
			var equiv, content string
			for _, a := range tok.Attr {
				switch strings.ToLower(a.Key) {
				case "http-equiv":
					equiv = strings.ToLower(strings.TrimSpace(a.Val))
				case "content":
					content = a.Val
				}
			}
			if equiv != "refresh" {
				continue
			}
			m := refreshURL.FindStringSubmatch(content)
			if m == nil {
				return nil
			}
			u, err := base.Parse(strings.Trim(strings.TrimSpace(m[1]), `'"`))
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || !sameSite(u, base) {
				return nil
			}
			return u
		}
	}
}

// isKind says whether the first bytes of a body are a file of the kind: a page that answers in
// place of the file (a login, a viewer) is not taken.
func isKind(kind Kind, contentType string, head []byte) bool {
	switch kind {
	case KindPDF:
		return isPDF(head)
	case KindEPUB:
		return bytes.HasPrefix(head, []byte("PK\x03\x04")) && bytes.Contains(head, []byte("application/epub+zip"))
	case KindDOCX:
		return bytes.HasPrefix(head, []byte("PK\x03\x04"))
	case KindTXT:
		return strings.HasPrefix(strings.ToLower(contentType), "text/plain") && utf8.Valid(trimPartialRune(head))
	}
	return false
}

// trimPartialRune drops the end of a head that cuts a letter in two.
func trimPartialRune(b []byte) []byte {
	for i := 0; i < utf8.UTFMax && len(b) > 0; i++ {
		if utf8.Valid(b) {
			return b
		}
		b = b[:len(b)-1]
	}
	return b
}
