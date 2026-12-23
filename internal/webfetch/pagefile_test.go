package webfetch

import (
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// epubBytes start the way an EPUB does: a zip whose first entry is "mimetype".
const epubBytes = "PK\x03\x04\x14\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x14\x00\x00\x00\x14\x00\x00\x00\x08\x00\x00\x00mimetypeapplication/epub+zip and the rest of the book"

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	require.NoError(t, err)
	return u
}

func links(hrefs ...string) string {
	var b strings.Builder
	for _, h := range hrefs {
		b.WriteString(`<a href="` + h + `">x</a> `)
	}
	return b.String()
}

// The pages of measurements\p61_2026-12-05, cut to their links: which file is taken.
func TestTheFileOfAPageIsItsOwn(t *testing.T) {
	cases := []struct {
		name, page, body string
		citation, short  bool
		want             []string // the files tried, in order; nil: none
	}{
		{"Читанка, a book: its own EPUB, not the text's", "https://chitanka.info/book/12100-staeno-zlo",
			links("/book/12100-staeno-zlo.fb2.zip", "/book/12100-staeno-zlo.pdf", "/book/12100-staeno-zlo.epub", "/book/12100-staeno-zlo.mobi",
				"/text/52880-staeno-zlo.epub", "/text/52880-staeno-zlo.pdf"), false, true,
			[]string{"https://chitanka.info/book/12100-staeno-zlo.epub", "https://chitanka.info/book/12100-staeno-zlo.pdf"}},
		{"Project Gutenberg: the EPUB by its type, the one without pictures first", "https://www.gutenberg.org/ebooks/1342",
			`<a href="/ebooks/1342.epub.images" type="application/epub+zip">e</a><a href="/ebooks/1342.epub.noimages" type="application/epub+zip">e</a><a href="/cache/epub/1342/pg1342-h.zip">z</a>`,
			false, true, []string{"https://www.gutenberg.org/ebooks/1342.epub.noimages", "https://www.gutenberg.org/ebooks/1342.epub.images"}},
		{"Project Gutenberg without the type: the EPUB by its name", "https://www.gutenberg.org/ebooks/11",
			links("/ebooks/11.epub.noimages", "/ebooks/11.html.images"), false, true, []string{"https://www.gutenberg.org/ebooks/11.epub.noimages"}},
		{"Standard Ebooks: the plain EPUB in the folder of a short page", "https://standardebooks.org/ebooks/marcus-aurelius/meditations/george-long",
			links("/ebooks/marcus-aurelius/meditations/george-long/downloads/m_advanced.epub", "/ebooks/marcus-aurelius/meditations/george-long/downloads/m.kepub.epub",
				"/ebooks/marcus-aurelius/meditations/george-long/downloads/m.epub"), false, true,
			[]string{"https://standardebooks.org/ebooks/marcus-aurelius/meditations/george-long/downloads/m.epub",
				"https://standardebooks.org/ebooks/marcus-aurelius/meditations/george-long/downloads/m.kepub.epub",
				"https://standardebooks.org/ebooks/marcus-aurelius/meditations/george-long/downloads/m_advanced.epub"}},
		{"archive.org: the item's id in the path; a viewer is not a file", "https://archive.org/details/originofspecies00darwuoft",
			links("https://archive.org/download/originofspecies00darwuoft/originofspecies00darwuoft_bw.pdf",
				"https://archive.org/download/originofspecies00darwuoft/originofspecies00darwuoft_abbyy.gz",
				"https://archive.org/download/originofspecies00darwuoft/originofspecies00darwuoft.epub",
				"https://archive.org/stream/originofspecies00darwuoft/originofspecies00darwuoft_djvu.txt"), false, false,
			[]string{"https://archive.org/download/originofspecies00darwuoft/originofspecies00darwuoft.epub",
				"https://archive.org/download/originofspecies00darwuoft/originofspecies00darwuoft_bw.pdf",
				"https://archive.org/stream/originofspecies00darwuoft/originofspecies00darwuoft_djvu.txt"}},
		{"archive.org: an id with dots is whole, its last part no extension (review 2026-12-19, #33)",
			"https://archive.org/details/in.example.dli.2015.12345",
			links("https://archive.org/download/in.example.dli.2015.12345/12345.pdf",
				"https://archive.org/download/in.example.dli.2015.12345/12345_djvu.txt",
				"https://archive.org/download/other.item.2015.99999/99999.pdf"), false, false,
			[]string{"https://archive.org/download/in.example.dli.2015.12345/12345.pdf",
				"https://archive.org/download/in.example.dli.2015.12345/12345_djvu.txt"}},
		{"BIS: the single PDF of a page of a publication", "https://www.bis.org/publ/work1000.htm",
			links("/publications/working-paper-1000-dollar-beta.pdf"), true, false,
			[]string{"https://www.bis.org/publications/working-paper-1000-dollar-beta.pdf"}},
		{"the single PDF of a long page that is not a publication stays a link", "https://blog.example.org/2026/notes",
			links("/files/slides.pdf"), false, false, nil},
		{"a long article does not give the slides in its folder", "https://blog.example.org/post/overnight-returns",
			links("/post/overnight-returns/slides.pdf"), false, false, nil},
		{"the front page of a library: many books, no guess", "https://chitanka.info/",
			links("/book/1-a.epub", "/book/2-b.epub", "/book/3-c.pdf"), false, false, nil},
		{"a short page of many unrelated documents: no guess", "https://ocw.example.edu/course/notes",
			links("/files/lec1.pdf", "/files/lec2.pdf"), false, true, nil},
		{"a short id says nothing: /list/12 and /12/report.pdf", "https://site.example.org/list/12",
			links("/12/report.pdf", "/files/x.pdf"), false, true, nil},
		{"a file of another site is not the page's", "https://www.example.org/book/77-x",
			links("https://mirror.example.net/book/77-x.epub"), false, true, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			files := pageFiles([]byte(page("", c.body)), mustURL(t, c.page))
			var got []string
			for _, f := range filesToTry(files, "", c.citation, c.short) {
				got = append(got, f.url)
			}
			assert.Equal(t, c.want, got)
		})
	}
}

// P190, the pages of books of 2026-12-23: a part of a book is not the book, one book in several files is.
func TestTheBookOfAPageIsNoPartOfIt(t *testing.T) {
	const site = "https://books.example.org"
	cases := []struct {
		name, page, title string
		links             []string
		short             bool
		want              []string // the last parts of the files tried
	}{
		{"a book in chapters: none of them is the book", site + "/slp/", "Speech and Language Processing", []string{"1.pdf", "2.pdf", "10.pdf", "A.pdf", "ed3book_aug26.pdf", "slides/intro_26aug.pdf"}, true, nil},
		{"only the front matter", site + "/", "Deep Learning", []string{"front_matter.pdf"}, true, nil},
		{"only a chapter to try", site + "/x/handbook", "A Handbook", []string{"/files/chapter-3.pdf"}, true, nil},
		{"the file of the site for programs", site + "/books/6586", "Sport", []string{"/llms.txt"}, true, nil},
		{"one book in two formats and two sizes", site + "/abc/", "ABC of Go", []string{"/dl/abc-of-go_small.pdf", "/dl/abc-of-go.pdf", "/dl/abc-of-go.epub"}, true, []string{"abc-of-go.epub", "abc-of-go.pdf", "abc-of-go_small.pdf"}},
		{"the exercises in a better format are not the book", site + "/abc/", "ABC of Go", []string{"/dl/abc-exercises.epub", "/dl/abc.pdf"}, true, []string{"abc.pdf", "abc-exercises.epub"}},
		{"two books", site + "/abc/", "Books", []string{"/dl/one-book.pdf", "/dl/other-book.pdf"}, true, nil},
		{"the name of the site", "https://mml-book.github.example/", "MML", []string{"book/mml-book.pdf", "book/additional/integration-methods.pdf", "book/mml-book_printed.pdf"}, true, []string{"mml-book.pdf"}},
		{"the name of the site is said only on its first page", "https://mml-book.github.example/blog", "MML", []string{"/book/mml-book.pdf", "/book/other.pdf"}, true, nil},
		{"a short name of a site is met by chance", "https://ab.example/", "Notes", []string{"/x/ab.pdf", "/y/other.pdf"}, true, nil},
		{"chapters by their short names", site + "/course/", "A Course", []string{"ch1.pdf", "ch10.pdf", "ch12a.pdf"}, true, nil},
		{"the name of the page", "https://www.planet.example/the-time-machine/", "The Time Machine", []string{"/free-ebooks/the-time-machine.epub", "/free-ebooks/1984.epub", "/free-ebooks/the-time-machine.pdf"}, true, []string{"the-time-machine.epub", "the-time-machine.pdf"}},
		{"the long page of a book with its file in the folder", site + "/PythonBook/", "Free Python Programming Book", []string{"/PythonBook/PythonNotes.pdf"}, false, []string{"PythonNotes.pdf"}},
		{"a long page that speaks of facebook is no page of a book", site + "/post/", "What Facebook knows", []string{"/post/data.pdf"}, false, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			files := pageFiles([]byte(page("", links(c.links...))), mustURL(t, c.page))
			var got []string
			for _, f := range filesToTry(files, c.title, false, c.short) {
				got = append(got, path.Base(f.url))
			}
			assert.Equal(t, c.want, got)
		})
	}
}

// The names of the files that were not taken are told, the ones that look like a whole work first.
func TestAPageOfManyFilesTellsTheirNames(t *testing.T) {
	srv := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, page("<title>Speech</title>", "<p>Chapters.</p>"+links("1.pdf", "2.pdf", "3.pdf", "4.pdf", "5.pdf", "A%20book%3Cb%3E_aug26.pdf")))
	})

	_, err := fetch(t, newTestFetcher(Options{}), srv.URL+"/slp/")

	var refused *Error
	require.ErrorAs(t, err, &refused)
	assert.Equal(t, ReasonManyFiles, refused.Reason)
	assert.Equal(t, []string{"A book_b_aug26.pdf", "1.pdf", "2.pdf", "3.pdf", "4.pdf"}, refused.Files)
	assert.Contains(t, refused.Detail, "6 files")
	assert.Contains(t, refused.Detail, "A book_b_aug26.pdf")
}

// A link of the file itself: an EPUB was "neither a PDF nor a web page".
func TestTheFileItselfIsTaken(t *testing.T) {
	docx := "PK\x03\x04[Content_Types].xml and the rest"
	cases := []struct {
		name, path, contentType, body string
		kind                          Kind
		file                          string
	}{
		{"an EPUB", "/files/The%20Time%20Machine.epub", "application/epub+zip", epubBytes, KindEPUB, "The Time Machine.epub"},
		{"an EPUB with a wrong type", "/files/a.epub?x=1", "application/octet-stream", epubBytes, KindEPUB, "a.epub"},
		{"an EPUB with more after its name", "/ebooks/35.epub3.images", "application/epub+zip", epubBytes, KindEPUB, "35.epub"},
		{"a DOCX", "/files/plan.docx", "application/octet-stream", docx, KindDOCX, "plan.docx"},
		{"a text", "/files/35.txt.utf-8", "text/plain; charset=utf-8", strings.Repeat("Пътешественикът ", 2000), KindTXT, "35.txt"},
		{"a short text is no book", "/files/robots.txt", "text/plain", "User-agent: *", "", ""},
		{"a Markdown text keeps its headings", "/raw/README.md", "text/plain", "# Title\n" + article(30), KindTXT, "README.md"},
		{"a zip is no document", "/files/data.zip", "application/zip", docx, "", ""},
		{"a text with no name of a text: a log, data", "/api/export", "text/plain", strings.Repeat("1;2;3\n", 2000), "", ""},
		{"a page called .txt is a page", "/files/a.txt", "text/html", page("<title>T</title>", "<p>short</p>"), "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := serve(t, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", c.contentType)
				_, _ = io.WriteString(w, c.body)
			})
			doc, err := fetch(t, newTestFetcher(Options{}), srv.URL+c.path)
			if c.kind == "" {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			defer doc.Close()
			body, _ := io.ReadAll(doc.Body)
			assert.Equal(t, []string{string(c.kind), c.file, c.body}, []string{string(doc.Kind), doc.Name, string(body)})
		})
	}
}

// answerWith is a network in which every address is one page.
type answerWith string

func (a answerWith) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/html; charset=utf-8"}},
		Body: io.NopCloser(strings.NewReader(string(a))), Request: r}, nil
}

// The title of a file of Project Gutenberg is on the page of its book; the link has only a number.
func TestTheNumberOfABookGetsItsTitle(t *testing.T) {
	for link, want := range map[string]string{
		"https://www.gutenberg.org/ebooks/35.epub3.images":       "https://www.gutenberg.org/ebooks/35",
		"https://gutenberg.org/cache/epub/35/pg35.txt":           "https://www.gutenberg.org/ebooks/35",
		"https://www.gutenberg.org/files/35/35-0.txt":            "https://www.gutenberg.org/ebooks/35",
		"https://www.gutenberg.org/ebooks/author/30":             "",
		"https://books.example.org/ebooks/35.epub":               "",
		"https://arxiv.org/pdf/1706.03762":                       "https://arxiv.org/abs/1706.03762",
		"https://www.gutenberg.org/ebooks/search/?query=machine": "",
	} {
		assert.Equal(t, want, numberedPage(mustURL(t, link)), link)
	}

	f := newTestFetcher(Options{})
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ebooks/35" {
			_, _ = io.WriteString(w, page("<title>The Time Machine by H. G. Wells | Project Gutenberg</title>", ""))
			return
		}
		_, _ = io.WriteString(w, epubBytes)
	})
	f.paperPage = func(u *url.URL) string {
		if u.Path != "/ebooks/35.epub3.images" {
			return ""
		}
		return srv.URL + "/ebooks/35"
	}
	f.titled = func(*url.URL) bool { return true }
	doc, err := fetch(t, f, srv.URL+"/ebooks/35.epub3.images")
	require.NoError(t, err)
	defer doc.Close()
	assert.Equal(t, "The Time Machine by H. G. Wells  Project Gutenberg.epub", doc.Name)
	assert.Equal(t, "The Time Machine by H. G. Wells | Project Gutenberg", doc.Title)
}

// A link into an item of archive.org is the page of the item: the reader gave its metadata as the book.
func TestALinkIntoAnItemOfTheArchive(t *testing.T) {
	const item = "https://archive.org/details/timemachine00well"
	for link, want := range map[string]string{
		item + "/page/n5/mode/2up": item,
		"https://archive.org/stream/timemachine00well/timemachine00well_djvu.txt": item,
		"https://www.archive.org/embed/timemachine00well":                         item,
		"https://archive.org/download/timemachine00well/":                         item,
		"https://archive.org/download/timemachine00well/timemachine00well.pdf":    "",
		item:                             "",
		"https://archive.org/details/":   "",
		"https://archive.org/search?q=a": "",
		"https://web.archive.org/details/x/page/n5":     "",
		"https://books.example.org/details/x/page/n5/a": "",
	} {
		assert.Equal(t, want, archiveItem(link), link)
	}
	// However long the page of an item is, it is not the book, unless a file of it is.
	for _, c := range []struct {
		body string
		want Reason
	}{{"<p>" + article(60) + "</p>", ReasonAbstractOnly}, {"<p>" + article(60) + "</p>" + links("/download/x/one.pdf", "/download/x/two.pdf"), ReasonManyFiles}} {
		f := newTestFetcher(Options{})
		f.client.Transport = answerWith(page("<title>The Time Machine</title>", c.body))
		_, err := fetch(t, f, item)
		assert.Equal(t, c.want, reasonOf(t, err))
	}

	assert.True(t, isCatalogPage(mustURL(t, item)))
	assert.False(t, isCatalogPage(mustURL(t, "https://archive.org/about/")))
	assert.False(t, isCatalogPage(mustURL(t, "https://books.example.org/details/x")))
}

func TestIsKindLooksAtTheBytes(t *testing.T) {
	assert.True(t, isKind(KindEPUB, "application/epub+zip", []byte(epubBytes)))
	assert.False(t, isKind(KindEPUB, "text/html", []byte("<!doctype html><title>Log in</title>")), "a login page in place of the book")
	assert.False(t, isKind(KindEPUB, "application/zip", []byte("PK\x03\x04 a plain zip")), "a zip that is not an EPUB")
	assert.True(t, isKind(KindPDF, "", []byte(pdfBytes)))
	assert.True(t, isKind(KindDOCX, "", []byte("PK\x03\x04[Content_Types].xml")))
	assert.True(t, isKind(KindTXT, "text/plain; charset=utf-8", []byte("Под игото\xd0")), "a letter cut by the head is not a fault")
	assert.False(t, isKind(KindTXT, "text/html", []byte("<html>")), "a viewer of the text")
}

// The page of a book in an online library gives its EPUB, named by the page's title.
func TestABookPageGivesItsOwnEPUB(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/book/12100-staeno-zlo", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, page("<title>Стаено зло</title>", "<p>Анотация.</p>"+links("/book/12100-staeno-zlo.pdf", "/book/12100-staeno-zlo.epub")))
	})
	mux.HandleFunc("/book/12100-staeno-zlo.epub", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/epub+zip")
		_, _ = io.WriteString(w, epubBytes)
	})
	srv := serve(t, mux.ServeHTTP)

	doc, err := fetch(t, newTestFetcher(Options{}), srv.URL+"/book/12100-staeno-zlo")

	require.NoError(t, err)
	defer doc.Close()
	assert.Equal(t, KindEPUB, doc.Kind)
	assert.Equal(t, "Стаено зло.epub", doc.Name)
	assert.Equal(t, "Стаено зло", doc.Title)
	body, _ := io.ReadAll(doc.Body)
	assert.Equal(t, epubBytes, string(body))
}

// Standard Ebooks: the link of the EPUB answers with "your download has started" and a refresh to
// the file with a token; the refresh is followed once, on the same site only.
func TestADownloadPageIsFollowedToTheFile(t *testing.T) {
	var served atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/ebooks/m/george-long", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, page("<title>Meditations</title>", "<p>A book.</p>"+links("/ebooks/m/george-long/downloads/m.epub")))
	})
	mux.HandleFunc("/ebooks/m/george-long/downloads/m.epub", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("download-token") == "" {
			w.Header().Set("Content-Type", "application/xhtml+xml; charset=utf-8")
			_, _ = io.WriteString(w, page(`<title>Your Download Has Started!</title><meta http-equiv="refresh" content="0; URL='/ebooks/m/george-long/downloads/m.epub?download-token=1'" />`, "<p>Thanks</p>"))
			return
		}
		served.Add(1)
		_, _ = io.WriteString(w, epubBytes)
	})
	srv := serve(t, mux.ServeHTTP)

	doc, err := fetch(t, newTestFetcher(Options{}), srv.URL+"/ebooks/m/george-long")

	require.NoError(t, err)
	defer doc.Close()
	assert.Equal(t, KindEPUB, doc.Kind)
	assert.EqualValues(t, 1, served.Load())
}

func TestARefreshIsFollowedOnlyOnItsSiteAndOnlyOnce(t *testing.T) {
	base := mustURL(t, "https://standardebooks.org/x/downloads/m.epub")
	assert.Equal(t, "https://standardebooks.org/x/downloads/m.epub?t=1", refreshTarget([]byte(page(`<meta http-equiv="Refresh" content="0;url=/x/downloads/m.epub?t=1">`, "")), base).String())
	assert.Nil(t, refreshTarget([]byte(page(`<meta http-equiv="refresh" content="0; url=https://evil.example/m.epub">`, "")), base), "another site")
	assert.Nil(t, refreshTarget([]byte(page(`<meta http-equiv="refresh" content="5">`, "")), base), "a reload of the same page")
	assert.Nil(t, refreshTarget([]byte(page("", `<meta http-equiv="refresh" content="0; url=/y.epub">`)), base), "only the head counts")

	// A refresh that leads to another refresh is not followed a second time.
	mux := http.NewServeMux()
	mux.HandleFunc("/book/9-loop", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, page("<title>Loop</title>", "<p>A book.</p>"+links("/book/9-loop.epub")))
	})
	var asked atomic.Int32
	mux.HandleFunc("/book/9-loop.epub", func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		_, _ = io.WriteString(w, page(`<meta http-equiv="refresh" content="0; url=/book/9-loop.epub?again=1">`, ""))
	})
	srv := serve(t, mux.ServeHTTP)

	_, err := fetch(t, newTestFetcher(Options{}), srv.URL+"/book/9-loop")

	require.Error(t, err)
	assert.EqualValues(t, 2, asked.Load(), "the file and one refresh")
}

// An own file that answers with something else (a login page) is passed over for the next one.
func TestAnOwnFileThatIsNotOneGivesTheNext(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/ebooks/77", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, page("<title>A Book</title>", links("/ebooks/77.epub", "/ebooks/77.pdf")))
	})
	mux.HandleFunc("/ebooks/77.epub", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, page("<title>Log in</title>", "<form>password</form>"))
	})
	mux.HandleFunc("/ebooks/77.pdf", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, pdfBytes) })
	srv := serve(t, mux.ServeHTTP)

	doc, err := fetch(t, newTestFetcher(Options{}), srv.URL+"/ebooks/77")

	require.NoError(t, err)
	defer doc.Close()
	assert.Equal(t, KindPDF, doc.Kind)
	assert.Equal(t, "A Book.pdf", doc.Name)
}

// A long page with its own file (Читанка, the page of a text) gives the file: the page shows only
// the start of the text.
func TestALongPageWithItsOwnFileGivesTheFile(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/text/1-pod-igoto", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, page("<title>Под игото</title>", "<p>"+article(30)+"</p>"+links("/text/1-pod-igoto.epub")))
	})
	mux.HandleFunc("/text/1-pod-igoto.epub", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, epubBytes) })
	srv := serve(t, mux.ServeHTTP)

	doc, err := fetch(t, newTestFetcher(Options{}), srv.URL+"/text/1-pod-igoto")

	require.NoError(t, err)
	defer doc.Close()
	assert.Equal(t, KindEPUB, doc.Kind)
}

// A long article with a link to some document stays the article.
func TestALongArticleWithALinkStaysTheArticle(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/blog/notes", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, page("<title>Notes</title>", "<p>"+article(30)+"</p>"+links("/files/data.pdf")))
	})
	mux.HandleFunc("/files/data.pdf", func(w http.ResponseWriter, _ *http.Request) {
		t.Error("the PDF of somebody else's link is not taken")
	})
	srv := serve(t, mux.ServeHTTP)

	doc, err := fetch(t, newTestFetcher(Options{}), srv.URL+"/blog/notes")

	require.NoError(t, err)
	defer doc.Close()
	assert.Equal(t, KindHTML, doc.Kind)
}

// A short page of several documents, none its own, is refused with how many there are.
func TestAShortPageOfManyDocumentsSaysHowMany(t *testing.T) {
	srv := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, page("<title>Course</title>", "<p>Lectures.</p>"+links("/files/lec1.pdf", "/files/lec2.pdf", "/files/lec3.epub")))
	})

	_, err := fetch(t, newTestFetcher(Options{}), srv.URL+"/course/notes")

	require.Error(t, err)
	assert.Equal(t, ReasonManyFiles, reasonOf(t, err))
	assert.Contains(t, err.Error(), "which of its 3 files is the document: lec1.pdf, lec2.pdf, lec3.epub")
}

// The copy of a book page in the Wayback Machine gives the copy of its EPUB, never the site.
func TestTheCopyOfABookPageGivesTheCopyOfItsFile(t *testing.T) {
	link := "https://books.example.org/book/12100-staeno-zlo"
	epub := "https://books.example.org/book/12100-staeno-zlo.epub"
	w := &fakeWayback{
		copies: map[string]string{link: "20261112204431"},
		pages: map[string]string{
			"20261112204431id_/" + link: page("<title>Стаено зло</title>", "<p>Анотация.</p>"+links("/book/12100-staeno-zlo.epub")),
			"20261112204431id_/" + epub: epubBytes,
		},
	}
	f := newTestFetcher(Options{WaybackURL: w.serve(t)})

	doc, err := archived(t, f, link)

	require.NoError(t, err)
	defer doc.Close()
	assert.Equal(t, KindEPUB, doc.Kind)
	assert.Equal(t, []string{"/cdx/search/cdx", "/web/20261112204431id_/" + link, "/web/20261112204431id_/" + epub}, w.asked)
}
