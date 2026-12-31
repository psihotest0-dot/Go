package telegram

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent"
	"go-monolith/internal/attachments"
	"go-monolith/internal/ingest"
)

// fakeDocs is the desk of the attached files.
type fakeDocs struct {
	mu        sync.Mutex
	documents []string // "session name"
	texts     []string // "session name: content"
	docErr    error
	added     attachments.Added
}

func (d *fakeDocs) AddDocument(_ context.Context, _ uuid.UUID, session, name string, r io.Reader) (attachments.Added, error) {
	_, _ = io.ReadAll(r)
	d.mu.Lock()
	defer d.mu.Unlock()
	d.documents = append(d.documents, session+" "+name)
	if d.docErr != nil {
		return attachments.Added{}, d.docErr
	}
	return d.added, nil
}

func (d *fakeDocs) Add(_ context.Context, _ uuid.UUID, session, name, content string) (attachments.Added, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.texts = append(d.texts, session+" "+name+": "+content)
	return d.added, nil
}

// fakeBills reads every file as the same bill.
type fakeBills struct {
	mu    sync.Mutex
	names []string
}

func (b *fakeBills) Read(_ context.Context, _ uuid.UUID, _, name string, _ []byte) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.names = append(b.names, name)
	return "Сметка за ток, 87 €. Да я запиша ли?", nil
}

// fakeChatLog keeps what the bot wrote into the conversation.
type fakeChatLog struct {
	mu      sync.Mutex
	records []string
}

func (l *fakeChatLog) Record(_ context.Context, _ uuid.UUID, session, question, answer, _ string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.records = append(l.records, session+" | "+question+" | "+answer)
	return nil
}

type uploadFixture struct {
	*fixture
	docs      *fakeDocs
	bills     *fakeBills
	log       *fakeChatLog
	downloads []string
	data      []byte
	clock     time.Time
}

// newUploadFixture is a bot with the bills and the documents on (bills false: documents only).
func newUploadFixture(bills bool) *uploadFixture {
	u := &uploadFixture{fixture: newFixture(42), docs: &fakeDocs{added: attachments.Added{Info: attachments.Info{Lines: 12}, Created: true}},
		log: &fakeChatLog{}, data: []byte("%PDF-1.7 ..."), clock: time.Date(2026, 12, 17, 15, 30, 5, 0, time.UTC)}
	u.bot.docs = u.docs
	u.bot.chatLog = u.log
	if bills {
		u.bills = &fakeBills{}
		u.bot.bills = u.bills
	}
	u.bot.now = func() time.Time { return u.clock }
	u.bot.download = func(_ context.Context, fileID string) ([]byte, error) {
		u.downloads = append(u.downloads, fileID)
		return u.data, nil
	}
	return u
}

func documentMessage(id int, name, mime, caption string) *tgbotapi.Message {
	msg := privateMessage(42, "")
	msg.MessageID = id
	msg.Caption = caption
	msg.Document = &tgbotapi.Document{FileID: "file-" + name, FileName: name, MimeType: mime, FileSize: 1000}
	return msg
}

// The owner's choice (в): a document or a picture is asked about, with two buttons; nothing is read yet.
func TestAnUploadIsAskedAboutBillOrDocument(t *testing.T) {
	u := newUploadFixture(true)

	u.bot.handleMessage(context.Background(), documentMessage(5, "отчет.pdf", "application/pdf", ""))

	sent := u.sender.sentMessages()
	require.Len(t, sent, 1)
	assert.Contains(t, sent[0].Text, "„отчет.pdf“ — сметка ли е, или документ")
	assert.Equal(t, [][]string{{"upload:bill:5", "upload:doc:5"}}, keyboardData(t, sent[0].ReplyMarkup))
	assert.Empty(t, u.downloads, "nothing is downloaded before the choice")
	assert.Empty(t, u.docs.documents)
	assert.Empty(t, u.bills.names)
	assert.Zero(t, u.processor.calls.Load())
}

// "Документ": the text is attached to the conversation of the chat, the chat is told so, the history
// gets the upload, and only the next message is about the file.
func TestThePressOfDocumentAttachesItsText(t *testing.T) {
	u := newUploadFixture(true)
	u.bot.handleMessage(context.Background(), documentMessage(5, "отчет.pdf", "application/pdf", ""))

	u.bot.dispatchCallback(context.Background(), press(42, 100, "upload:doc:5", nil))
	u.bot.waitForTurns()

	assert.Equal(t, []string{"file-отчет.pdf"}, u.downloads)
	assert.Equal(t, []string{"tg-42 отчет.pdf"}, u.docs.documents)
	assert.Empty(t, u.bills.names)
	texts := u.sender.texts()
	require.Len(t, texts, 2)
	assert.Contains(t, texts[1], "Прикачих „отчет.pdf“ към разговора (12 реда)")
	assert.Contains(t, texts[1], "обобщи го")
	assert.Equal(t, [][][]string{{{callbackDone}}}, edits(t, u.sender))
	require.Len(t, u.log.records, 1)
	assert.True(t, strings.HasPrefix(u.log.records[0], "tg-42 | 📎 Качих документ: отчет.pdf | 📄 Прикачих „отчет.pdf“"), u.log.records[0])

	u.bot.handleMessage(context.Background(), privateMessage(42, "обобщи го"))
	u.bot.handleMessage(context.Background(), privateMessage(42, "а какво мислиш ти?"))
	require.Len(t, u.processor.reqs, 2)
	assert.True(t, u.processor.reqs[0].AfterUpload, "the message right after the upload is about it")
	assert.False(t, u.processor.reqs[1].AfterUpload, "only the next one")

	// A second press of the same button finds nothing to do.
	u.bot.dispatchCallback(context.Background(), press(42, 100, "upload:doc:5", nil))
	u.bot.waitForTurns()
	assert.Len(t, u.docs.documents, 1)
	assert.Contains(t, u.sender.texts()[len(u.sender.texts())-1], "прати го пак")
}

// "Сметка" goes the road a bill went.
func TestThePressOfBillReadsABill(t *testing.T) {
	u := newUploadFixture(true)
	u.bot.handleMessage(context.Background(), documentMessage(6, "ток.pdf", "application/pdf", ""))

	u.bot.dispatchCallback(context.Background(), press(42, 101, "upload:bill:6", nil))
	u.bot.waitForTurns()

	assert.Equal(t, []string{"ток.pdf"}, u.bills.names)
	assert.Empty(t, u.docs.documents)
	sent := u.sender.sentMessages()
	require.Len(t, sent, 2)
	assert.Contains(t, sent[1].Text, "Да я запиша ли?")
	assert.NotNil(t, sent[1].ReplyMarkup, "the bill's question has its yes and no")
}

// A button of an upload the bot no longer holds (a restart, a day later) asks for the file again.
func TestAStaleUploadButtonAsksForTheFileAgain(t *testing.T) {
	u := newUploadFixture(true)
	u.bot.handleMessage(context.Background(), documentMessage(7, "a.pdf", "application/pdf", ""))
	u.clock = u.clock.Add(pendingUploadTTL)

	u.bot.dispatchCallback(context.Background(), press(42, 102, "upload:doc:7", nil))
	u.bot.dispatchCallback(context.Background(), press(42, 102, "upload:doc:999", nil))
	u.bot.waitForTurns()

	assert.Empty(t, u.downloads)
	texts := u.sender.texts()
	require.Len(t, texts, 3)
	assert.Contains(t, texts[1], "прати го пак")
	assert.Contains(t, texts[2], "прати го пак")
}

// The caption of a document is the message about it: answered right after the file is attached.
func TestACaptionIsTheMessageAboutTheDocument(t *testing.T) {
	u := newUploadFixture(false)

	u.bot.handleMessage(context.Background(), documentMessage(8, "статия.docx", "", "обобщи я накратко"))

	assert.Equal(t, []string{"tg-42 статия.docx"}, u.docs.documents, "documents only: no question")
	require.Len(t, u.processor.reqs, 1)
	assert.Equal(t, "обобщи я накратко", u.processor.reqs[0].Content)
	assert.True(t, u.processor.reqs[0].AfterUpload)
	texts := u.sender.texts()
	require.Len(t, texts, 2)
	assert.Equal(t, "📄 Прикачих „статия.docx“ към разговора.", texts[0])
	assert.Equal(t, "отговор", texts[1])

	u.bot.handleMessage(context.Background(), privateMessage(42, "благодаря"))
	assert.False(t, u.processor.reqs[1].AfterUpload, "the caption was the message about the file")
}

func photoMessage(id int, caption string) *tgbotapi.Message {
	msg := privateMessage(42, "")
	msg.MessageID, msg.Caption = id, caption
	msg.Photo = []tgbotapi.PhotoSize{{FileID: "photo" + strconv.Itoa(id), FileSize: 900}}
	return msg
}

// A question or a request under a photo says what it is: it is read and answered, with no buttons (the owner,
// 2026-12-24). The names of the buttons under it are the press.
func TestWordsUnderAPhotoChooseForHim(t *testing.T) {
	for caption, want := range map[string]string{
		"Кога е прегледът?": "asked", "преведи го": "asked", "What does it say?": "asked", "Колко е за плащане?": "asked",
		"документ": "doc", "Сметка": "bill", "това е фактура": "bill",
		"": "buttons", "Виж това": "buttons", "за тока": "buttons", "Напомни ми за това в петък": "buttons",
	} {
		u := newUploadFixture(true)

		u.bot.handleMessage(context.Background(), photoMessage(20, caption))
		u.bot.waitForTurns()

		sent := u.sender.sentMessages()
		require.NotEmpty(t, sent, caption)
		buttons := strings.Contains(sent[0].Text, "сметка ли е, или документ")
		assert.Equal(t, want == "buttons", buttons, caption)
		_, waits := u.bot.takeUpload(42, 20)
		assert.Equal(t, want == "buttons", waits, caption)
		assert.Len(t, u.bills.names, map[bool]int{true: 1}[want == "bill"], caption)
		assert.Len(t, u.docs.documents, map[bool]int{true: 1}[want == "doc" || want == "asked"], caption)
		if want != "asked" {
			assert.Empty(t, u.processor.reqs, caption)
			continue
		}
		require.Len(t, u.processor.reqs, 1, caption)
		assert.Equal(t, caption, u.processor.reqs[0].Content)
		assert.True(t, u.processor.reqs[0].AfterUpload, caption)
	}
}

// After "документ" under it the next message is about the file, as after the button.
func TestTheNextMessageAfterADocumentByItsCaption(t *testing.T) {
	u := newUploadFixture(true)
	u.bot.handleMessage(context.Background(), photoMessage(20, "документ"))
	u.bot.handleMessage(context.Background(), privateMessage(42, "обобщи го"))
	require.Len(t, u.processor.reqs, 1)
	assert.True(t, u.processor.reqs[0].AfterUpload)
}

// Only the first picture of an album has the words: all of them keep the buttons, and the question typed
// after them is answered from all.
func TestAnAlbumWithAQuestionKeepsTheButtons(t *testing.T) {
	u := newUploadFixture(true)
	for id, caption := range map[int]string{20: "Кога е прегледът?", 21: ""} {
		msg := photoMessage(id, caption)
		msg.MediaGroupID = "album"
		u.bot.handleMessage(context.Background(), msg)
	}
	assert.Empty(t, u.downloads)
	for _, id := range []int{20, 21} {
		_, waits := u.bot.takeUpload(42, id)
		assert.True(t, waits)
	}
}

// "Кога е концертът?" typed under the photo of a poster, before the press: it went to the internet (P190).
func TestAQuestionBeforeThePressHasThePhotoReadFirst(t *testing.T) {
	u := newUploadFixture(true)
	u.bot.handleMessage(context.Background(), photoMessage(20, ""))
	u.bot.handleMessage(context.Background(), photoMessage(21, ""))

	u.bot.handleMessage(context.Background(), privateMessage(42, "Кога е концертът?"))

	assert.Equal(t, []string{"photo20", "photo21"}, u.downloads, "both of the album, in their order")
	assert.Equal(t, []string{"tg-42 снимка_2026-12-17_15-30-05.jpg", "tg-42 снимка_2026-12-17_15-30-06.jpg"}, u.docs.documents, "two names in one second")
	require.Len(t, u.processor.reqs, 1)
	assert.Equal(t, "Кога е концертът?", u.processor.reqs[0].Content)
	assert.True(t, u.processor.reqs[0].AfterUpload)
	require.Len(t, u.log.records, 2)
	assert.Contains(t, u.log.records[0], agent.UploadRecord+"снимка_2026-12-17_15-30-05.jpg")

	// The next question finds them read; "Документ" says so, "Сметка" still works.
	u.bot.handleMessage(context.Background(), privateMessage(42, "А къде?"))
	assert.Len(t, u.downloads, 2)
	require.Len(t, u.processor.reqs, 2)
	u.bot.dispatchCallback(context.Background(), press(42, 100, "upload:doc:20", nil))
	u.bot.waitForTurns()
	assert.Contains(t, u.sender.texts()[len(u.sender.texts())-1], "Вече го прочетох")
	assert.Len(t, u.docs.documents, 2)
	u.bot.dispatchCallback(context.Background(), press(42, 101, "upload:bill:21", nil))
	u.bot.waitForTurns()
	assert.Equal(t, []string{"снимка.jpg"}, u.bills.names)
}

// The names of the buttons may be typed.
func TestTheButtonOfAnUploadMayBeTyped(t *testing.T) {
	for text, want := range map[string]string{"сметка": "bill", "Сметка е.": "bill", "това е фактура": "bill", "документ": "doc", "Това е документ!": "doc"} {
		u := newUploadFixture(true)
		u.bot.handleMessage(context.Background(), photoMessage(20, "писмото от лекаря"))
		u.bot.handleMessage(context.Background(), photoMessage(21, ""))
		u.bot.handleMessage(context.Background(), privateMessage(42, text))
		if want == "bill" {
			assert.Len(t, u.bills.names, 1, text)
			assert.Equal(t, []string{"photo21"}, u.downloads, "the last one: "+text)
			_, waits := u.bot.takeUpload(42, 20)
			assert.True(t, waits, text)
			continue
		}
		assert.Len(t, u.docs.documents, 2, text)
		require.Len(t, u.processor.reqs, 1, text)
		assert.Equal(t, "писмото от лекаря", u.processor.reqs[0].Content, "its caption is answered")
		_, waits := u.bot.takeUpload(42, 20)
		assert.False(t, waits, text)
	}
}

// What is not about the photo leaves it waiting, and an old one is not read for a question.
func TestAnotherMessageLeavesThePhotoWaiting(t *testing.T) {
	for _, text := range []string{"здравей", "Напомни ми утре в 9 да платя тока", "/help", "https://example.org/a"} {
		u := newUploadFixture(true)
		u.bot.handleMessage(context.Background(), photoMessage(20, ""))
		u.bot.handleMessage(context.Background(), privateMessage(42, text))
		assert.Empty(t, u.downloads, text)
		assert.Equal(t, int32(1), u.processor.calls.Load(), text)
	}
	u := newUploadFixture(true)
	u.bot.handleMessage(context.Background(), photoMessage(20, ""))
	u.clock = u.clock.Add(afterUploadWindow)
	u.bot.handleMessage(context.Background(), privateMessage(42, "Какво пише там?"))
	assert.Empty(t, u.downloads)
}

// A photo of a tree: nothing is attached, he is told what she can see, and the talk goes on from it.
func TestAPhotoWithoutTextIsToldPlainly(t *testing.T) {
	u := newUploadFixture(false)
	u.docs.docErr = fmt.Errorf("x: %w", ingest.ErrNoText)
	u.bot.handleMessage(context.Background(), photoMessage(20, "Какво виждаш?"))
	u.bot.handleMessage(context.Background(), photoMessage(21, ""))
	u.bot.handleMessage(context.Background(), documentMessage(22, "дърво.PNG", "image/png", ""))
	u.bot.handleMessage(context.Background(), documentMessage(23, "празен.pdf", "application/pdf", ""))

	texts := u.sender.texts()
	require.Len(t, texts, 4)
	assert.Equal(t, []string{noTextOnPicture, noTextOnPicture, noTextOnPicture}, texts[:3])
	assert.Contains(t, texts[3], "Не прикачих „празен.pdf“")
	assert.Equal(t, []string{"tg-42 | 📎 Пратих снимка: Какво виждаш? | " + noTextOnPicture, "tg-42 | 📎 Пратих снимка | " + noTextOnPicture,
		"tg-42 | 📎 Пратих снимка | " + noTextOnPicture}, u.log.records)
	assert.Zero(t, u.processor.calls.Load(), "the model has nothing to add")
}

// The same for a question typed before the press; one that is not about the picture is answered as any.
func TestAQuestionUnderAPhotoWithoutText(t *testing.T) {
	for question, answered := range map[string]bool{"Какво виждаш на снимката?": false, "What do you see?": false, "Кога е Великден?": true} {
		u := newUploadFixture(true)
		u.docs.docErr = fmt.Errorf("x: %w", ingest.ErrNoText)
		u.bot.handleMessage(context.Background(), photoMessage(20, ""))
		u.bot.handleMessage(context.Background(), privateMessage(42, question))
		u.bot.waitForTurns()

		assert.Contains(t, u.sender.texts(), noTextOnPicture, question)
		record := "tg-42 | 📎 Пратих снимка: " + question + " | " + noTextOnPicture
		if answered {
			require.Len(t, u.processor.reqs, 1, question)
			assert.Equal(t, question, u.processor.reqs[0].Content)
			assert.False(t, u.processor.reqs[0].AfterUpload, "nothing was attached")
			record = "tg-42 | 📎 Пратих снимка | " + noTextOnPicture
		} else {
			assert.Empty(t, u.processor.reqs, question)
		}
		assert.Equal(t, []string{record}, u.log.records)
	}
}

// A picture is named by the time it came, read the same way, and told as read by OCR.
func TestAPictureIsAttachedUnderItsTime(t *testing.T) {
	u := newUploadFixture(false)
	msg := privateMessage(42, "")
	msg.MessageID = 9
	msg.Photo = []tgbotapi.PhotoSize{{FileID: "small", FileSize: 10}, {FileID: "large", FileSize: 900}}

	u.bot.handleMessage(context.Background(), msg)

	assert.Equal(t, []string{"large"}, u.downloads, "the largest size")
	assert.Equal(t, []string{"tg-42 снимка_2026-12-17_15-30-05.jpg"}, u.docs.documents)
	assert.Contains(t, u.sender.texts()[0], "Прочетох текста от снимката")
}

// Telegram gives a bot no file over 20 MB: it is not downloaded.
func TestAFileOverTwentyMegabytesIsNotDownloaded(t *testing.T) {
	u := newUploadFixture(false)
	msg := documentMessage(10, "книга.pdf", "application/pdf", "")
	msg.Document.FileSize = maxTelegramFileBytes + 1

	u.bot.handleMessage(context.Background(), msg)

	assert.Empty(t, u.downloads)
	require.Len(t, u.sender.texts(), 1)
	assert.Contains(t, u.sender.texts()[0], "над 20 MB")
}

// A file the readers do not know is attached as text when it is text (code, a log), and refused when not.
func TestAFileOfTextIsAttachedAsItIs(t *testing.T) {
	u := newUploadFixture(false)
	u.docs.docErr = ingest.ErrUnsupported
	u.data = []byte("package main\n\nfunc main() {}\n")

	u.bot.handleMessage(context.Background(), documentMessage(11, "main.go", "", ""))

	assert.Equal(t, []string{"tg-42 main.go: package main\n\nfunc main() {}\n"}, u.docs.texts)
	assert.Contains(t, u.sender.texts()[0], "Прикачих „main.go“")

	binary := newUploadFixture(false)
	binary.docs.docErr = ingest.ErrUnsupported
	binary.data = []byte{0x7f, 'E', 'L', 'F', 0, 1, 2}
	binary.bot.handleMessage(context.Background(), documentMessage(12, "prog", "application/octet-stream", ""))
	assert.Empty(t, binary.docs.texts)
	assert.Contains(t, binary.sender.texts()[0], "този вид файл не мога да прочета")
	assert.Empty(t, binary.log.records, "nothing attached, nothing written")
}

// Why a document was not attached is said in words the person can act on.
func TestTheProblemsOfADocument(t *testing.T) {
	cases := map[error]string{
		attachments.ErrDocumentTextTooLarge:            "в библиотеката",
		ingest.ErrNoText:                               "няма текст",
		ingest.ErrPasswordProtected:                    "парола",
		attachments.ErrTooMany:                         "махни някой",
		context.DeadlineExceeded:                       "твърде дълго",
		errors.New("tesseract: exit status 1"):         "не успях",
		ingest.ErrUnsupported:                          "този вид файл",
		ingest.ErrPictureTooLarge:                      "мегапиксела",
		errors.Join(errors.New("x"), ingest.ErrNoText): "няма текст",
	}
	for err, want := range cases {
		assert.Contains(t, documentProblem(err), want, err.Error())
	}
}

func TestTheNameOfADocument(t *testing.T) {
	assert.Equal(t, "документ.pdf", documentName("", "application/pdf"))
	assert.Equal(t, "scan.jpg", documentName("scan", "image/jpeg"))
	assert.Equal(t, "c.pdf", documentName(`a/b\c.pdf`, "application/pdf"))
	assert.Equal(t, "бележки.txt", documentName("бележки.txt", "text/plain"))
	assert.Equal(t, "документ", documentName("", ""))
}

// The message after an upload is about it only for a while.
func TestTheMessageAfterAnUploadIsAboutItOnlySoon(t *testing.T) {
	u := newUploadFixture(false)
	u.bot.handleMessage(context.Background(), documentMessage(13, "a.pdf", "application/pdf", ""))
	u.clock = u.clock.Add(afterUploadWindow)

	u.bot.handleMessage(context.Background(), privateMessage(42, "обобщи го"))

	require.Len(t, u.processor.reqs, 1)
	assert.False(t, u.processor.reqs[0].AfterUpload)
}

// An album is a message a picture: each waits for its own button, the oldest goes past the bound.
func TestTheUploadsThatWaitAreBounded(t *testing.T) {
	u := newUploadFixture(true)
	for i := 1; i <= maxPendingUploads+2; i++ {
		u.bot.handleMessage(context.Background(), documentMessage(i, "a.pdf", "application/pdf", ""))
	}
	_, first := u.bot.takeUpload(42, 1)
	_, third := u.bot.takeUpload(42, 3)
	_, last := u.bot.takeUpload(42, maxPendingUploads+2)
	assert.False(t, first)
	assert.True(t, third)
	assert.True(t, last)
}

// Voice and video are still not understood; with nothing to read files with, files are not either.
func TestVoiceAndFilesWithNothingToReadThem(t *testing.T) {
	f := newFixture(42)
	voice := privateMessage(42, "")
	voice.Voice = &tgbotapi.Voice{}
	f.bot.handleMessage(context.Background(), voice)
	f.bot.handleMessage(context.Background(), documentMessage(1, "a.pdf", "application/pdf", ""))

	texts := f.sender.texts()
	require.Len(t, texts, 2)
	assert.Contains(t, texts[0], "Гласови съобщения")
	assert.Contains(t, texts[1], "не мога да чета файлове")
	assert.Zero(t, f.processor.calls.Load())
}

func TestAPictureIsAPhotoOrAFileOfOne(t *testing.T) {
	for _, yes := range []uploadFile{{name: "снимка_1.jpg", photo: true}, {name: "планина.jpg"}, {name: "куче.JPEG"}, {name: "a.png"}, {name: "a.HEIC"}} {
		assert.True(t, isPicture(yes), yes.name)
	}
	for _, no := range []uploadFile{{name: "договор.pdf"}, {name: "jpg"}, {name: "бележки.txt"}} {
		assert.False(t, isPicture(no), no.name)
	}
}

func TestTheChatIsToldWhatOfADocumentWasNotRead(t *testing.T) {
	f := uploadFile{name: "скан.pdf"}
	notice := attachedNotice(f, attachments.Added{UnreadParts: "страници 2, 5-7"})
	assert.Contains(t, notice, "От него не се прочетоха: страници 2, 5-7.")
	assert.Contains(t, notice, "Питай ме за него")
	assert.NotContains(t, attachedNotice(f, attachments.Added{}), "не се прочетоха")
}
