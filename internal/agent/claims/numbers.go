package claims

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Numbers of an answer from the internet that the internet did not give (P179, package Б, 2026-12-22):
// asked what a ticket costs, with results that name no price, the model said "около 12 евро" 3 times of
// 3; a bitcoin "102 400 долара", a train "на всеки 30 минути". What is looked for are the numbers a
// person acts on: a sum of money, an hour, how often a thing goes, degrees, a percent, a telephone. Counts,
// years and durations are let be: the model tells of the subject in its own words too.

// Evidence is what the numbers of an answer may come from.
type Evidence struct {
	// Results are the texts the tools of the turn returned: any number in them counts.
	Results string
	// Context is the rest of what the model read (the conversation, the memories, the notes): a number
	// counts only as the same kind of thing, or the "12" of a rule of the prompt would back "12 евро".
	Context string
	// Passages are what the books gave. Eight of them hold some number of any size, so here too it counts only
	// as the same kind: the 80 of a table of minutes became "печи на 80 градуса" (2027-01-02).
	Passages string
}

// numberKind is what a number in an answer stands for: a sum, a percent, degrees, an hour, how often
// something is done or a phone.
type numberKind int

const (
	money numberKind = iota
	percent
	degrees
	hour
	often
	phone
)

const (
	// oneNumber is a number as people write it: "91 234,56", "91,234.56", "577.026", "29,90".
	oneNumber = `\d{1,3}(?:[\s\x{00a0}\x{202f}'’.,]\d{3})+(?:[.,]\d{1,2})?|\d+(?:[.,]\d+)?`
	// scaleWord makes it thousands or millions.
	scaleWord = `(?:хил(?:яди|\.)?|милион(?:а|и)?|млн\.?|милиард(?:а|и)?|млрд\.?|трилион(?:а|и)?|трлн\.?|thousand|million(?:en|s)?|[btm]n|billion|trillion|tausend|mio\.?|milliarden?|mrd\.?|[kmbt])`
	// monthName is a month in the three languages of the results.
	monthName = `(?:януари|февруари|март|април|май|юни|юли|август|септември|октомври|ноември|декември|` +
		`jan(?:uar)?y?|feb(?:ruar)?y?|märz|mar(?:ch)?|apr(?:il)?|mai|may|jun[ie]?|jul[iy]?|aug(?:ust)?|sep(?:t(?:ember)?)?|o[ck]t(?:ober)?|nov(?:ember)?|de[cz](?:ember)?)(?:\.|[^\p{L}]|$)`
	// rangeSign joins the two ends of "12–15 евро", "между 12 и 15 евро", "от 13,90 на 14,60 евро".
	rangeSign = `\s*(?:-|–|—|до|и|или|на|to|bis|and)\s*[-−–]?`
)

func numberWith(before, after string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)` + before + `(?:(` + oneNumber + `)` + `(?:\s*(` + scaleWord + `))?` + rangeSign + `)?` +
		`(` + oneNumber + `)(?:\s*(` + scaleWord + `)(?:\s+(?:от|of))?)?` + after)
}

var (
	moneyAfter = numberWith(``, `\s*(?:€|\$|£|(?:евро|лев|лева|лв|долар\p{L}*|паунд\p{L}*|цент(?:а|ове)?|стотинк\p{L}*|euros?|eur|usd|bgn|gbp|dollars?|pounds?|cents?)(?:[^\p{L}]|$))`)
	// moneyBefore: "$599.99", "€ 27", "EUR 12".
	moneyBefore = numberWith(`(?:€|\$|£|(?:^|[^\p{L}])(?:eur|usd|bgn|gbp))\s*`, ``)
	percentOf   = numberWith(``, `\s*(?:%|(?:процент\p{L}*|на\s+сто|percent|prozent)(?:[^\p{L}]|$))`)
	degreesOf   = numberWith(``, `\s*(?:°|º|градус\p{L}*)`)

	// clockTime: "20:15", "20.15 ч.", "20.15 Uhr".
	clockTime = regexp.MustCompile(`(?i)(?:^|[^\d.,:])(\d{1,2})(?::(\d{2})|\.(\d{2})\s*(?:ч\.|ч(?:[^\p{L}]|$)|час|uhr))(?:[^\d:]|$)`)
	// clockHour: "в 20 часа", "до 21 ч.", "от 10 до 20 часа"; "до 2 часа" is how long.
	clockHour = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:в|към|от|до|след)\s+(?:(\d{1,2})(?:\s*(?:до|-|–|и)\s*))?(\d{1,2})\s*(?:часа|часът|ч\.|ч(?:[^\p{L}]|$))`)
	// clockAny is an hour of a result, in any of its forms.
	clockAny = regexp.MustCompile(`(\d{1,2})[:.](\d{2})`)
	// hoursPm: a text that counts the hours to twelve; hoursAway: one that gives them for another zone.
	hoursPm   = regexp.MustCompile(`(?i)\d\s*[ap]\.?m(?:[^\p{L}]|$)`)
	hoursAway = regexp.MustCompile(`(?:^|[^\p{L}])(?:ET|EST|EDT|PT|PST|PDT|CT|GMT|UTC|BST|EET|МСК)(?:[^\p{L}]|$)`)

	// howOften: "на всеки 30 минути", "every 20 minutes".
	howOften = regexp.MustCompile(`(?i)(?:на\s+всеки|през(?:\s+всеки)?|every|alle)\s+(?:(\d{1,3})\s*(?:-|–|—|до|или|to|bis)\s*)?(\d{1,3})\s*((?:мин|min|час|hour|stund)\p{L}*)`)
	// everyHour and everyHalf are the same without a number.
	everyHour = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:stündlich|hourly|every\s+hour|jede\s+stunde|(?:на\s+)?всеки\s+час)`)
	everyHalf = regexp.MustCompile(`(?i)halbstündlich|half[\s-]?hour|halbe\s+stunde|половин\s+час`)

	// ownExample: "напр. 0,5%" is an example of the answer, not what a book says.
	ownExample = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:напр\.|например|да речем|e\.g\.)[\s,:]+(?:` + oneNumber + `)`)
	// formula is a piece of LaTeX: the "0.9$" of "$\beta_1 = 0.9$" is no money.
	formula = regexp.MustCompile(`\$[^$\n]*\\[^$\n]*\$|\$\s*\p{L}\w*(?:\s*\([^$\n)]*\))?\s*[=<>≈][^$\n]*\$`)
	// dateOrLink: the numbers of a date and of an address back nothing: with "2026-12-21" next to
	// every result any "12 евро" would be founded.
	dateOrLink = regexp.MustCompile(`(?i)https?://[^\s"<>]+|\d{4}-\d{2}-\d{2}|\d{1,2}[./]\d{1,2}[./]\d{4}|` +
		`\d{1,2}\.?\s+` + monthName + `(?:,?\s*\d{4})?|` + monthName + `\s*\d{1,2}(?:st|nd|rd|th)?(?:,?\s+\d{4})?(?:[^\d]|$)`)

	// phoneNumber begins with "+" or 0 and has at least seven digits.
	phoneNumber = regexp.MustCompile(`(?:\+|(?:^|[^\d.,:])0)\d[\d\s/()\x{00a0}–-]{4,}\d`)
	digitsOnly  = regexp.MustCompile(`\D+`)
	fahrenheit  = regexp.MustCompile(`(?i)°\s*F|fahrenheit`)

	anyNumber = regexp.MustCompile(`(?i)(` + oneNumber + `)(?:\s*(` + scaleWord + `)(?:[^\p{L}]|$))?`)
)

// said is one number of an answer.
type said struct {
	kind   numberKind
	text   string
	values []float64
	hour   int
	minute int
}

// Checked are the sums of money, the hours, the degrees, the percents and the telephones of an answer, as it
// writes them.
type Checked struct {
	// Held are in what the model read: as they are, rounded, or counted from others the answer names ("два
	// билета по 14 са 28 евро"). Unfounded are nowhere there.
	Held, Unfounded []string
	// Others are the numbers of the results of the same kinds as the unfounded ones, as the results write
	// them: what the answer could have said instead.
	Others []string
}

// Numbers looks for the numbers of an answer in what the model read.
func Numbers(answer string, from Evidence) Checked {
	var out Checked
	answer = formula.ReplaceAllString(answer, " ")
	if from.Passages != "" {
		answer = ownExample.ReplaceAllString(answer, " ")
	}
	numbers := saidNumbers(answer)
	if len(numbers) == 0 {
		return out
	}
	passages := saidNumbers(from.Passages)
	results, context := valuesOf(dateOrLink.ReplaceAllString(from.Results, " ")), saidNumbers(from.Context)
	var founded []float64
	var left []said
	add := func(to *[]string, text string) {
		if !slices.Contains(*to, text) {
			*to = append(*to, text)
		}
	}
	for _, n := range numbers {
		if n.kind == money && slices.Contains(n.values, 1) {
			continue // "0,92 евро за 1 долар": the measure of a rate
		}
		if n.founded(from.Results, results) || slices.ContainsFunc(context, n.same) || slices.ContainsFunc(passages, n.same) ||
			n.converted(passages, from.Passages) {
			founded = append(founded, n.values...)
			add(&out.Held, n.text)
		} else {
			left = append(left, n)
		}
	}
	var missed []numberKind
	own := valuesOf(dateOrLink.ReplaceAllString(answer, " "))
	for _, n := range left {
		if (n.kind == money || n.kind == percent) && slices.ContainsFunc(n.values, func(v float64) bool { return counted(n.kind, v, founded, own) }) {
			add(&out.Held, n.text)
		} else {
			add(&out.Unfounded, n.text)
			missed = append(missed, n.kind)
		}
	}
	// One end of "30–50 евро" may be there and the other not.
	out.Held = slices.DeleteFunc(out.Held, func(text string) bool { return slices.Contains(out.Unfounded, text) })
	if len(missed) > 0 {
		for _, n := range saidNumbers(from.Results) {
			if slices.Contains(missed, n.kind) {
				add(&out.Others, n.text)
			}
		}
	}
	return out
}

// saidNumbers are the numbers of a text by kind.
func saidNumbers(text string) []said {
	var out []said
	add := func(kind numberKind, words *regexp.Regexp) {
		for _, at := range words.FindAllStringSubmatchIndex(text, -1) {
			whole := strings.TrimSpace(strings.TrimRight(text[at[0]:at[1]], " \n,;:!?)("))
			if !strings.HasSuffix(whole, "лв.") {
				whole = strings.TrimRight(whole, ".")
			}
			for _, g := range [][2]int{{1, 2}, {3, 4}} {
				if at[2*g[0]] < 0 {
					continue
				}
				number, scale := text[at[2*g[0]]:at[2*g[0]+1]], ""
				if at[2*g[1]] >= 0 {
					scale = text[at[2*g[1]]:at[2*g[1]+1]]
				} else if g[0] == 1 && at[8] >= 0 {
					scale = text[at[8]:at[9]] // "от 2 до 3 милиона"
				}
				out = append(out, said{kind: kind, text: whole, values: scaled(number, scale)})
			}
		}
	}
	add(money, moneyAfter)
	add(money, moneyBefore)
	add(percent, percentOf)
	add(degrees, degreesOf)
	atHour := func(words, h, m string) {
		hh, _ := strconv.Atoi(h)
		mm, _ := strconv.Atoi(m)
		if hh <= 24 && mm < 60 {
			out = append(out, said{kind: hour, text: words, hour: hh % 24, minute: mm})
		}
	}
	for _, m := range clockTime.FindAllStringSubmatch(text, -1) {
		if m[2] != "" {
			atHour(m[1]+":"+m[2], m[1], m[2])
		} else {
			atHour(m[1]+"."+m[3], m[1], m[3])
		}
	}
	for _, m := range clockHour.FindAllStringSubmatch(text, -1) {
		last, _ := strconv.Atoi(m[2])
		if m[1] == "" && last < 7 {
			continue // "след 2 часа", "до 3 часа"
		}
		if m[1] != "" {
			atHour(m[1]+" часа", m[1], "0")
		}
		atHour(m[2]+" часа", m[2], "0")
	}
	for _, m := range howOften.FindAllStringSubmatch(text, -1) {
		times := 1.0
		if u := strings.ToLower(m[3]); !strings.HasPrefix(u, "мин") && !strings.HasPrefix(u, "min") {
			times = 60
		}
		for _, number := range m[1:3] {
			if v, err := strconv.ParseFloat(number, 64); err == nil {
				out = append(out, said{kind: often, text: strings.TrimSpace(m[0]), values: []float64{v * times}})
			}
		}
	}
	for _, p := range phoneNumber.FindAllString(text, -1) {
		p = strings.TrimLeft(p, " (\n\u00a0")
		if len(digitsOnly.ReplaceAllString(p, "")) >= 7 {
			out = append(out, said{kind: phone, text: strings.TrimSpace(p)})
		}
	}
	return out
}

// founded tells whether the results hold the number.
func (n said) founded(results string, values []float64) bool {
	switch n.kind {
	case phone:
		all, own := digitsOnly.ReplaceAllString(results, ""), digitsOnly.ReplaceAllString(n.text, "")
		return strings.Contains(all, strings.TrimLeft(strings.TrimPrefix(own, "49"), "0"))
	case hour:
		return n.hourIn(results, values)
	case often:
		return slices.ContainsFunc(n.values, func(v float64) bool { return oftenIn(v, results, values) })
	}
	for _, v := range n.values {
		if slices.ContainsFunc(values, func(e float64) bool { return near(v, e) }) {
			return true
		}
		if n.kind == degrees && fahrenheit.MatchString(results) && slices.ContainsFunc(values, func(e float64) bool { return near(v, math.Abs(e-32)*5/9) }) {
			return true
		}
	}
	return false
}

// hourIn tells whether the results hold the hour: "20:15", "20.15 Uhr", "8:15 PM", and for a whole one
// the number alone ("9–18 Uhr").
func (n said) hourIn(results string, values []float64) bool {
	away := hoursAway.MatchString(results)
	fits := func(h, m int) bool {
		return m == n.minute && (h%24 == n.hour || h%12 == n.hour%12 && (hoursPm.MatchString(results) || n.hour < 12) || away)
	}
	for _, m := range clockAny.FindAllStringSubmatch(results, -1) {
		h, _ := strconv.Atoi(m[1])
		mm, _ := strconv.Atoi(m[2])
		if h <= 24 && mm < 60 && fits(h, mm) {
			return true
		}
	}
	return slices.ContainsFunc(values, func(v float64) bool {
		return v <= 24 && v == math.Trunc(v) && (!away || hoursPm.MatchString(results)) && fits(int(v), 0)
	})
}

// oftenIn tells whether the results say that a thing goes every so many minutes, in a number, in a word
// ("stündlich") or by their hours (06:15, 07:15).
func oftenIn(minutes float64, results string, values []float64) bool {
	if slices.Contains(values, minutes) || minutes >= 60 && slices.Contains(values, minutes/60) ||
		minutes == 60 && everyHour.MatchString(results) || minutes == 30 && everyHalf.MatchString(results) {
		return true
	}
	var at []float64
	for _, m := range clockAny.FindAllStringSubmatch(results, -1) {
		h, _ := strconv.Atoi(m[1])
		mm, _ := strconv.Atoi(m[2])
		at = append(at, float64(h*60+mm))
	}
	for i := 1; i < len(at); i++ {
		if at[i]-at[i-1] == minutes {
			return true
		}
	}
	return false
}

// same tells whether another text says the same thing: the same kind and the same number.
func (n said) same(o said) bool {
	switch {
	case n.kind != o.kind:
		return false
	case n.kind == hour:
		return n.hour == o.hour && n.minute == o.minute
	case n.kind == phone:
		return digitsOnly.ReplaceAllString(n.text, "") == digitsOnly.ReplaceAllString(o.text, "")
	}
	return slices.ContainsFunc(n.values, func(v float64) bool {
		return slices.ContainsFunc(o.values, func(e float64) bool { return near(v, e) })
	})
}

// converted tells whether the passages say the number in another measure: degrees of Fahrenheit, a percent
// as a share of one (0.05).
func (n said) converted(passages []said, text string) bool {
	switch {
	case n.kind == degrees && fahrenheit.MatchString(text):
		return slices.ContainsFunc(passages, func(p said) bool {
			return p.kind == degrees && slices.ContainsFunc(p.values, func(e float64) bool { return near(n.values[0], math.Abs(e-32)*5/9) })
		})
	case n.kind == percent:
		return slices.ContainsFunc(valuesOf(text), func(e float64) bool { return e < 1 && math.Abs(n.values[0]-100*e) < 1e-6 })
	}
	return false
}

// valuesOf are all the numbers of a text, in all their readings.
func valuesOf(text string) []float64 {
	var out []float64
	for _, m := range anyNumber.FindAllStringSubmatch(text, -1) {
		out = append(out, scaled(m[1], "")...)
		if m[2] != "" {
			out = append(out, scaled(m[1], m[2])...)
		}
	}
	return out
}

// scaled are what a written number may be, with its "хиляди" or "милиона": "577.026" is 577026 in German
// and 577.026 in English.
func scaled(number, scale string) []float64 {
	number = strings.NewReplacer(" ", "", "\u00a0", "", "\u202f", "", "'", "", "’", "").Replace(number)
	var out []float64
	add := func(s string) {
		if v, err := strconv.ParseFloat(s, 64); err == nil && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	last := strings.LastIndexAny(number, ".,")
	if last < 0 {
		add(number)
	} else {
		whole := strings.NewReplacer(".", "", ",", "").Replace(number[:last])
		if len(number)-last-1 == 3 {
			add(whole + number[last+1:])
		}
		add(whole + "." + number[last+1:])
	}
	for i := range out {
		out[i] *= scaleOf(scale)
	}
	return out
}

func scaleOf(word string) float64 {
	word = strings.ToLower(word)
	switch {
	case word == "":
		return 1
	case strings.HasPrefix(word, "трил"), strings.HasPrefix(word, "трлн"), strings.HasPrefix(word, "trillion"), word == "tn", word == "t":
		return 1e12
	case strings.HasPrefix(word, "милиард"), strings.HasPrefix(word, "млрд"), strings.HasPrefix(word, "billion"), word == "bn", word == "b",
		strings.HasPrefix(word, "milliard"), strings.HasPrefix(word, "mrd"):
		return 1e9
	case strings.HasPrefix(word, "мил"), strings.HasPrefix(word, "млн"), strings.HasPrefix(word, "mi"), word == "mn", word == "m":
		return 1e6
	}
	return 1e3
}

// near tells whether v is e, or e rounded: "91 200" for 91 234.56, "4 градуса" for 4.6, "2 500" for 2 530.
func near(v, e float64) bool {
	diff := math.Abs(v - e)
	switch {
	case diff < 1e-9:
		return true
	case v < 100:
		return v == math.Trunc(v) && diff < 1 || diff <= 0.0101
	case v == math.Trunc(v) && roundTo(v, 2) == v:
		return diff <= 0.05*e
	}
	return diff <= 0.01*e
}

// roundTo is v with only its first digits kept.
func roundTo(v float64, digits int) float64 {
	unit := math.Pow(10, math.Floor(math.Log10(v))-float64(digits)+1)
	return math.Round(v/unit) * unit
}

// levaInEuro is the fixed rate the lev had to the euro.
const levaInEuro = 1.95583

// counted tells whether v is counted from numbers that are founded: so many times one of them (own are
// the numbers of the answer: "при 160 часа са 2336 евро"), a sum or a difference of two such ("двама по 18
// и дете за 13 са 49"), a part in percents of one or between two, the same in leva.
func counted(kind numberKind, v float64, founded, own []float64) bool {
	is := func(e float64) bool { return math.Abs(v-e) <= max(0.0101, 0.002*e) }
	var terms []float64
	for _, f := range founded {
		if is(f*levaInEuro) || is(f/levaInEuro) {
			return true
		}
		for k := 1.0; k <= 12; k++ {
			if k > 1 && is(k*f) {
				return true
			}
			if k <= 4 {
				terms = append(terms, k*f)
			}
		}
		for _, p := range own {
			if p > 1 && p != v && f > 1 && f != v && (is(f*p) || is(f/p) || is(f*p/100) || is(f*(1-p/100)) || is(f*(1+p/100))) {
				return true
			}
		}
	}
	for i, a := range terms {
		for _, b := range terms[i:] {
			if is(a+b) || a != b && is(math.Abs(a-b)) {
				return true
			}
			if kind == percent && a > 0 && b > 0 && a != b && (near(v, math.Abs(a/b-1)*100) || near(v, math.Abs(b/a-1)*100)) {
				return true
			}
		}
	}
	return false
}
