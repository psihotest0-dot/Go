package telegram

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	"github.com/google/uuid"
	"github.com/sqlc-dev/pqtype"

	"go-monolith/internal/agent"
	"go-monolith/internal/api"
	"go-monolith/internal/attachments"
	"go-monolith/internal/db"
	"go-monolith/internal/ingest"
	"go-monolith/metrics"
)

// Documents in Telegram (P164, the owner, 2026-12-16). The bot took only bills: any other file got
// "Засега разбирам само текст". Now a document or a picture is asked about with two buttons, "🧾
// Сметка" and "📄 Документ" (the owner chose this, (в)). A bill goes the road it went (bill.go); a
// document goes the road of the paperclip in Flet: its text is read (PDF, DOCX, EPUB, a picture by
// OCR, a text file) and attached to the conversation, where the model shows it or reads it with
// read_attachment. With only one of the two on, there is no question, nor when the words under the upload
// have answered it (captionSays). The caption of a document is
// the message about it; without one the next message is ("обобщи го": ChatRequest.AfterUpload). A question
// typed while the upload still waits for its button is the choice "Документ" (answerForUploads, P190).

const (
	// maxTelegramFileBytes is the largest file Telegram lets a bot download.
	maxTelegramFileBytes = 20 << 20
	// maxPendingUploads bounds the uploads that wait for their button in one chat (an album of
	// pictures is a message each); the oldest goes first.
	maxPendingUploads = 10
	// pendingUploadTTL: a button pressed later than this finds nothing and asks for the file again.
	pendingUploadTTL = 24 * time.Hour
	// afterUploadWindow: the message after an attached document is about it only this soon after.
	afterUploadWindow = 30 * time.Minute
	// documentReadTimeout bounds the reading of a document's text (a scanned PDF is read by OCR).
	documentReadTimeout = 3 * time.Minute

	uploadBill = "bill"
	uploadDoc  = "doc"
)

// documentDesk attaches a document's text to a conversation (*attachments.Service).
type documentDesk interface {
	AddDocument(ctx context.Context, userID uuid.UUID, sessionID, name string, r io.Reader) (attachments.Added, error)
	Add(ctx context.Context, userID uuid.UUID, sessionID, name, content string) (attachments.Added, error)
}

// conversationLog writes into the conversation what the bot did on its own: the person's upload and
// the bot's word about it, so that the history (and Flet) shows them.
type conversationLog interface {
	Record(ctx context.Context, userID uuid.UUID, session, question, answer, did string) error
}

// dbChatLog is the conversationLog of the database.
type dbChatLog struct{ q *db.Queries }

// Record writes both messages; did is the record of what was done, as the tools of a turn leave one.
func (l dbChatLog) Record(ctx context.Context, userID uuid.UUID, session, question, answer, did string) error {
	for _, m := range [][2]string{{"user", question}, {"assistant", answer}} {
		params := db.CreateMessageParams{UserID: userID, SessionID: session, Role: m[0], Content: m[1],
			SourceChunkIds: pqtype.NullRawMessage{RawMessage: []byte("[]"), Valid: true}}
		if m[0] == "assistant" {
			params.ToolLog = sql.NullString{String: did, Valid: did != ""}
		}
		if _, err := l.q.CreateMessage(ctx, params); err != nil {
			return fmt.Errorf("write the upload into the conversation: %w", err)
		}
	}
	return nil
}

// attachedLog and noTextLog are the records of a document whose text was attached and of a photo without one.
const (
	attachedLog = "telegram: attached the text of a document"
	noTextLog   = "telegram: a photo without text, nothing attached"
)

// pendingUpload is an upload that waits for "Сметка" or "Документ".
type pendingUpload struct {
	msg *tgbotapi.Message
	at  time.Time
	// read: its text was attached for a question typed before the press; it still waits for "Сметка".
	read bool
}

// callbackUpload is the data of the buttons: "upload:bill:<message id>", "upload:doc:<message id>".
var callbackUpload = regexp.MustCompile(`^upload:(bill|doc):([1-9][0-9]{0,11})$`)

// captionSays is the road the words under an upload name: "сметка" and "документ" are the buttons, and a
// question or a request ("Кога е прегледът?", "преведи го") is about its text; "" for none. An album is a
// message each and only the first has the words, so it keeps the buttons.
func captionSays(msg *tgbotapi.Message) string {
	caption := strings.TrimSpace(msg.Caption)
	switch {
	case caption == "" || msg.MediaGroupID != "":
		return ""
	case saysBill.MatchString(caption):
		return uploadBill
	case saysDocument.MatchString(caption) || agent.AsksUnderUpload(caption):
		return uploadDoc
	}
	return ""
}

// handleUpload serves a document or a picture: the road its caption names, the question, or the only road
// that is on.
func (b *Bot) handleUpload(ctx context.Context, chatID int64, userID uuid.UUID, msg *tgbotapi.Message) {
	says := captionSays(msg)
	switch {
	case b.bills != nil && b.docs != nil && says == "":
		b.askUploadKind(chatID, msg)
	case b.bills != nil && (b.docs == nil || says == uploadBill):
		metrics.TelegramUploads.WithLabelValues("bill").Inc()
		b.handleBill(ctx, chatID, userID, msg)
	default:
		metrics.TelegramUploads.WithLabelValues("document").Inc()
		b.handleDocument(ctx, chatID, userID, msg)
	}
}

// askUploadKind keeps the upload and asks what it is, with the two buttons.
func (b *Bot) askUploadKind(chatID int64, msg *tgbotapi.Message) {
	b.uploadsMu.Lock()
	now := b.now()
	kept := b.uploads[chatID][:0:0]
	for _, p := range b.uploads[chatID] {
		if now.Sub(p.at) < pendingUploadTTL {
			kept = append(kept, p)
		}
	}
	if len(kept) >= maxPendingUploads {
		kept = kept[len(kept)-maxPendingUploads+1:]
	}
	b.uploads[chatID] = append(kept, pendingUpload{msg: msg, at: now})
	b.uploadsMu.Unlock()

	metrics.TelegramUploads.WithLabelValues("asked").Inc()
	id := strconv.Itoa(msg.MessageID)
	markup := tgbotapi.NewInlineKeyboardMarkup(tgbotapi.NewInlineKeyboardRow(
		tgbotapi.NewInlineKeyboardButtonData("🧾 Сметка", "upload:"+uploadBill+":"+id),
		tgbotapi.NewInlineKeyboardButtonData("📄 Документ", "upload:"+uploadDoc+":"+id),
	))
	b.sendReplyWith(chatID, "📎 „"+uploadLabel(msg)+"“ — сметка ли е, или документ, който да прочета?", markup)
}

// uploadLabel is how the question names the upload.
func uploadLabel(msg *tgbotapi.Message) string {
	if msg.Document != nil && strings.TrimSpace(msg.Document.FileName) != "" {
		return strings.TrimSpace(msg.Document.FileName)
	}
	if msg.Document != nil {
		return "файлът"
	}
	return "снимката"
}

// takeUpload takes the upload of that message out of the ones that wait; false when it is not there
// (pressed already, too old, or the backend was restarted since).
func (b *Bot) takeUpload(chatID int64, messageID int) (pendingUpload, bool) {
	b.uploadsMu.Lock()
	defer b.uploadsMu.Unlock()
	list := b.uploads[chatID]
	for i, p := range list {
		if p.msg.MessageID != messageID {
			continue
		}
		b.uploads[chatID] = append(list[:i:i], list[i+1:]...)
		if len(b.uploads[chatID]) == 0 {
			delete(b.uploads, chatID)
		}
		if b.now().Sub(p.at) >= pendingUploadTTL {
			return pendingUpload{}, false
		}
		return p, true
	}
	return pendingUpload{}, false
}

// maxUploadsRead bounds the uploads read for one question typed before the press.
const maxUploadsRead = 4

var (
	// saysBill and saysDocument are the names of the buttons, typed.
	saysBill     = regexp.MustCompile(`(?i)^\s*(?:това\s+)?(?:е\s+)?(?:сметка|фактура)(?:\s+е|та)?[\s.!]*$`)
	saysDocument = regexp.MustCompile(`(?i)^\s*(?:това\s+)?(?:е\s+)?документ(?:\s+е|а|ът)?[\s.!]*$`)
)

// ofPicture: the question names the photo itself, or asks what is seen on it.
var ofPicture = regexp.MustCompile(`(?i)(?:^|\P{L})(?:снимк|картин|вижда|photo|picture|image|see(?:\P{L}|$))`)

// uploadsAsked are the uploads of the last afterUploadWindow that wait for their button and were not read,
// the newest limit of them in the order they came; they are marked read.
func (b *Bot) uploadsAsked(chatID int64, limit int) []*tgbotapi.Message {
	b.uploadsMu.Lock()
	defer b.uploadsMu.Unlock()
	var out []*tgbotapi.Message
	list := b.uploads[chatID]
	for i := len(list) - 1; i >= 0 && len(out) < limit; i-- {
		if !list[i].read && b.now().Sub(list[i].at) < afterUploadWindow {
			list[i].read = true
			out = append(out, list[i].msg)
		}
	}
	slices.Reverse(out)
	return out
}

// answerForUploads serves a message typed while an upload waits for its button: "сметка" and "документ" are
// the press, and a question that may be about it has the upload read first. false: nothing waits, or the
// message is about something else.
func (b *Bot) answerForUploads(ctx context.Context, chatID int64, userID uuid.UUID, text string) bool {
	bill, document := saysBill.MatchString(text), saysDocument.MatchString(text)
	if b.docs == nil || b.bills == nil || !bill && !document && !agent.MayBeAboutUpload(text) {
		return false
	}
	limit := maxUploadsRead
	if bill {
		limit = 1
	}
	waiting := b.uploadsAsked(chatID, limit)
	if len(waiting) == 0 {
		return false
	}
	metrics.TelegramUploads.WithLabelValues("typed").Inc()
	if bill || document {
		for _, msg := range waiting {
			b.takeUpload(chatID, msg.MessageID)
			if bill {
				b.handleBill(ctx, chatID, userID, msg)
			} else {
				b.handleDocument(ctx, chatID, userID, msg)
			}
		}
		return true
	}
	attached, about := false, ""
	if ofPicture.MatchString(text) {
		about = text
	}
	for _, msg := range waiting {
		if f, _, ok := b.attachUpload(ctx, chatID, userID, msg, about); ok {
			attached = true
			b.sendReply(chatID, "📄 Прикачих „"+f.name+"“ към разговора.")
		}
	}
	if attached {
		b.answerTurn(ctx, chatID, userID, text, "", true)
		return true
	}
	// Nothing to read on it: "Какво виждаш на снимката?" is answered with that, another question is answered
	// as any.
	return about != ""
}

// pressUpload serves a press of "Сметка" or "Документ" (data matched callbackUpload): the upload goes
// into the chat's queue like a message and down the road chosen.
func (b *Bot) pressUpload(ctx context.Context, cq *tgbotapi.CallbackQuery, m []string) {
	chatID := cq.Message.Chat.ID
	b.request(tgbotapi.NewCallback(cq.ID, ""), chatID)
	messageID, _ := strconv.Atoi(m[2])
	upload, ok := b.takeUpload(chatID, messageID)
	msg := upload.msg
	if !ok {
		metrics.TelegramUploads.WithLabelValues("stale").Inc()
		b.request(tgbotapi.NewEditMessageReplyMarkup(chatID, cq.Message.MessageID,
			tgbotapi.InlineKeyboardMarkup{InlineKeyboard: [][]tgbotapi.InlineKeyboardButton{}}), chatID)
		b.sendReply(chatID, "Този файл вече не е при мен (мина много време или бях рестартирана) — прати го пак.")
		return
	}
	label, kind := "📄 Документ", m[1]
	if kind == uploadBill {
		label = "🧾 Сметка"
	}
	b.request(tgbotapi.NewEditMessageReplyMarkup(chatID, cq.Message.MessageID, tgbotapi.NewInlineKeyboardMarkup(
		tgbotapi.NewInlineKeyboardRow(tgbotapi.NewInlineKeyboardButtonData(label, callbackDone)))), chatID)
	slog.Info("an upload was chosen in Telegram", slog.Int64("chat_id", chatID), slog.String("as", kind))
	if upload.read && kind == uploadDoc {
		b.sendReply(chatID, "Вече го прочетох за въпроса ти — питай ме за него.")
		return
	}

	t := b.reserveTurn(msg)
	b.wg.Add(1)
	go func() {
		defer b.wg.Done()
		defer b.recoverTurn(chatID)
		if !t.wait(ctx) {
			return
		}
		defer t.finish()
		userID, ok := b.userOf(ctx, chatID)
		if !ok {
			return
		}
		if kind == uploadBill {
			metrics.TelegramUploads.WithLabelValues("bill").Inc()
			b.handleBill(ctx, chatID, userID, msg)
			return
		}
		metrics.TelegramUploads.WithLabelValues("document").Inc()
		b.handleDocument(ctx, chatID, userID, msg)
	}()
}

// uploadFile is the file of an upload: its id at Telegram, the name it is attached under, its size.
type uploadFile struct {
	id, name string
	size     int
	photo    bool
}

// fileOf is the file of a message with a document or a picture. A picture (Telegram keeps no name of
// it) is named by the time it came, so that a second one does not replace the first.
func fileOf(msg *tgbotapi.Message, now time.Time) uploadFile {
	if msg.Document != nil {
		d := msg.Document
		return uploadFile{id: d.FileID, name: documentName(d.FileName, d.MimeType), size: d.FileSize}
	}
	p := msg.Photo[len(msg.Photo)-1] // the largest of the sizes Telegram keeps
	return uploadFile{id: p.FileID, name: "снимка_" + now.Format("2006-01-02_15-04-05") + ".jpg", size: p.FileSize, photo: true}
}

// documentName is the name a document is attached under: its own, with the extension of its type
// when it has none (the reader of the text goes by it), "документ" when it is not a file name.
func documentName(name, mime string) string {
	name = strings.TrimSpace(filepath.Base(strings.ReplaceAll(name, `\`, "/")))
	if name == "." || name == "/" {
		name = ""
	}
	if filepath.Ext(name) == "" {
		switch strings.ToLower(mime) {
		case "application/pdf":
			name += ".pdf"
		case "image/jpeg":
			name += ".jpg"
		case "image/png":
			name += ".png"
		case "application/epub+zip":
			name += ".epub"
		case "application/vnd.openxmlformats-officedocument.wordprocessingml.document":
			name += ".docx"
		case "text/plain":
			name += ".txt"
		}
	}
	if strings.TrimSuffix(name, filepath.Ext(name)) == "" {
		name = "документ" + name
	}
	if clean, err := attachments.CleanName(name); err == nil {
		return clean
	}
	return "документ" + filepath.Ext(name)
}

// handleDocument attaches the text of the document or picture to the conversation and says so; with a
// caption, the caption is then answered as the message about it.
func (b *Bot) handleDocument(ctx context.Context, chatID int64, userID uuid.UUID, msg *tgbotapi.Message) {
	caption := strings.TrimSpace(msg.Caption)
	if saysDocument.MatchString(caption) {
		caption = "" // the name of the button, not a message about it
	}
	f, notice, ok := b.attachUpload(ctx, chatID, userID, msg, caption)
	if !ok {
		return
	}
	if caption != "" && agent.ValidateUserMessage(caption) == nil {
		b.sendReply(chatID, "📄 Прикачих „"+f.name+"“ към разговора.")
		b.answerTurn(ctx, chatID, userID, caption, "", true)
		return
	}
	b.markAfterUpload(chatID)
	b.sendReply(chatID, notice)
}

// attachUpload downloads an upload, attaches its text and writes that into the conversation; notice is what
// the chat is told of it. ok is false when nothing was attached, and the chat was told why. asked is what he
// wrote about it.
func (b *Bot) attachUpload(ctx context.Context, chatID int64, userID uuid.UUID, msg *tgbotapi.Message, asked string) (f uploadFile, notice string, ok bool) {
	f = fileOf(msg, b.pictureTime())
	if f.size > maxTelegramFileBytes {
		metrics.TelegramUploads.WithLabelValues("too_large").Inc()
		b.sendReply(chatID, fmt.Sprintf("„%s“ е над %d MB — Telegram не дава на ботовете по-големи файлове. "+
			"Качи го през приложението (кламерчето) или в библиотеката.", f.name, maxTelegramFileBytes>>20))
		return f, "", false
	}
	stopTyping := b.keepTyping(ctx, chatID)
	data, err := b.download(ctx, f.id)
	if err != nil {
		stopTyping()
		slog.Error("the file of a document could not be downloaded from Telegram", slog.Any("error", err))
		b.sendReply(chatID, "Не успях да сваля файла от Telegram. Опитай пак.")
		return f, "", false
	}
	session := api.TelegramSessionID(chatID)
	added, err := b.attachDocument(ctx, userID, session, f.name, data)
	stopTyping()
	if isPicture(f) && errors.Is(err, ingest.ErrNoText) {
		// A mountain, a dog: said plainly, and kept, so that "Красиво е, нали?" after it has something to
		// go on with.
		metrics.TelegramUploads.WithLabelValues("no_text").Inc()
		b.record(ctx, userID, session, strings.TrimSuffix("📎 Пратих снимка: "+asked, ": "), noTextOnPicture, noTextLog)
		b.sendReply(chatID, noTextOnPicture)
		return f, "", false
	}
	if err != nil {
		metrics.TelegramUploads.WithLabelValues("failed").Inc()
		slog.Warn("a document from Telegram was not attached", slog.Any("error", err), slog.Int64("chat_id", chatID))
		b.sendReply(chatID, "Не прикачих „"+f.name+"“: "+documentProblem(err)+".")
		return f, "", false
	}
	metrics.TelegramUploads.WithLabelValues("attached").Inc()
	notice = attachedNotice(f, added)
	b.record(ctx, userID, session, agent.UploadRecord+f.name, notice, attachedLog)
	return f, notice, true
}

// noTextOnPicture is the answer to a photo with nothing to read on it.
const noTextOnPicture = "На снимката не намерих текст, а самата картина не я виждам — чета само това, което е написано. Кажи ми какво има на нея и ще си говорим за него."

// isPicture tells whether an upload is a photo, or a picture sent as a file.
func isPicture(f uploadFile) bool {
	if f.photo {
		return true
	}
	switch strings.ToLower(filepath.Ext(f.name)) {
	case ".jpg", ".jpeg", ".png", ".webp", ".heic", ".gif", ".bmp", ".tif", ".tiff":
		return true
	}
	return false
}

// record writes into the conversation what the bot did on its own.
func (b *Bot) record(ctx context.Context, userID uuid.UUID, session, question, answer, did string) {
	if b.chatLog == nil {
		return
	}
	if err := b.chatLog.Record(ctx, userID, session, question, answer, did); err != nil {
		slog.Error("an upload was not written into the conversation", slog.Any("error", err))
	}
}

// pictureTime is the time a picture is named by, a second after the one before at the least: two pictures
// read in one second had one name, and the second took the place of the first.
func (b *Bot) pictureTime() time.Time {
	b.uploadsMu.Lock()
	defer b.uploadsMu.Unlock()
	at := b.now().Truncate(time.Second)
	if !at.After(b.lastPicture) {
		at = b.lastPicture.Add(time.Second)
	}
	b.lastPicture = at
	return at
}

// attachDocument reads the text of a document and attaches it: a PDF, DOCX, EPUB, a picture... as the
// paperclip sends them (attachments.AddDocument), a file of text (code, a log, notes) as it is.
func (b *Bot) attachDocument(ctx context.Context, userID uuid.UUID, session, name string, data []byte) (attachments.Added, error) {
	ctx, cancel := context.WithTimeout(ctx, documentReadTimeout)
	defer cancel()
	added, err := b.docs.AddDocument(ctx, userID, session, name, bytes.NewReader(data))
	if errors.Is(err, ingest.ErrUnsupported) && utf8.Valid(data) && !bytes.ContainsRune(data, 0) {
		return b.docs.Add(ctx, userID, session, name, string(data))
	}
	return added, err
}

// attachedNotice is what the chat is told of an attached document.
func attachedNotice(f uploadFile, added attachments.Added) string {
	var head string
	switch {
	case added.Unchanged:
		head = "📄 „" + f.name + "“ вече е прикачен към разговора (същият текст)."
	case added.Replaced:
		head = "📄 Замених по-стария „" + f.name + "“ в разговора с новия (" + linesText(added.Lines) + ")."
	case f.photo:
		head = "📄 Прочетох текста от снимката и го прикачих към разговора като „" + f.name + "“ (" + linesText(added.Lines) +
			"). Самата картина не я виждам — само текста ѝ, и може да има грешно разчетени букви."
	default:
		head = "📄 Прикачих „" + f.name + "“ към разговора (" + linesText(added.Lines) + ")."
	}
	if added.UnreadParts != "" {
		head += "\n⚠️ От него не се прочетоха: " + added.UnreadParts + ". Това, което е там, не го знам."
	}
	return head + " Питай ме за него — например „какво пише?“, „обобщи го“, „преведи го“."
}

// linesText is "1 ред", "12 реда".
func linesText(n int) string {
	if n == 1 {
		return "1 ред"
	}
	return strconv.Itoa(n) + " реда"
}

// documentProblem is why a document was not attached, in words the person can act on.
func documentProblem(err error) string {
	switch {
	case errors.Is(err, attachments.ErrDocumentTextTooLarge), errors.Is(err, attachments.ErrTooLarge),
		errors.Is(err, ingest.ErrTextTooLarge), errors.Is(err, ingest.ErrInputTooLarge), errors.Is(err, ingest.ErrArchiveTooLarge):
		return fmt.Sprintf("текстът му е над %d MB — качи го в библиотеката и поискай обобщение с „Анализ“", attachments.MaxFileBytes>>20)
	case errors.Is(err, ingest.ErrPictureTooLarge):
		return fmt.Sprintf("снимката е над %d мегапиксела — намали я и я прати пак", ingest.MaxPicturePixels/1_000_000)
	case errors.Is(err, attachments.ErrTooMany), errors.Is(err, attachments.ErrSessionFull):
		return fmt.Sprintf("в разговора вече има %d файла или файловете му надхвърлят %d MB — махни някой от приложението",
			attachments.MaxSessionFiles, attachments.MaxSessionBytes>>20)
	case errors.Is(err, ingest.ErrUnsupported), errors.Is(err, attachments.ErrBinary):
		return "този вид файл не мога да прочета (чета PDF, DOCX, EPUB, HTML, XLSX, снимки и текстови файлове)"
	case errors.Is(err, ingest.ErrNoText), errors.Is(err, ingest.ErrEmptyFile), errors.Is(err, attachments.ErrEmpty):
		return "в него няма текст, който да прочета"
	case errors.Is(err, ingest.ErrPasswordProtected):
		return "защитен е с парола"
	case errors.Is(err, context.DeadlineExceeded):
		return "четенето отне твърде дълго"
	}
	return "не успях да прочета текста му"
}

// markAfterUpload records that a document was just attached in the chat.
func (b *Bot) markAfterUpload(chatID int64) {
	b.uploadsMu.Lock()
	defer b.uploadsMu.Unlock()
	b.afterUpload[chatID] = b.now()
}

// takeAfterUpload tells whether a document was attached in the chat less than afterUploadWindow ago,
// and forgets it: only the next message is about it.
func (b *Bot) takeAfterUpload(chatID int64) bool {
	b.uploadsMu.Lock()
	defer b.uploadsMu.Unlock()
	at, ok := b.afterUpload[chatID]
	if !ok {
		return false
	}
	delete(b.afterUpload, chatID)
	return b.now().Sub(at) < afterUploadWindow
}
