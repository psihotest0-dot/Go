package codeanswers

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/textutil"
	"go-monolith/internal/webfetch"
)

const (
	// MaxAddURLs is how many links one call takes; a longer list is made in two calls.
	MaxAddURLs = 25
	// AddConcurrency is how many downloads run at once: a polite number for the sites.
	AddConcurrency = 4
)

// "За всеки линк ми кажи какво е и колко е голям" is answered by the code (2026-11-28). In the Flet
// chat of 2026-11-20 the owner asked "може първо за всеки линк да ми обясниш дали е цяла книга или
// статия и колко място ще заеме" about the sources of a document; the model went through the first
// link by hand and guessed "около 5-10 страници" without opening it. The code opens every link the
// way add_to_library would (the same fetcher, the Wayback copy as the last road), stores nothing,
// and answers with what each one is: a PDF with its size and pages, an article with its words, a
// page with only an abstract, a site that refuses programs, a document already in the library.

// maxProbeLinks is how many links one answer checks (the ones of add_to_library).
const maxProbeLinks = MaxAddURLs

// lastUserLinks are the links of the newest message of the person that has any, in their order,
// once each (by asks.URLKey), at most maxProbeLinks; and whether there were more.
func lastUserLinks(history []openai.ChatCompletionMessage) ([]string, bool) {
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Role != openai.ChatMessageRoleUser {
			continue
		}
		var links []string
		seen := map[string]bool{}
		more := false
		for _, u := range asks.URLs(history[i].Content) {
			k := asks.URLKey(u)
			if k == "" || seen[k] {
				continue
			}
			seen[k] = true
			if len(links) == maxProbeLinks {
				more = true
				continue
			}
			links = append(links, u)
		}
		if len(links) > 0 {
			return links, more
		}
	}
	return nil, false
}

// LinkProbe is what one link is.
type LinkProbe struct {
	Link  string
	Title string
	Kind  webfetch.Kind
	Bytes int64
	// Pages of a PDF (0: not known); Words of the text of a page.
	Pages, Words int
	// Archived is the day of the Wayback copy that was read, Because why the site was not.
	Archived time.Time
	Because  string
	// InLibrary is the library file with the same content, InLibraryID its id.
	InLibrary   string
	InLibraryID uuid.UUID
	// Reason is why the link gives nothing ("" when it gives a document).
	Reason string
}

// linkProber checks links without storing them (DefaultToolRegistry).
type linkProber interface {
	CanProbeLinks() bool
	ProbeLinks(ctx context.Context, userID uuid.UUID, links []string) []LinkProbe
}

// ProbeReasonWords says a reason in the person's words.
var ProbeReasonWords = map[string]string{
	string(webfetch.ReasonBlocked):      "сайтът не пуска програми (отказ 401/403)",
	string(webfetch.ReasonRateLimited):  "сайтът иска да изчакаме (429) — опитай по-късно",
	string(webfetch.ReasonNotFound):     "няма го на този адрес (404)",
	string(webfetch.ReasonUnreachable):  "сайтът не отговаря",
	string(webfetch.ReasonTimeout):      "сайтът не отговори навреме",
	string(webfetch.ReasonUnsupported):  "не е документ, който мога да прочета (PDF, EPUB, DOCX, текст или уеб страница)",
	string(webfetch.ReasonManyFiles):    "страницата води към няколко файла и не личи кой е документът — дай линка на самия файл",
	string(webfetch.ReasonAbstractOnly): "страницата има само резюме — пълният текст не е там (често е платен)",
	string(webfetch.ReasonNotPublic):    "адресът не е публичен",
	string(webfetch.ReasonBadURL):       "адресът е сбъркан",
}

// archivedReasonWords: why the site itself gave nothing, when its Wayback copy was read.
var archivedReasonWords = map[string]string{
	string(webfetch.ReasonBlocked):     "не пуска програми",
	string(webfetch.ReasonRateLimited): "иска да изчакаме",
	string(webfetch.ReasonNotFound):    "вече го няма",
	string(webfetch.ReasonUnreachable): "не отговаря",
	string(webfetch.ReasonTimeout):     "не отговори навреме",
}

// noLinksText answers the question when the person wrote no link in the conversation.
const noLinksText = "Не виждам линкове, написани в този разговор (линкове в прикачен файл не чета за това). " +
	"Постави ги в съобщение — може и много наведнъж — и ще проверя всеки: дали е PDF или статия, колко е голям и дали сайтът го дава."

// linkProbeAnswer is the answer of the code to "какво са тези линкове и колко са големи?", "" when
// the model is to answer.
func (a *Answers) linkProbeAnswer(ctx context.Context, userID uuid.UUID, message string, history []openai.ChatCompletionMessage) string {
	if !asks.AboutLinks(message) {
		return ""
	}
	prober, ok := a.Tools.(linkProber)
	if !ok || !prober.CanProbeLinks() {
		return ""
	}
	links, more := lastUserLinks(history)
	if len(links) == 0 {
		return noLinksText
	}
	// The fetcher takes at most webfetch.DefaultMaxBytes (main.go), the size too_large names.
	return linkProbeText(prober.ProbeLinks(ctx, userID, links), more, webfetch.DefaultMaxBytes)
}

// linkProbeText is the answer: a line for every link, then what can be added.
func linkProbeText(probes []LinkProbe, more bool, maxBytes int64) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Проверих линковете (%d) — нищо не е записано:\n", len(probes))
	usable, inLibrary := 0, 0
	var total int64
	for i, p := range probes {
		name := p.Title
		if name == "" {
			name = asks.HostOf(p.Link)
		}
		fmt.Fprintf(&b, "\n%d. %s — %s\n   %s\n", i+1, textutil.Fit(name, 90), probeLine(p, maxBytes), asks.ShortURL(p.Link))
		switch {
		case p.Reason != "":
		case p.InLibrary != "":
			inLibrary++
		default:
			usable++
			total += p.Bytes
		}
	}
	if more {
		fmt.Fprintf(&b, "\nПроверих първите %d; за останалите ги прати в отделно съобщение.\n", maxProbeLinks)
	}
	b.WriteString("\n")
	switch {
	case usable > 0:
		fmt.Fprintf(&b, "Могат да се добавят в библиотеката: %d (общо ≈ %s).", usable, SizeWords(total))
		if inLibrary > 0 {
			fmt.Fprintf(&b, " Вече са там: %d.", inLibrary)
		}
		b.WriteString(" Ако искаш, кажи „добави ги в библиотеката“.")
	case inLibrary > 0:
		b.WriteString("Нищо ново за добавяне: тези, които се отварят, вече са в библиотеката.")
	default:
		b.WriteString("Нито един не дава документ, който мога да добавя.")
	}
	return b.String()
}

// probeLine is what one link is, in the person's words.
func probeLine(p LinkProbe, maxBytes int64) string {
	if p.Reason != "" {
		if p.Reason == string(webfetch.ReasonTooLarge) {
			return fmt.Sprintf("по-голям от %s — не мога да го сваля", SizeWords(maxBytes))
		}
		if words, ok := ProbeReasonWords[p.Reason]; ok {
			return words
		}
		return "не се отваря"
	}
	var line string
	switch p.Kind {
	case webfetch.KindPDF:
		line = "PDF, " + SizeWords(p.Bytes)
		if p.Pages > 0 {
			line += fmt.Sprintf(", %d %s", p.Pages, plural(p.Pages, "страница", "страници"))
		}
		if p.Pages >= 150 {
			line += " — по-скоро книга"
		}
	case webfetch.KindEPUB:
		line = "електронна книга (EPUB), " + SizeWords(p.Bytes)
	case webfetch.KindDOCX, webfetch.KindTXT:
		line = strings.ToUpper(string(p.Kind)) + " файл, " + SizeWords(p.Bytes)
	default:
		line = "статия (уеб страница)"
		if p.Words > 0 {
			line += fmt.Sprintf(", ≈ %s думи", thousands(roundWords(p.Words)))
		}
	}
	if !p.Archived.IsZero() {
		why := archivedReasonWords[p.Because]
		if why == "" {
			why = "не го дава"
		}
		line += fmt.Sprintf("; сайтът %s, затова прочетох копието от %s в Wayback Machine", why, p.Archived.Format("02.01.2006"))
	}
	if p.InLibrary != "" {
		line += "; вече е в библиотеката като „" + p.InLibrary + "“"
	}
	return line
}

// SizeWords is a size the way a person reads it: "850 KB", "2,3 MB".
func SizeWords(n int64) string {
	if n < 1<<20 {
		return fmt.Sprintf("%d KB", max(1, (n+512)>>10))
	}
	return strings.Replace(fmt.Sprintf("%.1f MB", float64(n)/(1<<20)), ".", ",", 1)
}

// roundWords: a count of a page's words is rough (the menus count too), so it is said in hundreds.
func roundWords(n int) int {
	if n < 1000 {
		return n
	}
	return (n + 50) / 100 * 100
}

// thousands writes 6200 as "6 200".
func thousands(n int) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + " " + s[i:]
	}
	return s
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
