package asks

import "regexp"

// The words of a request about what goes into the library: a document behind a link, a file of the folder.

var (
	// libraryWord: the library itself.
	libraryWord = regexp.MustCompile(`(?i)(библиотек|\blibrary\b)`)
	// besideTheBooks: the library said in other words, "сложи я при книгите ми".
	besideTheBooks = regexp.MustCompile(`(?i)(?:^|\P{L})(?:(?:при|към|до|сред)\s+(?:\p{L}+\s+)?книгите|в\s+книгите\s+(?:ми|си|ни))(?:\P{L}|$)`)
	// whetherToAdd: he asks whether the document should be in the library, or is there; it is no request
	// ("Струва ли си да добавя това в библиотеката?" was added 3 times of 3, P176).
	whetherToAdd = regexp.MustCompile(`(?i)(?:струва\s+ли|си\s+струва|заслужава|има\s+ли\s+смисъл|(?:добавя|кача|сложа|запазя|прибавя)\s+ли|(?:имам|имаме|имаш)\s+ли|(?:ли|дали)\s+(?:я\s+|го\s+)?(?:вече\s+)?(?:е|има(?:м|ме|ш)?)\s+(?:вече\s+)?в\s+библиотек|should\s+(?:i|we)|\bworth\b|(?:do|have)\s+(?:i|we)\s+(?:already\s+)?(?:have|got))`)
	// libraryAddVerb: a word for adding, uploading, saving. A Bulgarian stem counts only at the start
	// of a word (P65): "качи" inside "прикачих", "разкачих", "закачи", "откачи" is attaching a file to
	// the conversation or pinning a book, not adding to the library - and "провери го отново, сега
	// разкачих книгата … как от всички книги в базата ще го анализираш" (29.11) was refused the road of
	// "Анализ" by it, and went to the plan.
	libraryAddVerb = regexp.MustCompile(`(?i)(?:(?:^|\P{L})(?:добав|свал|качи|качва|качете|сложи|постав|запиш|запаз|прибав)|\badd\b|\bput\b|\bsave\b|download|import|upload)`)
)

// OfTheLibrary tells whether a text speaks of the library, by its name or as "при книгите ми".
func OfTheLibrary(text string) bool {
	return libraryWord.MatchString(text) || besideTheBooks.MatchString(text)
}

// ToAddToLibrary: the library and a word for adding, in a text without links.
func ToAddToLibrary(text string) bool {
	return OfTheLibrary(text) && libraryAddVerb.MatchString(text)
}

// HasAddWord: a word for adding, uploading, saving.
func HasAddWord(text string) bool { return libraryAddVerb.MatchString(text) }

// WhetherToAdd tells whether a message asks if a document should be added, or is there already.
func WhetherToAdd(message string) bool {
	return libraryAddVerb.MatchString(message) && whetherToAdd.MatchString(message)
}

var (
	// intoTheLibrary: the library is where something goes ("в библиотеката ми", "към нашата библиотека"), not
	// what is spoken of ("запиши си какво пише за библиотеката").
	intoTheLibrary = regexp.MustCompile(`(?i)(?:(?:^|\P{L})(?:в|във|към|до|при)\s+(?:\p{L}+(?:та|я|а|ия|ият)\s+)?библиотек|\b(?:in|into|to)\s+(?:\p{L}+\s+)?library\b)`)
	// asksWhat: a question about what there is, "Какво още има в библиотеката за Сатурн? Добави го." (the file
	// about Saturn went in 3 times of 3).
	asksWhat = regexp.MustCompile(`(?i)(?:^|\P{L})(?:какво|какви|кои|коя|кое|колко|what|which)(?:\P{L}|$)`)
	// howTo: a question about the way.
	howTo = regexp.MustCompile(`(?i)(?:(?:^|\P{L})(?:как|откъде)\s+(?:\p{L}+\s+){0,2}?(?:да|се|мога|можем|става|ли)(?:\P{L}|$)|\bhow\s+(?:do|can|to|does)\b)`)
	// aFile: a file, a note, a document.
	aFile = regexp.MustCompile(`(?i)(?:^|\P{L})(?:файл\p{L}*|бележк\p{L}*|документ\p{L}*|files?|notes?|documents?)(?:\P{L}|$)`)
	// putWords: "сложа", "кача" and "вкарам", which are no words of a request.
	putWords = regexp.MustCompile(`(?i)(?:^|\P{L})(?:слож|слага|кач|вкар|влиз|добав|запаз|запис|премест|постав|прибав|put|add|save|upload|move)`)
)

// FileIntoLibrary tells whether a message may ask for something of the conversation - a file of the
// folder, an attached text - to go into the library: "запази го в библиотеката". A wide gate; the model
// decides whether it does, and which file it is (codeanswers/library_save.go).
func FileIntoLibrary(message string) bool {
	return !PageLink.MatchString(message) && ToAddToLibrary(message) &&
		(intoTheLibrary.MatchString(message) || besideTheBooks.MatchString(message)) && !WhetherToAdd(message) &&
		!howTo.MatchString(message) && !asksWhat.MatchString(message)
}

// makesFirst: the file is still to be made, "Направи файл с пет факта за Сатурн и го сложи в библиотеката".
var makesFirst = regexp.MustCompile(`(?i)^\s*(?:(?:моля(?:\s+те)?|здравей|хей|лили|може\s+ли\s+да)[,\s]+)*(?:(?:ми|си)\s+)?(?:направи|напиши|създай|състави|изготви|преведи|обобщи|извлечи|изкарай|потърси|намери|свали|изтегли|make|write|create|find|download)(?:ш|\P{L})`)

// ToMakeFirst tells whether a message asks for something to be made or found before it goes anywhere.
func ToMakeFirst(message string) bool { return makesFirst.MatchString(message) }

// HowIntoLibrary tells whether a message asks how a file goes into the library.
func HowIntoLibrary(message string) bool {
	return !PageLink.MatchString(message) && howTo.MatchString(message) && intoTheLibrary.MatchString(message) &&
		aFile.MatchString(message) && putWords.MatchString(message) && !WhetherToAdd(message)
}
