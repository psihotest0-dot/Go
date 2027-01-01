package codeanswers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/letters"
	"go-monolith/internal/textutil"
	"go-monolith/internal/userfiles"
	"go-monolith/metrics"
)

// A letter she sends herself (the owner, 2027-01-01: "Направи и да може да праща сама майл"). Until then a letter was
// only opened in the browser of the computer, which is of no use from the phone. Without a password for it
// (MAIL_APP_PASSWORD) that is still what happens (papers.go).
//
// The letter is shown whole - to whom, the subject, the files, the text - with its number in the last line, and goes
// only after a yes right under it. The address is never one the model gives: it stands in the person's own message, or
// is the person's own. A change makes a new number, so a yes is for the letter that was shown last.

// LetterStore keeps the letter that waits for a yes (*letters.Store).
type LetterStore interface {
	Propose(ctx context.Context, userID uuid.UUID, session string, l letters.Letter) (letters.Letter, error)
	Proposed(ctx context.Context, userID uuid.UUID, session string) (*letters.Letter, error)
	Drop(ctx context.Context, userID uuid.UUID, id int64) error
	Take(ctx context.Context, userID uuid.UUID, id int64) (bool, error)
	Finish(ctx context.Context, userID uuid.UUID, id int64, status string) error
}

// LetterDesk keeps the letters and sends them.
type LetterDesk struct {
	Store LetterStore
	Send  func(ctx context.Context, l letters.Letter) error
	// From is the address they are sent from, also the one of "прати ми го по имейл".
	From string
}

const (
	proposalLetter = "letter"
	letterStart    = "✉️ Писмото е готово, още не е пратено."
	// letterMaxRunes: a longer message is not about the letter that waits, nor an order for one.
	letterMaxRunes = 3000
	// letterTextMax is the most of a text that goes into a letter; what is shown is what is sent.
	letterTextMax     = 12000
	letterSubjectMax  = 120
	letterReadTimeout = 45 * time.Second
	letterSendTimeout = 3 * time.Minute
)

var (
	// letterLine is the last line of a letter that is shown; the group is its number.
	letterLine = regexp.MustCompile(`\n*✉️ Писмо ([0-9]+) чака(?: адрес)?: [^\n]*`)
	letterYes  = regexp.MustCompile(`(?i)^(?:(?:да|добре|ок|ok|yes)[\s,.!]+)?(?:прати|изпрати|пращай|изпращай|пусни|send)(?:\s+(?:го|я|писмото|мейла|имейла|it))?(?:\s+(?:сега|моля|веднага|now))?[\s.!]*$`)
	letterNo   = regexp.MustCompile(`(?i)^(?:не\s+го\s+(?:пращай|изпращай|праща[йш])|не\s+(?:пращай|изпращай)|(?:откажи|спри|изтрий|махни)\s+(?:го|писмото)|don['’]?t(?:\s+send(?:\s+it)?)?)[\s.!]*$`)
	// letterSays: the message may tell what is to stand in the letter.
	letterSays = regexp.MustCompile(`(?i)(?:^|\P{L})(?:напиши|напишеш|пиши|кажи|кажеш|текст\p{L}*|тема(?:та)?|относно|поздрав\p{L}*|обясни|обясниш|попитай|попиташ|помоли|помолиш|благодари\p{L}*|следн\p{L}*|че|write|say|tell|ask|thank|subject|text|that)(?:\P{L}|$)|:\s`)
	// letterThat begins what is to stand in the letter: "…, че ще закъснея".
	letterThat = regexp.MustCompile(`(?i)(?:^|\P{L})(?:че|that)(?:\P{L}|$)`)
	// letterChange: a message under the letter that may ask for another text or subject.
	letterChange = regexp.MustCompile(`(?i)(?:^|\P{L})(?:тема(?:та)?|текст\p{L}*|напиши|пиши|добави|добавиш|сложи|сложиш|махни|махнеш|премахни|смени|смениш|промени|промениш|поправи|поправиш|подпиши|подпишеш|поздрав\p{L}*|обръщение\p{L}*|завърши|започни|вместо|кажи\s+(?:му|ѝ|им|й)|по-\p{L}+|на\s+(?:английски|български)|subject|text|write|add|remove|change|sign|shorter|longer|in\s+english)(?:\P{L}|$)`)
	// otherWay: what was written is to be said in another way.
	otherWay = regexp.MustCompile(`(?i)(?:^|\P{L})(?:по-\p{L}+|на\s+(?:английски|български)|shorter|longer|in\s+english)(?:\P{L}|$)`)
	// addressTalk are the words that may stand around an address that is given or changed.
	addressTalk = regexp.MustCompile(`(?i)^(?:да|не|а|и|е|ето|го|на|до|от|с|прати|изпрати|пращай|писмото|адрес\p{L}*|(?:[еиeэ]-?)?м[еа][йи]л\p{L}*|мен|мене|моя|моят|мой|ми|същия|него|нея|тях|вместо|също|копие|добави|смени|промени|сложи|моля|сбърках|грешен|верният|верния|правилният|to|send|it|me|my|the|address|e-?mail|and|also|no|yes|is)$`)
	// alsoThere: the address is one more, not another one.
	alsoThere = regexp.MustCompile(`(?i)(?:^|\P{L})(?:също|добави|копие|и\s+(?:на|до)|also|and)(?:\P{L}|$)`)
	// subjectLine is the subject a written letter begins with.
	subjectLine = regexp.MustCompile(`(?i)^[\s*_#]*(?:тема|относно|subject)[\s*_]*:[\s*_]*(.+?)[\s*_]*$`)
	// letterTitle is the title a text begins with: "# Таратор".
	letterTitle = regexp.MustCompile(`^\s*#{1,6}[ \t]+([^\n]+)`)
	letterMarks = regexp.MustCompile("(?m)^#{1,6}[ \t]+|\\*\\*|__|`")
)

// WithoutLetterLine is an answer without that line: the model reads its old answers without it, so that it does not
// write one of its own.
func WithoutLetterLine(answer string) string { return letterLine.ReplaceAllString(answer, "") }

// letterWords is what the local model reads of a message about a letter.
type letterWords struct {
	Ask     string `json:"ask"`
	Subject string `json:"subject"`
	Text    string `json:"text"`
}

var letterSchema = json.RawMessage(`{"type": "object", "properties": {"ask": {"type": "string", "enum": ["letter", "other"]}, "subject": {"type": "string", "maxLength": 120}, "text": {"type": "string", "maxLength": 4000}}, "required": ["ask", "subject", "text"], "additionalProperties": false}`)

const (
	letterRules = `
Rules for the text: it is from the person to the receiver, so it speaks as the person and addresses the receiver. It says only what the person said: no invented names, dates, reasons or promises, no places to fill in like [name]. No signature unless the person gives a name for it. Whole sentences with good spelling, plain text without ** or #, in the language of the message, unless another one is asked for.`

	letterNewPrompt = `A program sends e-mails for a person. Read the last message of the person. Answer with the JSON only.
"ask": "letter" when the message asks for an e-mail to be sent now; "other" for anything else: a question, a story, a thing to do another day.
"text": what the message wants to be said in the e-mail, written out as the e-mail itself: "и му кажи, че ще закъснея" is "Здравейте,\n\nще закъснея.". When the person gives the exact words, those words. "" when the message says nothing about what is to stand in it.
"subject": the subject the message gives, else a short title of 2 to 6 words of the text; "" when there is no text.%s` + letterRules

	letterChangePrompt = `An e-mail of a person waits to be sent. Read the last message of the person, which was written after it was shown. Answer with the JSON only.
"ask": "letter" when the message asks for something to be added to, taken out of or said in another way in this e-mail, also in its subject: "Добави, че ще закъснея", "напиши го по-кратко", "махни поздрава", "смени темата на …", "напиши го на английски"; "other" for anything else: a question, talk, another e-mail, something to be written that is not this e-mail.
"subject" and "text": the whole subject and the whole text of the e-mail after the change; what the person did not ask to change stays word for word.` + letterRules + `

The e-mail:
Subject: %s

%s`
)

// readLetter asks the local model for the words of a letter.
func (a *Answers) readLetter(ctx context.Context, prompt, message string) (letterWords, error) {
	var w letterWords
	err := a.askWithin(ctx, letterReadTimeout, []openai.ChatCompletionMessage{
		{Role: openai.ChatMessageRoleSystem, Content: prompt},
		{Role: openai.ChatMessageRoleUser, Content: message},
	}, letterSchema, 1500, &w)
	w.Subject, w.Text = strings.TrimSpace(w.Subject), strings.TrimSpace(w.Text)
	return w, err
}

// letterAnswer is for a message right under a letter that waits: a yes sends it, a no drops it, an address or a wish
// for other words changes it. "" for a message about something else; the letter then waits on, and takes no yes of
// another question.
func (a *Answers) letterAnswer(ctx context.Context, in Input) string {
	message := strings.TrimSpace(in.Message)
	if a.Letters == nil || message == "" || utf8.RuneCountInString(message) > letterMaxRunes {
		return ""
	}
	if in.Last == nil {
		return ""
	}
	line := letterLine.FindStringSubmatch(in.Last.Content)
	if line == nil {
		return ""
	}
	id, _ := strconv.ParseInt(line[1], 10, 64) // 0, the number of none, when it is no number
	direct := !answersServerNotice(in.History)
	short, isShort := asks.ShortReply(message)
	yes := isShort && (asks.IsYes(short) || letterYes.MatchString(short))
	no := isShort && (saveNo.MatchString(short) || letterNo.MatchString(short))
	if !direct && !yes {
		return ""
	}
	l, err := a.Letters.Store.Proposed(ctx, in.UserID, in.SessionID)
	if err != nil {
		slog.ErrorContext(ctx, "the letter that waits could not be read", "err", err)
		if yes || no {
			return "Не успях да прочета писмото от базата и нищо не е пратено. Опитай пак след малко."
		}
		return ""
	}
	if l == nil || l.ID != id {
		if yes && direct {
			return "Това писмо вече не чака: пратено е, отказано е или го смених с друго."
		}
		return ""
	}
	switch {
	case !direct:
		// A reminder came in between: the yes may be for it.
		return "След писмото дойде друго съобщение, затова питам пак за него.\n\n" + letterShown(*l)
	case yes && l.To == "":
		return "Още не знам до кого е.\n\n" + letterAsk(*l)
	case yes:
		return a.sendLetter(ctx, in, *l)
	case no:
		if err := a.Letters.Store.Drop(ctx, in.UserID, l.ID); err != nil {
			slog.ErrorContext(ctx, "a letter could not be dropped", "err", err)
		}
		metrics.UserFileOps.WithLabelValues("mail", "declined").Inc()
		return "🗑 Добре, не го пращам."
	}
	return a.changeLetter(ctx, in, *l)
}

// changeLetter puts another address, subject or text in a letter that waits; "" when the message asks for none.
func (a *Answers) changeLetter(ctx context.Context, in Input, l letters.Letter) string {
	message := strings.TrimSpace(in.Message)
	address := a.addressIn(message)
	onlyAddress := address != "" && !slices.ContainsFunc(strings.FieldsFunc(asks.WithoutMailAddresses(message), func(r rune) bool {
		return strings.ContainsRune(" \t\n,.;:!?\"„“”()<>", r)
	}), func(w string) bool { return !addressTalk.MatchString(w) })
	if files, changed := a.letterFilesChanged(ctx, in, l); changed {
		l.Files = files
		if l.Size() > letters.MaxFiles {
			return letterTooBig(l) + "\n\nПисмото остава както беше."
		}
		if l.Body == "" && len(l.Files) == 0 {
			l.Body = "Здравейте,"
		}
	} else if !onlyAddress {
		if strings.HasSuffix(message, "?") && !strings.Contains(strings.ToLower(message), "може ли") || !letterChange.MatchString(message) {
			return ""
		}
		a.say(ctx, "Сменям писмото…")
		w, err := a.readLetter(ctx, fmt.Sprintf(letterChangePrompt, l.Subject, l.Body), message)
		switch {
		case err != nil:
			slog.WarnContext(ctx, "the change of a letter could not be read", "err", err)
			return "Не успях да сменя писмото. Ето го както беше:\n\n" + letterShown(l)
		case w.Ask != "letter" && !(w.Text != "" && letterSure(message)):
			return ""
		case w.Text == "" && len(l.Files) == 0:
			return "Така писмото остава празно, затова не го смених.\n\n" + letterShown(l)
		}
		l.Subject, l.Body = w.Subject, w.Text
	}
	if address != "" {
		if l.To != "" && alsoThere.MatchString(message) {
			address = l.To + "," + address
		}
		l.To = address
	}
	return a.keepLetter(ctx, in, l)
}

// addressIn is the address a message gives: one that stands in it, else the person's own for "прати ми го"; "" for none.
func (a *Answers) addressIn(message string) string {
	if address := asks.MailAddresses(message); address != "" {
		return address
	}
	if asks.ToOwnMail(message) {
		return a.Letters.From
	}
	return ""
}

// addressOfWaiting is where the letter in the last answer goes, for "отвори го в Gmail" right under it; "" for none.
func (a *Answers) addressOfWaiting(ctx context.Context, in Input) string {
	if a.Letters == nil || in.Last == nil || !letterLine.MatchString(in.Last.Content) {
		return ""
	}
	l, err := a.Letters.Store.Proposed(ctx, in.UserID, in.SessionID)
	if err != nil || l == nil {
		return ""
	}
	return l.To
}

// proposeLetter shows a letter with the files and the text words, or with what the message wants to be said in it.
func (a *Answers) proposeLetter(ctx context.Context, in Input, files []ChatPaper, words string) string {
	l := letters.Letter{To: a.addressIn(in.Message), Subject: mailSubject(files)}
	if l.To == "" { // "Напиши писмо до ivan@… за …", and then "прати го по имейл"
		l.To = asks.MailAddresses(questionBeforeLast(in.History))
	}
	for _, f := range files {
		file, err := letters.FileAt(f.Name, f.Path)
		if err != nil {
			slog.ErrorContext(ctx, "a file for a letter could not be read", "err", err)
			return "Не успях да прочета „" + f.Name + "“, затова не направих писмото. Нищо не е пратено."
		}
		l.Files = append(l.Files, file)
	}
	if l.Size() > letters.MaxFiles {
		return letterTooBig(l)
	}
	l.Subject, l.Body = a.letterText(ctx, in.Message, l, words)
	return a.keepLetter(ctx, in, l)
}

// letterTooBig says that the files do not go into a letter, and what can be done.
func letterTooBig(l letters.Letter) string {
	what, can := "файловете са общо", "Прати ги в отделни писма."
	if len(l.Files) == 1 {
		what, can = "„"+l.Files[0].Name+"“ е", "Ако е PDF, кажи „смали го“ и ще пробвам."
	}
	return fmt.Sprintf("В писмо влизат до %d MB, а %s %s. %s Нищо не е пратено.", letters.MaxFiles>>20, what, sizeText(l.Size()), can)
}

// letterText is the subject and the text of a new letter: words, what the message wants to be said, or a line about
// the files.
func (a *Answers) letterText(ctx context.Context, message string, l letters.Letter, words string) (subject, text string) {
	subject, text = l.Subject, words
	if first, rest, _ := strings.Cut(strings.TrimSpace(words), "\n"); subjectLine.MatchString(first) {
		subject, text = subjectLine.FindStringSubmatch(first)[1], rest
	}
	if title := letterTitle.FindStringSubmatch(text); subject == "" && title != nil {
		subject = title[1]
	}
	text = strings.TrimSpace(letterMarks.ReplaceAllString(text, ""))
	about := ""
	if text != "" && subject == "" {
		about = "\nThe text of the e-mail is written already, so \"text\" is \"\" and \"subject\" is a short title of 2 to 6 words of it, in its language:\n" + textutil.Fit(text, 1500)
	}
	if about != "" || text == "" && letterSays.MatchString(asks.WithoutMailAddresses(message)) {
		w, err := a.readLetter(ctx, fmt.Sprintf(letterNewPrompt, about), message)
		if err != nil {
			slog.WarnContext(ctx, "the words for a letter could not be read", "err", err)
		}
		if text == "" {
			text = w.Text
		}
		if w.Subject != "" && (subject == "" || asks.SaysSubject(message)) {
			subject = w.Subject
		}
	}
	if text == "" && len(l.Files) > 0 {
		text = "Здравейте,\n\nизпращам Ви " + strings.Join(letterFiles(l), ", ") + "."
		if l.To == a.Letters.From {
			text = strings.Join(letterFiles(l), ", ")
		}
	}
	if subject == "" {
		subject = textutil.Cut(strings.TrimSpace(strings.SplitN(text, "\n", 2)[0]), 60, "…")
	}
	return subject, text
}

// onlySays tells whether an order for a letter names no file and nothing spoken of before it says what is to stand there:
// the "това" of "Прати ми мейл че това е проба" is of the letter. It was taken for the attached photo, and with none for
// the answer before, which became the text (2027-01-01).
func onlySays(message string, things []paperSource) bool {
	message = asks.WithoutMailAddresses(message)
	at := letterThat.FindStringIndex(message)
	return at != nil && !asks.SaysIt(message[:at[0]]) && !asks.SaysPaper(message) &&
		!slices.ContainsFunc(things, func(t paperSource) bool { return t.where != paperText && namedIn(t.name, message) })
}

// letterOfWords is a letter with nothing but what the message wants to be said: "прати имейл на …, че ще закъснея"; ""
// when it asks for none.
func (a *Answers) letterOfWords(ctx context.Context, in Input) string {
	if !letterSays.MatchString(asks.WithoutMailAddresses(in.Message)) {
		return ""
	}
	a.say(ctx, "Пиша писмото…")
	w, err := a.readLetter(ctx, fmt.Sprintf(letterNewPrompt, ""), in.Message)
	if err != nil {
		slog.WarnContext(ctx, "a letter could not be written; the model answers", "err", err)
		return ""
	}
	if w.Ask != "letter" || w.Text == "" {
		return ""
	}
	return a.keepLetter(ctx, in, letters.Letter{To: a.addressIn(in.Message), Subject: w.Subject, Body: w.Text})
}

// keepLetter keeps l as the letter that waits for a yes, and shows it.
func (a *Answers) keepLetter(ctx context.Context, in Input, l letters.Letter) string {
	l.Subject = textutil.Cut(strings.Join(strings.Fields(l.Subject), " "), letterSubjectMax, "…")
	if utf8.RuneCountInString(l.Body) > letterTextMax {
		return fmt.Sprintf("Текстът е над %d знака и е дълъг за писмо. Кажи „прати го по имейл като PDF“ и ще го сложа във файл.", letterTextMax)
	}
	a.DropOtherProposals(ctx, in.UserID, in.SessionID, proposalLetter)
	kept, err := a.Letters.Store.Propose(ctx, in.UserID, in.SessionID, l)
	if err != nil {
		slog.ErrorContext(ctx, "a letter could not be kept", "err", err)
		return "Не успях да запазя писмото заради грешка при мен и нищо не е пратено. Опитай пак."
	}
	metrics.UserFileOps.WithLabelValues("mail", "proposed").Inc()
	return letterShown(kept)
}

// letterFiles are the names of the files of a letter, as they are said.
func letterFiles(l letters.Letter) []string {
	out := make([]string, len(l.Files))
	for i, f := range l.Files {
		out[i] = "„" + f.Name + "“"
	}
	return out
}

// letterShown is the whole letter, as it will go, with the line that asks for the yes.
func letterShown(l letters.Letter) string {
	var b strings.Builder
	b.WriteString(letterStart + "\n\n")
	to := strings.ReplaceAll(l.To, ",", ", ")
	if to == "" {
		to = "(няма адрес)"
	}
	fmt.Fprintf(&b, "До: %s\nТема: %s\n", to, l.Subject)
	if len(l.Files) > 0 {
		names := letterFiles(l)
		for i, f := range l.Files {
			names[i] += " (" + sizeText(f.Size) + ")"
		}
		fmt.Fprintf(&b, "Файлове: %s\n", strings.Join(names, ", "))
	}
	fmt.Fprintf(&b, "\n%s\n\n%s", l.Body, letterAsk(l))
	return b.String()
}

// letterAsk is the last line of a letter that is shown.
func letterAsk(l letters.Letter) string {
	if l.To == "" {
		return fmt.Sprintf("✉️ Писмо %d чака адрес: напиши ми го тук, или „на мен“, за да е до теб.", l.ID)
	}
	return fmt.Sprintf("✉️ Писмо %d чака: напиши „да“, за да го пратя, „не“, за да го откажа, или какво да сменя в него.", l.ID)
}

// sendLetter sends the letter the person said yes to, once.
func (a *Answers) sendLetter(ctx context.Context, in Input, l letters.Letter) string {
	taken, err := a.Letters.Store.Take(ctx, in.UserID, l.ID)
	if err != nil {
		slog.ErrorContext(ctx, "a letter could not be taken for sending", "letter_id", l.ID, "err", err)
		return "Не успях да започна и нищо не е пратено. Опитай пак.\n\n" + letterAsk(l)
	}
	if !taken {
		return "Това писмо вече е пратено или се праща в момента."
	}
	a.say(ctx, "Пращам писмото…")
	// What has begun is finished, also when the person closes the app.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), letterSendTimeout)
	defer cancel()
	err = a.Letters.Send(ctx, l)
	status, result := letters.Sent, "sent"
	switch {
	case errors.Is(err, letters.ErrUnsure):
		status, result = letters.Unsure, "unsure"
	case err != nil:
		status, result = letters.Waits, "refused"
	}
	metrics.UserFileOps.WithLabelValues("mail", result).Inc()
	if err := a.Letters.Store.Finish(ctx, in.UserID, l.ID, status); err != nil {
		slog.ErrorContext(ctx, "how a letter ended could not be kept", "letter_id", l.ID, "status", status, "err", err)
	}
	if err != nil {
		slog.ErrorContext(ctx, "a letter was not sent", "letter_id", l.ID, "status", status, "err", err)
		return letterNotSent(l, err)
	}
	slog.InfoContext(ctx, "a letter was sent", "letter_id", l.ID, "files", len(l.Files), "size_bytes", l.Size())
	text := "✅ Писмото е пратено до " + strings.ReplaceAll(l.To, ",", ", ")
	if len(l.Files) > 0 {
		text += " с " + strings.Join(letterFiles(l), ", ")
	}
	return text + ". Стои и в „Изпратени“ в Gmail."
}

// letterNotSent says why a letter did not go, and whether it still waits.
func letterNotSent(l letters.Letter, err error) string {
	why := "Не успях да се свържа с Gmail или връзката прекъсна."
	switch {
	case errors.Is(err, letters.ErrUnsure):
		return "⚠️ Връзката прекъсна точно накрая и не знам дали писмото е тръгнало. Погледни в „Изпратени“ в Gmail, преди да го пратим пак."
	case errors.Is(err, letters.ErrPassword):
		why = "Gmail не прие паролата за приложение в настройките (MAIL_APP_PASSWORD)."
	case errors.Is(err, letters.ErrAddress):
		why = "Адресът не беше приет. Провери го и ми напиши верния."
	case errors.Is(err, letters.ErrChanged):
		why = "Файл от писмото е изтрит или променен, откакто ти го показах. Кажи ми пак кой файл да пратя."
	}
	return "⚠️ Писмото не е пратено. " + why + "\n\n" + letterAsk(l)
}

var (
	// letterFileIn and letterFileOut begin a short message that puts a file in the letter that waits, or takes one out.
	letterFileIn  = regexp.MustCompile(`(?i)^(?:(?:а|и|моля|добре)[\s,]+)*(?:добави|сложи|прикачи|закачи|add|attach)(?:\P{L}|$)`)
	letterFileOut = regexp.MustCompile(`(?i)^(?:(?:а|и|моля|добре)[\s,]+)*(?:махни|премахни|извади|remove)(?:\P{L}|$)`)
	letterOther   = regexp.MustCompile(`(?i)[:?]|(?:^|\P{L})(?:че|текст\p{L}*|изречени\p{L}*|тема\p{L}*|that)(?:\P{L}|$)`)
)

// letterFileWords bounds such a message: a longer one says something of the text.
const letterFileWords = 8

// letterFilesChanged are the files of the letter after "добави и договора" or "махни офертата"; changed is false for a
// message about something else. Only a document goes in as it is; a text is first made into one.
func (a *Answers) letterFilesChanged(ctx context.Context, in Input, l letters.Letter) (files []letters.File, changed bool) {
	message := strings.TrimSpace(in.Message)
	if len(strings.Fields(message)) > letterFileWords || letterOther.MatchString(message) {
		return nil, false
	}
	if letterFileOut.MatchString(message) {
		files = slices.DeleteFunc(slices.Clone(l.Files), func(f letters.File) bool { return namedIn(f.Name, message) })
		return files, len(files) < len(l.Files)
	}
	if !letterFileIn.MatchString(message) || a.Papers == nil {
		return nil, false
	}
	var attached attachedFiles
	if a.Attachments != nil {
		attached = a.Attachments
	}
	files = slices.Clone(l.Files)
	for _, t := range a.paperSources(ctx, in, attached) {
		if t.where != paperDocument && (t.where != paperAttached || !userfiles.IsDocument(t.name)) || !namedIn(t.name, message) ||
			slices.ContainsFunc(files, func(f letters.File) bool { return f.Name == t.name }) {
			continue
		}
		path, why := a.paperPath(ctx, in, attached, t, "")
		if why != "" {
			continue
		}
		if f, err := letters.FileAt(t.name, path); err == nil {
			files = append(files, f)
		}
	}
	return files, len(files) > len(l.Files)
}

// letterFilesNamed are the documents a message names before it says what is to stand in the letter: the model read "Прати
// договора на … и му кажи, че ще го подпиша" as a letter still to be written, and the contract was left out (2027-01-01).
func letterFilesNamed(message string, things []paperSource) []paperSource {
	message = asks.WithoutMailAddresses(message)
	if at := letterSays.FindStringIndex(message); at != nil {
		message = message[:at[0]]
	}
	var named []paperSource
	for _, t := range things {
		if t.where != paperText && namedIn(t.name, message) {
			named = append(named, t)
		}
	}
	return closestNamed(message, named)
}

// letterSure tells whether a message under a letter is about it for sure: the model took "напиши го на английски" now for
// that, now for something else.
func letterSure(message string) bool {
	return asks.SaysSubject(message) || asks.SaysIt(message) && otherWay.MatchString(message)
}

// closestNamed leaves out a thing when all the words of message that name it name another one too, and that one is named by
// more: "бизнес плана" is "Бизнес план пекарна.docx", not also "план.md".
func closestNamed(message string, things []paperSource) []paperSource {
	words := strings.FieldsFunc(message, notOfWord)
	naming := make([][]string, len(things))
	for i, t := range things {
		for _, w := range words {
			if namedIn(t.name, w) {
				naming[i] = append(naming[i], w)
			}
		}
	}
	var out []paperSource
	for i, t := range things {
		if len(naming[i]) == 0 || !slices.ContainsFunc(naming, func(other []string) bool {
			return len(other) > len(naming[i]) && !slices.ContainsFunc(naming[i], func(w string) bool { return !slices.Contains(other, w) })
		}) {
			out = append(out, t)
		}
	}
	return out
}
