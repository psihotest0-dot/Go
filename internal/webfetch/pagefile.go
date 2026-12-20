package webfetch

import (
	"bytes"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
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
	return notOwn
}

// filesToTry are the files of a page worth taking, the best first, or nil: the page's own files;
// else the single file of a page of a publication (citationTitle), or of a page too short to be
// the article. Several unrelated files are not guessed between.
func filesToTry(files []pageFile, citationTitle, shortPage bool) []pageFile {
	var own []pageFile
	for _, f := range files {
		if f.own == ownName || (f.own == ownFolder && shortPage) {
			own = append(own, f)
		}
	}
	if len(own) == 0 {
		if len(files) == 1 && (citationTitle || shortPage) {
			return files
		}
		return nil
	}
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
	if len(own) > maxFileTries {
		own = own[:maxFileTries]
	}
	return own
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
