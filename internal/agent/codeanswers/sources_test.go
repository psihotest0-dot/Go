package codeanswers

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/scholar"
)

func TestAsksToFindSources(t *testing.T) {
	for _, m := range []string{
		"опитай от раздел 11 да потърсиш в интернет дали някой от източнижите може да се извлече", // the Flet chat of 2026-11-21, word for word
		"намери в интернет източниците от списъка и ги свали",
		"find the sources of these references on the internet",
	} {
		assert.True(t, asksToFindSources(m), m)
	}
	for _, m := range []string{
		"мислех че се подразбираше да започнеш..,започни търсенето на първият източник", // one source
		"намери в интернет статии за OCR и направи справочник във файл",                 // a research (research.go)
		"какви източници има за стоицизма в книгите ми",                                 // nothing to look for
	} {
		assert.False(t, asksToFindSources(m), m)
	}
}

// The words only let the message through to the model (P190, 2026-12-23).
func TestMayAskForSources(t *testing.T) {
	for _, m := range []string{
		"опитай от раздел 11 да потърсиш в интернет дали някой от източнижите може да се извлече",
		"провери кои от тези статии ги има безплатно",
		"виж дали може да се свали нещо от литературата накрая",
		"дай да видим кои от книгите в списъка можем да намерим",
		"find the free ones of these references",
	} {
		assert.True(t, mayAskForSources(m, false), m)
	}
	for _, m := range []string{"изтегли тези, които са достъпни", "търси ги едно по едно и ми кажи кои стават"} {
		assert.True(t, mayAskForSources(m, true), m)
		assert.False(t, mayAskForSources(m, false), "only pointed at, and the list is in a file: "+m)
	}
	for _, m := range []string{"как си днес", "преведи ми заглавията", "https://a.example/references.pdf", "коя статия да прочета първо"} {
		assert.False(t, mayAskForSources(m, true), m)
	}
}

func TestTheListOfADocumentIsAfterItsHeading(t *testing.T) {
	list := "- Walker, M. (2017). Why We Sleep. New York: Scribner.\n- Irwin, M. R. (2015). Why sleep is important. Annual Review, 66, 143."
	doc := "# Сън\nЗа това писа „Сънят и паметта“ (Diekelmann, 2010).\n\n## 5. Използвана литература\n" + list
	assert.Equal(t, "\n"+list, referencesPart(doc))
	assert.Equal(t, "\n"+list, referencesPart("Sources\nнищо\nReferences:\n"+list), "the last heading")
	none := "# Сън\n" + list + "\n\nReferences\nняма"
	assert.Equal(t, none, referencesPart(none), "nothing follows the heading")
	assert.Equal(t, list, referencesPart(list))
}

// A section the message names, and a count that is none (review 2026-12-19, #25).
func TestTheSectionAMessageNames(t *testing.T) {
	section := func(m string) string {
		if s := sectionNumber.FindStringSubmatch(m); s != nil {
			return s[1] + s[2]
		}
		return ""
	}
	for m, want := range map[string]string{
		"опитай от раздел 11 да потърсиш в интернет":  "11",
		"потърси справките от 11-източници":           "11",
		"намери статиите от 11. Справки":              "11",
		"от 11-ти раздел потърси източниците":         "11",
		"от 11 раздел потърси източниците":            "11",
		"потърси тези 5 източника в интернет":         "",
		"намери 3 справки от списъка":                 "",
		"намери в интернет източниците от списъка":    "",
		"потърси 12 източника, ето ги:\n1. A (2019).": "",
	} {
		assert.Equal(t, want, section(m), m)
	}
}

// Lines of a list of references as the owner pasted one on 2026-11-20 (public papers).
const referenceLines = `Lou, Polk, Skouras, [A Tug of War: Overnight Versus Intraday Expected Returns](https://researchonline.lse.ac.uk/id/eprint/87481) (JFE 2019).
- Ang, Hodrick, Xing, Zhang; Bali, Cakici, Whitelaw, [Maxing out](https://econpapers.repec.org/RePEc:eee:jfinec:v:99:y:2011:i:2:p:427-446) (JFE 2011).
- Bajgrowicz, Scaillet, [Technical trading revisited](https://a.example/Bajgrowicz_Scaillet.pdf) (JFE 2012); Sullivan, Timmermann, White (1999).
- Daniel, Moskowitz, [Momentum Crashes](https://www.nber.org/papers/w20439); George, Hwang (2004) за 52-седмичния връх.`

func TestParseReferences(t *testing.T) {
	refs := parseReferences("Ето ги:\n" + referenceLines + "\nКажи ми, ако нещо липсва.")
	var names []string
	for _, r := range refs {
		names = append(names, r.Title+"|"+r.Year+"|"+r.Link)
	}
	assert.Equal(t, []string{
		"A Tug of War: Overnight Versus Intraday Expected Returns|2019|https://researchonline.lse.ac.uk/id/eprint/87481",
		"||",
		"Maxing out|2011|https://econpapers.repec.org/RePEc:eee:jfinec:v:99:y:2011:i:2:p:427-446",
		"Technical trading revisited|2012|https://a.example/Bajgrowicz_Scaillet.pdf",
		"|1999|",
		"Momentum Crashes||https://www.nber.org/papers/w20439",
		"|2004|",
	}, names)
	assert.Equal(t, "Ang, Hodrick, Xing, Zhang", refs[1].Text)
	assert.Equal(t, "Sullivan Timmermann White 1999 pdf", referenceQuery(refs[4]))
	assert.Equal(t, "George Hwang 2004 pdf", referenceQuery(refs[6]))
	assert.Equal(t, "Maxing out Bali pdf", referenceQuery(refs[2]))
	assert.Equal(t, "Ang Hodrick Xing Zhang pdf", referenceQuery(refs[1]))
	assert.Equal(t, "Momentum Crashes (Daniel)", referenceName(refs[5]))
	assert.Empty(t, parseReferences("Здравей, как си днес? Аз съм добре."), "prose is no list")
}

func TestFullTextLink(t *testing.T) {
	assert.Equal(t, "https://a.example/p.pdf", fullTextLink("https://a.example/p.pdf"))
	assert.Equal(t, "https://arxiv.org/pdf/2512.23847", fullTextLink("https://arxiv.org/abs/2512.23847"))
	assert.Equal(t, "https://b.example/download/pdf/123", fullTextLink("https://b.example/download/pdf/123"))
	assert.Equal(t, "https://c.example/thesis.pdf", fullTextLink("https://c.example/thesis.pdf#31#45#31"), "the mark of a passage is no part of the page")
	assert.Equal(t, "https://pmc.ncbi.nlm.nih.gov/articles/PMC2890316/", fullTextLink("https://www.ncbi.nlm.nih.gov/pmc/articles/PMC2890316/#1"))
	for _, l := range []string{
		"https://econpapers.repec.org/paper/x.pdf",  // a page of an abstract
		"https://papers.ssrn.com/sol3/Delivery.pdf", // refuses programs
		"https://www.nber.org/papers/w20439",        // the page of a paper, not its text
		"http://localhost/p.pdf",                    // not public
	} {
		assert.Empty(t, fullTextLink(l), l)
	}
}

func TestPickFullTextTakesAPDFOfTheSameWork(t *testing.T) {
	ref := Reference{Title: "Momentum Crashes", Text: "Daniel, Moskowitz, Momentum Crashes", Link: "https://www.nber.org/papers/w20439"}
	hits := []WebHit{
		{Title: "Momentum Crashes | NBER", Link: "https://www.nber.org/papers/w20439"},
		{Title: "Value and momentum everywhere", Link: "https://c.example/value.pdf"},
		{Title: "Momentum crashes - Kent Daniel", Link: "https://d.example/papers/momentum-crashes.pdf"},
	}
	assert.Equal(t, "https://d.example/papers/momentum-crashes.pdf", pickFullText(hits, ref))
	// The search of 2026-11-28: passages from inside works that cite the reference are not it.
	byName := Reference{Text: "George, Hwang (2004) за 52-седмичния връх", Year: "2004"}
	assert.Empty(t, pickFullText([]WebHit{
		{Title: "George and Hwang (2004) also suggest that since the returns on the 52-week strategy", Link: "https://g.example/FulltextThesis.pdf#31#45#31"},
	}, byName), "without a title nothing can be told from a thesis that cites it")
	vol := Reference{Title: "On the Performance of Volatility-Managed Portfolios", Text: "Cederburg, O'Doherty, Wang, Yan"}
	assert.Equal(t, "https://h.example/docs/b37.pdf", pickFullText([]WebHit{
		{Title: "Panel B reports the performance in-sample and net of transaction costs of volatility-managed portfolios", Link: "https://i.example/DeMiguel.pdf#2#9#2"},
		{Title: "On the performance of volatility-managed portfolios", Link: "https://h.example/docs/b37.pdf#1#7#1"},
	}, vol))
	mclean := Reference{Title: "Does Academic Research Destroy Stock Return Predictability?"}
	assert.Empty(t, pickFullText([]WebHit{
		{Title: "Do Cross-Sectional Predictors Contain Systematic Information?", Link: "https://h.example/docs/ec3.pdf",
			Text: "McLean and Pontiff (2016) show that academic research destroys stock return predictability"},
	}, mclean), "another paper, though its text names the reference")
	assert.True(t, matchesReference(WebHit{Title: "Maxing out: Stocks as lotteries and the cross-section of expected returns"}, Reference{Title: "Maxing out"}),
		"a list may cut the title")
	assert.False(t, matchesReference(WebHit{Title: "Momentum everywhere"}, Reference{Title: "Momentum"}), "one word is no title to begin with")
}

func TestSectionOf(t *testing.T) {
	doc := "# Ревю\n\n## 10. Изводи\nтекст\n## 11. Източници\n- A, [X](https://a.example/x) (2019).\n- B, C (2004).\n## 12. Бележки\nдруго\n"
	part, ok := sectionOf(doc, "11")
	require.True(t, ok)
	assert.Equal(t, "- A, [X](https://a.example/x) (2019).\n- B, C (2004).\n", part)

	plain := "10. Изводи\nтекст\n11-източници\n1. A, [X](https://a.example/x) (2019).\n2. B, C (2004).\n12. Бележки\nдруго"
	part, ok = sectionOf(plain, "11")
	require.True(t, ok)
	assert.Equal(t, "1. A, [X](https://a.example/x) (2019).\n2. B, C (2004).\n", part)

	_, ok = sectionOf(doc, "7")
	assert.False(t, ok)
}

func TestTheCatalogueTakesTheWorkOfTheReferenceAndItsFreeCopies(t *testing.T) {
	works := []scholar.Work{
		{Title: "Maxed Out?", Year: 2014, Surnames: []string{"Crandall"}, PDFs: []string{"https://x.example/maxed.pdf"}},
		{Title: "Day Trading for a Living?", Year: 2019, Surnames: []string{"Chague", "De-Losso", "Giovannetti"}, Open: true},
		{Title: "Day trading for a living? Fernando", Year: 2019, Surnames: []string{"Chague", "De-Losso"},
			PDFs: []string{"https://doi.org/10.1/x", "https://repec.example/47WP.pdf#2", "https://onlinelibrary.wiley.com/doi/pdfdirect/1", "https://b.example/47WP.pdf"}},
	}
	day := Reference{Title: "Day Trading for a Living?", Text: "Chague, De-Losso, Giovannetti, Day Trading for a Living?"}
	f := scholarPDFs(works, day)
	assert.Equal(t, "Day Trading for a Living?", f.Title)
	assert.Equal(t, []string{"https://repec.example/47WP.pdf", "https://b.example/47WP.pdf"}, f.PDFs,
		"the copies of another record of the same work; no DOI, no Wiley, no fragment")
	assert.True(t, f.Open)

	// PubMed Central gives a program the page of an article, not its PDF (P190).
	f = scholarPDFs([]scholar.Work{{Title: "Overnight therapy?", Open: true, PDFs: []string{"https://pmc.ncbi.nlm.nih.gov/articles/PMC2890316/pdf/nihms206917.pdf"},
		Pages: []string{"https://europepmc.org/articles/pmc2890316", "https://doi.org/10.1037/a0016570", "https://www.ncbi.nlm.nih.gov/pmc/articles/3880190"}}}, Reference{Title: "Overnight therapy?"})
	assert.Equal(t, []string{"https://pmc.ncbi.nlm.nih.gov/articles/PMC2890316/", "https://pmc.ncbi.nlm.nih.gov/articles/PMC3880190/"}, f.PDFs, "each once; another page is no text")

	other := Reference{Title: "Day Trading for a Living?", Text: "Aziz, Day Trading for a Living?"}
	assert.Equal(t, scholarFind{}, scholarPDFs(works, other), "the same title by another author is another work")

	cederburg := Reference{Title: "On the Performance of Volatility-Managed Portfolios", Text: "Cederburg, O'Doherty, Wang, Yan"}
	f = scholarPDFs([]scholar.Work{{Title: "On the performance of volatility-managed portfolios", Year: 2020,
		Surnames: []string{"Cederburg", "O’Doherty", "Wang"}}}, cederburg)
	assert.Equal(t, "On the performance of volatility-managed portfolios", f.Title, "the work is known")
	assert.Empty(t, f.PDFs, "but it has no free copy")
	assert.False(t, f.Open, "and none anywhere")

	george := Reference{Text: "George, Hwang (2004) за 52-седмичния връх", Year: "2004"}
	f = scholarPDFs([]scholar.Work{
		{Title: "Inverse modeling using multi-block PLS", Year: 2004, Surnames: []string{"Hwang", "Stephanopoulos"}},
		{Title: "The 52‐Week High and Momentum Investing", Year: 2004, Surnames: []string{"GEORGE", "Hwang"}},
	}, george)
	assert.Equal(t, "The 52‐Week High and Momentum Investing", f.Title, "names only: all of them, and the year")
	f = scholarPDFs([]scholar.Work{{Title: "The 52‐Week High and Momentum Investing", Year: 2009, Surnames: []string{"George", "Hwang"}}}, george)
	assert.Empty(t, f.Title, "another year is another work")
}

type ownLinksWork struct{}

func (ownLinksWork) CanProbeLinks() bool { return true }
func (ownLinksWork) ProbeLinks(_ context.Context, _ uuid.UUID, links []string) []LinkProbe {
	out := make([]LinkProbe, len(links))
	for i, l := range links {
		out[i].Link = l
	}
	return out
}

type searchFindsNothing struct{}

func (searchFindsNothing) CanResearch() bool                                   { return true }
func (searchFindsNothing) SearchWeb(context.Context, string) ([]WebHit, error) { return nil, nil }

// The sources of a list: only those looked for are counted (a working link of the person's is not).
func TestTheSearchesForSourcesAreCounted(t *testing.T) {
	refs := []Reference{
		{Title: "A Tug of War", Link: "https://a.example/paper.pdf"},
		{Title: "Maxing out"},
		{Title: "Data-Snooping"},
	}
	var said []string
	a := &Answers{Say: func(_ context.Context, status string) { said = append(said, status) }}

	finds := a.findSources(context.Background(), uuid.New(), refs, ownLinksWork{}, searchFindsNothing{}, nil)

	require.Len(t, finds, 3)
	assert.Equal(t, []string{"Търся източниците: 0 от 2…", "Търся източниците: 1 от 2…", "Търся източниците: 2 от 2…"}, said)

	said = nil
	a.findSources(context.Background(), uuid.New(), refs[:1], ownLinksWork{}, searchFindsNothing{}, nil)
	assert.Empty(t, said, "nothing to look for, nothing to count")

	finds = (&Answers{}).findSources(context.Background(), uuid.New(), refs, ownLinksWork{}, searchFindsNothing{}, nil)
	assert.Len(t, finds, 3, "with nobody to tell the work is the same")
}
