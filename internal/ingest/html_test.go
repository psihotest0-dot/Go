package ingest

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func extractPage(t *testing.T, page string) string {
	t.Helper()
	text, err := NewHTMLExtractor().Extract(context.Background(), strings.NewReader(page))
	require.NoError(t, err)
	return text
}

// The article of 2026-11-28 had the site's menu and mission before it and an archive by months
// after it; the notes made of it started with the bank's mission.
var siteWithArticle = `<html><head><title>The Disappearing Overnight Drift - Liberty Street Economics</title></head><body>
<header class="site-header"><a href="/">Museum &amp; Visits</a> <a href="/">Careers</a></header>
<nav><ul><li>About the New York Fed</li><li>Governance</li></ul></nav>
<div class="mega-menu"><p>At the New York Fed, our mission is to make the U.S. economy stronger.</p></div>
<div role="navigation">Data &amp; Statistics</div>
<main>
<article>
<header><h1>The Disappearing Overnight Drift</h1><p>Nina Boyarchenko, Lars C. Larsen, and Paul Whelan</p></header>
<p>` + articleBody + `</p>
<aside class="sidebar"><p>How big is the drift? A side note of the article.</p></aside>
<div class="sidebar"><p>A second side note, in a div.</p></div>
<div class="share-buttons">Share on X</div>
<div role="search">Search the blog</div>
<span aria-hidden="true">Hidden icon text</span>
</article>
</main>
<aside class="widget"><p>Archive: October 2012 September 2012</p></aside>
<footer><p>Terms of Use Privacy Site Map</p></footer>
<div class="cookie-banner" hidden>We use cookies</div>
</body></html>`

var articleBody = strings.Repeat("In a 2021 Liberty Street Economics post we showed that returns accrue overnight. ", 40)

func TestAWebPageGivesItsArticleWithoutTheSite(t *testing.T) {
	text := extractPage(t, siteWithArticle)

	assert.True(t, strings.HasPrefix(text, "The Disappearing Overnight Drift - Liberty Street Economics"), "the title of the page first:\n%s", text[:200])
	assert.Contains(t, text, "Nina Boyarchenko", "the header of the article is its own")
	assert.Contains(t, text, "returns accrue overnight")
	assert.Contains(t, text, "How big is the drift?", "a side note inside the article is the article's")
	assert.Contains(t, text, "A second side note, in a div.")
	for _, chrome := range []string{"Museum", "About the New York Fed", "our mission", "Data & Statistics", "Archive", "Terms of Use", "cookies", "Share on X", "Search the blog", "Hidden icon text"} {
		assert.NotContains(t, text, chrome)
	}
}

func TestAPageWithoutAMainRegionLosesOnlyItsChrome(t *testing.T) {
	page := `<html><body><nav>Home Essays</nav><div id="toc">Contents</div>
<table><tr><td><p>July 2023</p><p>If you collected lists of techniques for doing great work...</p></td></tr></table>
<footer>Copyright</footer></body></html>`
	text := extractPage(t, page)
	assert.Contains(t, text, "July 2023")
	assert.Contains(t, text, "techniques for doing great work")
	assert.NotContains(t, text, "Home Essays")
	assert.NotContains(t, text, "Contents")
	assert.NotContains(t, text, "Copyright")
}

// A small <article> in a long page is one teaser of a list, not the page's article.
func TestASmallArticleInALongPageIsNotTakenForThePage(t *testing.T) {
	page := `<html><body><div><p>` + articleBody + `</p></div><article><p>A teaser of another post.</p></article></body></html>`
	text := extractPage(t, page)
	assert.Contains(t, text, "returns accrue overnight")
	assert.Contains(t, text, "A teaser of another post.")
}

func TestTheWholePageTextKeepsTheSite(t *testing.T) {
	text, err := PageText(context.Background(), strings.NewReader(siteWithArticle))
	require.NoError(t, err)
	for _, s := range []string{"Museum", "our mission", "returns accrue overnight", "Terms of Use"} {
		assert.Contains(t, text, s, "the check for an abstract counts all of it")
	}
}

// A chapter of a book keeps its <header>: there it is the title of the chapter.
func TestAChapterOfABookKeepsItsHeaderAndAside(t *testing.T) {
	tb := newTextBuilder()
	chapter := `<html><body><header><h1>Chapter One</h1></header><aside><p>An epigraph.</p></aside><nav>Contents</nav><p>It was a dark night.</p></body></html>`
	require.NoError(t, writeHTMLText(context.Background(), strings.NewReader(chapter), tb, nil))
	text := tb.String()
	assert.Contains(t, text, "Chapter One")
	assert.Contains(t, text, "An epigraph.")
	assert.Contains(t, text, "It was a dark night.")
}

// A hidden element with no end tag (the checkbox of a menu made of CSS, a hidden icon) hides only
// itself: the text after it was lost (review 2026-12-19, #1).
func TestAHiddenVoidElementHidesOnlyItself(t *testing.T) {
	for _, void := range []string{`<input type="checkbox" id="nav-toggle" hidden>`, `<img src="icon.svg" aria-hidden="true">`, `<hr hidden>`} {
		page := `<html><body>` + void + `<main><article><p>` + articleBody + `</p>` + void + `<p>The last paragraph.</p></article></main></body></html>`
		text := extractPage(t, page)
		assert.Contains(t, text, "returns accrue overnight", void)
		assert.Contains(t, text, "The last paragraph.", void)
	}
}

// A wrapper of the layout whose class names a side bar holds the article too (review 2026-12-19, #8).
func TestALayoutWrapperWithASidebarNameKeepsTheArticle(t *testing.T) {
	for _, class := range []string{"content-sidebar-wrap", "page-with-sidebar", "has-sidebar", "site-inner content-sidebar-container"} {
		page := `<html><body><nav>Home</nav><div class="` + class + `"><main class="content"><article><p>` + articleBody +
			`</p></article></main><aside class="sidebar">Popular posts</aside></div><footer>Copyright</footer></body></html>`
		text := extractPage(t, page)
		assert.Contains(t, text, "returns accrue overnight", class)
		assert.NotContains(t, text, "Copyright", class)
	}
	for _, name := range []string{"sidebar", "sidebar-wrap", "site-footer", "cookie-consent-container", "main-nav", "footer-push-wrapper"} {
		assert.False(t, layoutName(name), name)
	}
}

func TestNestedChromeAndNestedMainAreCountedRight(t *testing.T) {
	page := `<html><body><div class="nav"><div><div>Menu item</div></div><p>still menu</p></div>
<main><div><main><p>` + articleBody + `</p></main></div><p>After the inner main.</p></main>
<p>Outside the main.</p></body></html>`
	text := extractPage(t, page)
	assert.NotContains(t, text, "Menu item")
	assert.NotContains(t, text, "still menu", "the nested divs of a menu are all skipped")
	assert.Contains(t, text, "After the inner main.", "the main region ends where its own tag ends")
	assert.NotContains(t, text, "Outside the main.")
}

func chapterText(t *testing.T, chapter string) string {
	t.Helper()
	tb := newTextBuilder()
	require.NoError(t, writeHTMLText(context.Background(), strings.NewReader(chapter), tb, nil))
	return strings.TrimSpace(tb.String())
}

// In the XHTML of a book "<title/>" is the whole element. The tokenizer takes what follows it for the text of
// the title, up to an end tag that never comes: the chapter went into the library with its tags.
func TestAnEmptyElementOfAChapterDoesNotSwallowIt(t *testing.T) {
	for _, empty := range []string{`<title/>`, `<script src="a.js"/>`, `<style/>`, `<title></title>`, `<iframe src="x"/>`} {
		text := chapterText(t, `<html xmlns="http://www.w3.org/1999/xhtml"><head>`+empty+`</head><body><h1>Глава 1</h1><p>Беше <b>тъмна</b> нощ.</p></body></html>`)
		assert.Equal(t, "Глава 1\n\nБеше тъмна нощ.", text, empty)
	}
	// What is not empty is skipped as before.
	assert.Equal(t, "Текст", chapterText(t, `<html><head><script>var a = "<p>код</p>";</script><style>p{}</style></head><body><p>Текст</p></body></html>`))
}

// A tag inside a word does not cut it, and none stands between a word and its comma.
func TestATagInsideAWordDoesNotCutIt(t *testing.T) {
	for chapter, want := range map[string]string{
		`<p><span class="cap">В</span>ече <b>знаеше</b>, че</p>`:            "Вече знаеше, че",
		`<p><span>ня</span><span>кой</span> <i>друг</i> <i>път</i></p>`:     "някой друг път",
		`<p><span>Coding and Decoding</span><span>Signals</span></p>`:       "Coding and Decoding Signals",
		`<p>H<sub>2</sub>O и дума<sup>1</sup>, после</p>`:                   "H2O и дума 1, после",
		"<p>един\n<em>два</em>\n три<br/>четири</p><p>пет</p>":              "един два три\nчетири\n\nпет",
		`<table><tr><td>ток</td><td>47,18</td></tr></table>`:                "ток 47,18",
		`<p>виж<!-- бележка -->те <a href="#1">Math</a><a>CrossRef</a></p>`: "вижте Math CrossRef",
	} {
		assert.Equal(t, want, chapterText(t, chapter), chapter)
	}

	// On a page the style alone may set two elements apart; only what plainly goes on is joined.
	for page, want := range map[string]string{
		`<p><span>В</span>ече <a>тук</a>, <a>Начало</a><a>контакти</a></p>`:            "Вече тук, Начало контакти",
		`<p><span>Публикувано</span>12.12.2026<span>Автор</span><span>Иван</span></p>`: "Публикувано 12.12.2026 Автор Иван",
	} {
		assert.Equal(t, want, extractPage(t, `<html><body>`+page+`</body></html>`), page)
	}
}
