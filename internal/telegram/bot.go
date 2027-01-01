package telegram

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"go-monolith/internal/agent"
	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/api"
	"go-monolith/internal/db"
	"go-monolith/internal/proposals"
	"go-monolith/internal/textutil"
	"go-monolith/metrics"
)

const (
	// maxConcurrentChats bounds how many chat turns run at once across all
	// chats. The LLM has two slots; more would only queue up there.
	maxConcurrentChats = 2

	// chatTurnTimeout bounds one question-answer round.
	chatTurnTimeout = 3 * time.Minute

	// maxReplyUnits is below Telegram's limit of 4096 per message, which counts UTF-16 code
	// units (an emoji past the Basic Multilingual Plane is two).
	maxReplyUnits = 4000

	// minResplitUnits: a piece Telegram finds too long is sent in two halves, and a half again,
	// down to this: a shorter piece is not cut (its length is not what is wrong, and its halves
	// would be refused the same). From 4000, that is two halvings at most.
	minResplitUnits = maxReplyUnits / 4

	// shutdownGrace is how long Start waits for in-flight turns after cancellation.
	shutdownGrace = 10 * time.Second

	// typingInterval is how often the "typing..." action is repeated while a turn
	// runs. Telegram shows it for about 5 seconds, and a turn with tools and a
	// large prompt takes much longer.
	typingInterval = 4 * time.Second

	// typingStopWait bounds how long the end of a turn waits for a "typing"
	// request that is still on its way, so that it cannot arrive after the reply.
	typingStopWait = 2 * time.Second

	// The chats that are not allowed. Anybody who finds the bot can write to it, so
	// what they cost must not grow with how much they write: /id is answered once per
	// chat every idReplyEvery, at most maxStrangerReplies of those replies are in
	// flight at once, other text from them gets no goroutine at all, and the log
	// line about it is written once per chat every strangerLogEvery.
	idReplyEvery       = 10 * time.Second
	strangerLogEvery   = time.Minute
	maxStrangerReplies = 8
	maxThrottledChats  = 1024
)

// sender is the part of the Telegram API the handlers write to.
type sender interface {
	Send(c tgbotapi.Chattable) (tgbotapi.Message, error)
	// Request is for what returns no message: the answer to a press of a button (Send would
	// fail to read its "true" as a message).
	Request(c tgbotapi.Chattable) (*tgbotapi.APIResponse, error)
}

// chatProcessor answers one user turn; *agent.Orchestrator implements it.
type chatProcessor interface {
	ProcessChatTurn(ctx context.Context, userID uuid.UUID, req agent.ChatRequest) (agent.ChatTurn, error)
}

// proposalDesk is where the user decides on the writes the model proposed (a
// global rule, a memory); *proposals.Service implements it.
type proposalDesk interface {
	Pending(ctx context.Context, userID uuid.UUID) ([]proposals.Proposal, error)
	Approve(ctx context.Context, userID uuid.UUID, id int64) (proposals.Proposal, error)
	Reject(ctx context.Context, userID uuid.UUID, id int64) (proposals.Proposal, error)
}

// userStore maps Telegram chats to backend users.
type userStore interface {
	// LinkedUser reports the user a chat is linked to. A chat that is not linked
	// is (uuid.Nil, false, nil); err is only set for real failures.
	LinkedUser(ctx context.Context, chatID int64) (uuid.UUID, bool, error)
	UpsertUser(ctx context.Context, id uuid.UUID) error
	LinkChat(ctx context.Context, chatID int64, userID uuid.UUID) error
}

// pgUserStore keeps in the database which person a chat belongs to.
type pgUserStore struct {
	pool *pgxpool.Pool
}

func (s pgUserStore) LinkedUser(ctx context.Context, chatID int64) (uuid.UUID, bool, error) {
	var userID uuid.UUID
	err := s.pool.QueryRow(ctx, "SELECT user_id FROM telegram_users WHERE telegram_chat_id = $1;", chatID).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, nil
	}
	if err != nil {
		return uuid.Nil, false, err
	}
	return userID, true, nil
}

func (s pgUserStore) UpsertUser(ctx context.Context, id uuid.UUID) error {
	_, err := s.pool.Exec(ctx, "INSERT INTO users (id) VALUES ($1) ON CONFLICT (id) DO NOTHING;", id)
	return err
}

func (s pgUserStore) LinkChat(ctx context.Context, chatID int64, userID uuid.UUID) error {
	_, err := s.pool.Exec(ctx, "INSERT INTO telegram_users (telegram_chat_id, user_id) VALUES ($1, $2) ON CONFLICT (telegram_chat_id) DO UPDATE SET user_id = EXCLUDED.user_id;", chatID, userID)
	return err
}

// Bot is the Telegram bot: it takes the messages of the allowed chats to the assistant and brings back the
// answers.
type Bot struct {
	// api is only needed by Start; the handlers use sender.
	api       *tgbotapi.BotAPI
	sender    sender
	processor chatProcessor
	store     userStore
	desk      proposalDesk

	// allowed is the set of chats that may talk to the bot. Telegram only
	// authenticates the bot's token, not who writes to it, so everybody else is
	// ignored. An empty set denies everyone.
	allowed map[int64]struct{}

	// slots is the global limit on concurrent chat turns.
	slots chan struct{}

	// bills reads a bill sent as a document or a picture (nil: the bills are off); docs attaches the
	// text of any other document to the conversation (P164, upload.go; nil: off); download fetches
	// the file of a message.
	bills    billReader
	docs     documentDesk
	download func(ctx context.Context, fileID string) ([]byte, error)
	// chatLog writes into the conversation what the bot did on its own (a document attached).
	chatLog conversationLog
	// ratings keeps the 👍/👎 under the answers (P167, rating.go; nil: no buttons).
	ratings ratingStore

	// uploads are the documents and pictures that wait for "сметка или документ?" (upload.go), and
	// afterUpload when a chat last got a document attached: its next message is about that file.
	uploadsMu   sync.Mutex
	uploads     map[int64][]pendingUpload
	afterUpload map[int64]time.Time
	lastPicture time.Time // pictureTime
	now         func() time.Time

	// pause waits before a message is sent again (deliver); a field so that tests need not wait.
	pause func(time.Duration)

	// typingEvery is typingInterval; a field so that tests can shorten it.
	typingEvery time.Duration

	// chatTails serialises the turns of one chat, in the order the messages
	// arrived, so replies cannot overtake each other. It holds the "done" channel
	// of the last turn queued for the chat (see reserveTurn). Only allowed chats
	// get an entry, so the map stays small.
	tailsMu   sync.Mutex
	chatTails map[int64]<-chan struct{}

	// usePaid is what every turn tells the model router (agent.ChatRequest.UsePaid): nil -
	// the default, false - the local model even for a question to the library
	// (TELEGRAM_LLM=local).
	usePaid *bool

	// idReplies and strangerLog throttle the chats that are not allowed;
	// strangerSlots bounds the /id replies in flight (see dispatch).
	idReplies     *throttle
	strangerLog   *throttle
	strangerSlots chan struct{}

	// lastPress is the last button pressed in each allowed chat (buttons.go, firstPress).
	pressMu   sync.Mutex
	lastPress map[int64]string
	// askedYes is the message with the buttons "Да"/"Не" that waits for its answer in each chat
	// (buttons.go, noteSent): a press of an older one is no answer to the question of now.
	askedYes map[int64]int

	wg sync.WaitGroup
}

// newBot makes a bot around its parts, for Telegram itself or for a test.
func newBot(s sender, processor chatProcessor, store userStore, desk proposalDesk, allowedChatIDs []int64) *Bot {
	allowed := make(map[int64]struct{}, len(allowedChatIDs))
	for _, id := range allowedChatIDs {
		allowed[id] = struct{}{}
	}
	return &Bot{
		sender:      s,
		processor:   processor,
		store:       store,
		desk:        desk,
		allowed:     allowed,
		slots:       make(chan struct{}, maxConcurrentChats),
		pause:       time.Sleep,
		typingEvery: typingInterval,
		chatTails:   make(map[int64]<-chan struct{}),
		lastPress:   make(map[int64]string),
		askedYes:    make(map[int64]int),
		uploads:     make(map[int64][]pendingUpload),
		afterUpload: make(map[int64]time.Time),
		now:         time.Now,

		idReplies:     newThrottle(idReplyEvery, maxThrottledChats),
		strangerLog:   newThrottle(strangerLogEvery, maxThrottledChats),
		strangerSlots: make(chan struct{}, maxStrangerReplies),
	}
}

// NewBot connects to Telegram with the token and makes the bot; localOnly keeps it off the paid model.
func NewBot(token string, allowedChatIDs []int64, orch *agent.Orchestrator, database *db.Database, desk *proposals.Service, localOnly bool) (*Bot, error) {
	if token == "" {
		return nil, fmt.Errorf("telegram token is empty")
	}

	api, err := newAPI(token, tgbotapi.APIEndpoint)
	if err != nil {
		return nil, err
	}

	bot := newBot(api, orch, pgUserStore{pool: database.Pool}, desk, allowedChatIDs)
	bot.api = api
	bot.chatLog = dbChatLog{q: database.Queries}
	bot.ratings = database
	if svc := orch.Bills(); svc != nil {
		bot.bills = svc
	}
	if svc := orch.Attachments(); svc != nil {
		bot.docs = svc
	}
	if bot.bills != nil || bot.docs != nil {
		bot.download = func(ctx context.Context, fileID string) ([]byte, error) { return downloadFile(ctx, api, token, fileID) }
	}
	bot.usePaid = usePaidFor(localOnly)
	return bot, nil
}

// usePaidFor is the choice every turn tells the model router: nothing by default (the
// router decides), false - the local model - when TELEGRAM_LLM=local.
func usePaidFor(localOnly bool) *bool {
	if !localOnly {
		return nil
	}
	local := false
	return &local
}

// newAPI connects to the Bot API. Transport errors embed the request URL, which
// contains the bot token, so nothing the library returns or prints may reach a
// log as it is (redact.go). endpoint has the form of tgbotapi.APIEndpoint.
func newAPI(token, endpoint string) (*tgbotapi.BotAPI, error) {
	// The library prints its own long-poll failures. The logger is a package
	// global: set it before the first call, never while a bot is polling.
	if err := tgbotapi.SetLogger(newLibraryLogger(token)); err != nil {
		return nil, err
	}

	// The client timeout must outlast the 60s long-poll in Start.
	client := newRedactingClient(&http.Client{Timeout: 90 * time.Second}, token)
	api, err := tgbotapi.NewBotAPIWithClient(token, endpoint, client)
	if err != nil {
		// Not every error comes from the client (e.g. a bad response body).
		return nil, redactToken(err, token)
	}
	return api, nil
}

const (
	initialConnectBackoff = 5 * time.Second
	maxConnectBackoff     = 5 * time.Minute
)

// Run connects to Telegram and serves updates until ctx is cancelled. A failed
// connection (network down, connection reset, ...) is retried with exponential
// backoff instead of leaving the bot disabled until the next restart.
func Run(ctx context.Context, token string, allowedChatIDs []int64, orch *agent.Orchestrator, database *db.Database, desk *proposals.Service, localOnly bool) {
	if len(allowedChatIDs) == 0 {
		slog.Warn("TELEGRAM_ALLOWED_CHAT_IDS is empty: the bot answers nobody except /id, which prints the chat id to put there")
	}
	if localOnly {
		slog.Info("Telegram answers from the local model only (TELEGRAM_LLM=local)")
	}

	backoff := initialConnectBackoff
	for {
		bot, err := NewBot(token, allowedChatIDs, orch, database, desk, localOnly)
		if err == nil {
			// What is answered in the app to a conversation shared with this bot is repeated
			// here; the repeat stops with the bot.
			orch.SetReplyMirror(bot.Mirror)
			defer orch.SetReplyMirror(nil)
			// So is the report of a task the server walked in the background (package taskrun).
			orch.SetOutsideNotifier(bot.Notify)
			defer orch.SetOutsideNotifier(nil)
			// And the documents asked for in the app with "прати ми го в Telegram" (papers.go).
			orch.SetPaperSender(bot.SendPaper)
			defer orch.SetPaperSender(nil)
			bot.Start(ctx)
			return
		}

		slog.Error("failed to initialize telegram bot", slog.Any("error", err), slog.Duration("retry_in", backoff))
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, maxConnectBackoff)
	}
}

func (b *Bot) generateDeterministicUUID(chatID int64) uuid.UUID {
	namespace := uuid.Must(uuid.Parse("00000000-0000-0000-0000-000000000000"))
	data := fmt.Appendf(nil, "telegram-chat-%d", chatID)
	// Using NewSHA1 to generate version 5 UUID
	return uuid.NewSHA1(namespace, data)
}

// Start serves the messages and the buttons until ctx ends, then waits for the turns that are under way.
func (b *Bot) Start(ctx context.Context) {
	slog.Info("Starting Telegram bot", slog.String("username", b.api.Self.UserName))
	b.sendMenu()

	u := tgbotapi.NewUpdate(0)
	u.Timeout = 60
	// The presses of the buttons (buttons.go) besides the messages; nothing else is served.
	u.AllowedUpdates = []string{"message", "callback_query"}

	updates := b.api.GetUpdatesChan(u)
	// Without this the long-poll goroutine keeps running after Start returns.
	defer b.api.StopReceivingUpdates()

	for {
		select {
		case <-ctx.Done():
			slog.Info("Stopping Telegram bot")
			b.waitForTurns()
			return
		case update, ok := <-updates:
			if !ok {
				return
			}
			switch {
			case update.Message != nil:
				b.dispatch(ctx, update.Message)
			case update.CallbackQuery != nil:
				b.dispatchCallback(ctx, update.CallbackQuery)
			}
		}
	}
}

// dispatch hands a message to a goroutine of its own. The place in the chat's
// queue is taken here, in the loop that reads the updates, and not in the
// goroutine: goroutines do not reach a lock in the order they were started, so
// two quick messages could be answered the wrong way round.
func (b *Bot) dispatch(ctx context.Context, msg *tgbotapi.Message) {
	if !b.isAllowed(msg.Chat.ID) {
		release, ok := b.admitStranger(msg)
		if !ok {
			return
		}
		b.wg.Add(1)
		go func() {
			defer b.wg.Done()
			defer release()
			defer b.recoverTurn(msg.Chat.ID)
			b.handleMessageIn(ctx, msg, nil)
		}()
		return
	}

	t := b.reserveTurn(msg)
	b.wg.Add(1)
	go func() {
		defer b.wg.Done()
		defer b.recoverTurn(msg.Chat.ID)
		b.handleMessageIn(ctx, msg, t)
	}()
}

// admitStranger decides what a message from a chat that is not allowed costs. Only
// /id is ever answered (it is how the owner finds the id to allow), and then once per
// chat every idReplyEvery, with at most maxStrangerReplies replies in flight; the
// release function frees the place. Anything else is dropped here, without a goroutine,
// and logged at most once per chat every strangerLogEvery.
func (b *Bot) admitStranger(msg *tgbotapi.Message) (release func(), ok bool) {
	chatID := msg.Chat.ID
	now := time.Now()
	if command, _ := parseCommand(msg.Text); command != "id" {
		if b.strangerLog.allow(chatID, now) {
			slog.Warn("unauthorized chat", slog.Int64("id", chatID))
		}
		return nil, false
	}
	if !b.idReplies.allow(chatID, now) {
		return nil, false
	}
	select {
	case b.strangerSlots <- struct{}{}:
		return func() { <-b.strangerSlots }, true
	default:
		return nil, false
	}
}

// recoverTurn stops a panic in one conversation from taking the whole backend
// down: the goroutine of a turn is not covered by the HTTP recovery middleware
// or by River. It must be deferred directly so that recover works.
func (b *Bot) recoverTurn(chatID int64) {
	rcv := recover()
	if rcv == nil {
		return
	}
	slog.Error("panic while handling a Telegram message", "panic", rcv, "chat_id", chatID, "stack", string(debug.Stack()))
	b.sendReply(chatID, "Възникна грешка. Опитай отново.")
}

// waitForTurns gives in-flight turns a short time to notice the cancelled context.
func (b *Bot) waitForTurns() {
	done := make(chan struct{})
	go func() {
		b.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(shutdownGrace):
		slog.Warn("telegram turns still running at shutdown")
	}
}

func (b *Bot) isAllowed(chatID int64) bool {
	_, ok := b.allowed[chatID]
	return ok
}

// modeCommands are the commands of the modes, the buttons of the app (agent/turn_mode.go).
var modeCommands = map[string]string{
	"books":  agent.ModeBooks,
	"web":    agent.ModeWeb,
	"add":    agent.ModeLibrary,
	"notes":  agent.ModeFiles,
	"memory": agent.ModeMemory,
	"style":  agent.ModeStyle,
	"remind": agent.ModeReminder,
}

// modeCommandExample is what the reply to a command with nothing after it shows.
var modeCommandExample = map[string]string{
	"books":  "какво казва Сенека за гнева?",
	"web":    "цената на златото днес",
	"add":    "https://…",
	"notes":  "запиши в бележки.md: …",
	"memory": "запомни, че …",
	"style":  "отсега нататък отговаряй по-кратко",
	"remind": "утре в 9 да платя тока",
}

// parseCommand splits "/cmd@botname args" into ("cmd", "args"). Text that is not
// a command yields an empty command.
func parseCommand(text string) (command, args string) {
	if !strings.HasPrefix(text, "/") {
		return "", text
	}
	head, rest := text, ""
	if i := strings.IndexFunc(text, unicode.IsSpace); i >= 0 {
		head, rest = text[:i], text[i:]
	}
	command = strings.ToLower(strings.TrimPrefix(head, "/"))
	if at := strings.IndexByte(command, '@'); at >= 0 {
		command = command[:at]
	}
	return command, strings.TrimSpace(rest)
}

// unreadableReply answers a message the bot cannot read and that is not a file (unreadableKind).
const unreadableReply = "Това не мога да прочета — пиши ми с текст. Документи и снимки мога да прочета."

// unreadableKind names a message without text and without a file that the person sent to be
// answered: a location, a contact, a poll, a dice, or a kind newer than the library (Bot API 5.5),
// which arrives with nothing the library knows set (a forwarded story, a checklist…). It is ""
// for a sticker (a feeling, not a question) and for the service messages of the chat (a pinned
// message, the auto-delete timer…): no answer there.
func unreadableKind(msg *tgbotapi.Message) string {
	switch {
	case msg.Venue != nil:
		return "venue"
	case msg.Location != nil:
		return "location"
	case msg.Contact != nil:
		return "contact"
	case msg.Poll != nil:
		return "poll"
	case msg.Dice != nil:
		return "dice"
	case msg.Game != nil:
		return "game"
	case msg.Invoice != nil:
		return "invoice"
	}
	silent := msg.Sticker != nil || msg.PinnedMessage != nil || msg.MessageAutoDeleteTimerChanged != nil ||
		len(msg.NewChatMembers) > 0 || msg.LeftChatMember != nil || msg.NewChatTitle != "" ||
		len(msg.NewChatPhoto) > 0 || msg.DeleteChatPhoto || msg.GroupChatCreated ||
		msg.SuperGroupChatCreated || msg.ChannelChatCreated || msg.MigrateToChatID != 0 ||
		msg.MigrateFromChatID != 0 || msg.SuccessfulPayment != nil || msg.ConnectedWebsite != "" ||
		msg.PassportData != nil || msg.ProximityAlertTriggered != nil || msg.VoiceChatScheduled != nil ||
		msg.VoiceChatStarted != nil || msg.VoiceChatEnded != nil || msg.VoiceChatParticipantsInvited != nil
	if silent {
		return ""
	}
	return "unknown"
}

// handleMessageIn serves one message in the place t that reserveTurn gave it
// (nil for a message that needs no place: /id and chats that are not allowed).
func (b *Bot) handleMessageIn(ctx context.Context, msg *tgbotapi.Message, t *turn) {
	chatID := msg.Chat.ID
	command, args := parseCommand(msg.Text)
	if latin, ok := inBulgarian[command]; ok {
		command = latin
	}

	// /id is open to everyone: it is how the owner finds the id to allow.
	if command == "id" {
		if !b.isAllowed(chatID) {
			slog.Warn("unauthorized chat", slog.Int64("id", chatID), slog.String("command", "/id"))
		}
		b.sendReply(chatID, fmt.Sprintf("Chat id: %d", chatID))
		return
	}

	if !b.isAllowed(chatID) {
		slog.Warn("unauthorized chat", slog.Int64("id", chatID))
		return
	}

	// t is never nil here: reserveTurn gives a place to every allowed chat's
	// message that is not /id, and those are the only ones that get this far.
	if !t.wait(ctx) {
		return
	}
	defer t.finish()
	// A message of the person answers or leaves the question that waited: its buttons say nothing more
	// (a press goes through takeAsked before it comes here).
	b.forgetAsked(chatID)

	if !msg.Chat.IsPrivate() {
		b.sendReply(chatID, "Мога да комуникирам само в лични чатове.")
		return
	}
	// A document or a picture: a bill, or a document whose text is attached to the conversation
	// (P164, upload.go).
	upload := msg.Document != nil || len(msg.Photo) > 0
	// A GIF comes with a Document too (Telegram keeps it for old clients): it is a video, not a file to read.
	if msg.Voice != nil || msg.Audio != nil || msg.Video != nil || msg.VideoNote != nil || msg.Animation != nil {
		b.sendReply(chatID, "Гласови съобщения и видео не разбирам — пиши ми с текст. Документи и снимки мога да прочета.")
		return
	}
	if upload && b.bills == nil && b.docs == nil {
		b.sendReply(chatID, "Засега не мога да чета файлове тук. Моля, качвай ги през уеб приложението.")
		return
	}
	if !upload && msg.Text == "" {
		// A location, a contact, a poll… was dropped without a word: the person waited for an answer.
		if kind := unreadableKind(msg); kind != "" {
			slog.Info("telegram message without text", slog.String("kind", kind))
			b.sendReply(chatID, unreadableReply)
		}
		return
	}

	if command == "link" {
		b.handleLink(ctx, chatID, args)
		return
	}

	if err := agent.ValidateUserMessage(msg.Text); err != nil && !upload {
		b.sendReply(chatID, "Съобщението е твърде дълго. Моля, изпрати по-кратко.")
		return
	}

	userID, ok := b.userOf(ctx, chatID)
	if !ok {
		return
	}

	if upload {
		b.handleUpload(ctx, chatID, userID, msg)
		return
	}
	// The message right after a document was attached is about it ("обобщи го").
	afterUpload := b.takeAfterUpload(chatID)
	// And one typed while a photo waits for "Сметка" or "Документ" may be about it (P190).
	if command == "" && b.answerForUploads(ctx, chatID, userID, msg.Text) {
		return
	}

	switch command {
	case "pending", "approve", "reject":
		b.handleProposalCommand(ctx, chatID, userID, command, args)
		return
	}

	// A command of a mode ("/web цената на златото"): the text after it goes down that road
	// (agent/turn_mode.go), as the buttons of the app send it.
	content, mode := msg.Text, ""
	switch command {
	case "start", "help":
		// The list of what she can do: the code answers it (agent/codeanswers/help.go).
		content = "какво можеш?"
	case "reminders":
		// The list of the reminders: the code answers it (agent/codeanswers/reminder.go).
		content = "какви напомняния имам?"
	case "pin":
		// The book of the conversation (agent/codeanswers/pinned_book.go), the button of the app: "/pin <име>"
		// pins it, "/pin" alone says which one is pinned.
		content = "коя книга е закачена?"
		if args != "" {
			content = "закачи книгата " + args
		}
	case "unpin":
		content = "откачи книгата"
	case "diary":
		// Lili's diary (P112): the code answers the words (agent/codeanswers/diary.go).
		content = codeanswers.DiaryQuestion
	case "bot":
		// What the trading bot does (Р4): the code answers the words (agent/codeanswers/bot.go).
		content = codeanswers.BotQuestion
	case "reproach_on":
		// The switch of her reproaches and the reset of the relationship (P163): the code answers the
		// words (agent/codeanswers/relation.go); the reset asks "да" first.
		content = codeanswers.ReproachOnQuestion
	case "reproach_off":
		content = codeanswers.ReproachOffQuestion
	case "relation_reset":
		content = codeanswers.RelationResetAsk
	}
	if m, ok := modeCommands[command]; ok {
		if args == "" {
			b.sendReply(chatID, "Напиши след командата какво искаш, например „/"+command+" "+modeCommandExample[command]+"“.")
			return
		}
		content, mode = args, m
	}
	if content == msg.Text && commandShape.MatchString(command) {
		b.sendReply(chatID, unknownCommand(command))
		return
	}
	b.answerTurn(ctx, chatID, userID, content, mode, afterUpload)
}

// userOf is the backend user of an allowed chat: the one it is linked to, else the user made for
// the chat. A failure is told in the chat, and ok is false.
func (b *Bot) userOf(ctx context.Context, chatID int64) (userID uuid.UUID, ok bool) {
	userID, linked, err := b.store.LinkedUser(ctx, chatID)
	if err != nil {
		slog.Error("Failed to look up telegram user", slog.Any("error", err), slog.Int64("chat_id", chatID))
		b.sendReply(chatID, "Възникна грешка при обработка на потребителя.")
		return uuid.Nil, false
	}
	if !linked {
		userID = b.generateDeterministicUUID(chatID)
		if err := b.store.UpsertUser(ctx, userID); err != nil {
			slog.Error("Failed to upsert telegram user", slog.Any("error", err), slog.Int64("chat_id", chatID))
			b.sendReply(chatID, "Възникна грешка при обработка на потребителя.")
			return uuid.Nil, false
		}
	}
	return userID, true
}

// answerTurn runs one chat turn of the conversation and sends its answer, with 👍/👎 under it
// (P167, rating.go) or "Да"/"Не" when it waits for a yes. afterUpload: the message came right
// after a document was attached (ChatRequest.AfterUpload).
func (b *Bot) answerTurn(ctx context.Context, chatID int64, userID uuid.UUID, content, mode string, afterUpload bool) {
	if !b.acquireSlot(ctx) {
		return
	}
	defer b.releaseSlot()

	turnCtx, cancel := context.WithTimeout(ctx, chatTurnTimeout)
	defer cancel()
	stopTyping := b.keepTyping(turnCtx, chatID)
	defer stopTyping()
	session := api.TelegramSessionID(chatID)
	before := b.newestAnswer(turnCtx, userID, session)
	turn, err := b.processor.ProcessChatTurn(turnCtx, userID, agent.ChatRequest{
		SessionID:   session,
		Content:     content,
		UsePaid:     b.usePaid,
		Mode:        mode,
		AfterUpload: afterUpload,
	})
	// Before anything is sent: a "typing" action that arrives after the reply
	// would show the indicator for another five seconds with nothing coming.
	stopTyping()
	if err != nil {
		if ctx.Err() != nil {
			return // shutting down
		}
		if errors.Is(err, agent.ErrConversationBusy) {
			// The same conversation is open in the app and a long answer there is not
			// finished; nothing of this message was stored.
			slog.Warn("Telegram message dropped: the conversation stayed busy", slog.Int64("chat_id", chatID))
			b.sendReply(chatID, "Разговорът още пише отговор другаде (например във Flet). Опитай пак след малко.")
			return
		}
		slog.Error("Failed to process telegram chat", slog.Any("error", err), slog.Int64("chat_id", chatID))
		b.sendReply(chatID, "Възникна грешка при генерирането на отговор.")
		return
	}
	answer := turn.Answer
	if strings.TrimSpace(answer) == "" && len(turn.Proposals) == 0 && len(turn.Papers) == 0 {
		// Telegram rejects an empty message.
		b.sendReply(chatID, "Не успях да формулирам отговор. Опитай отново.")
		return
	}

	if strings.TrimSpace(answer) != "" {
		text := withNoted(withBooks(answer, turn.Books), turn.Noted)
		markup := yesNoMarkup(text)
		if markup == nil {
			// The answer of this turn is the newest answer of the conversation that was not there
			// before it: the turns of a conversation run one at a time.
			if id := b.newestAnswer(ctx, userID, session); id != uuid.Nil && id != before {
				markup = rateMarkup(id, 0)
			}
		}
		b.sendAnswerWith(chatID, text, markup)
	}
	b.sendPapers(chatID, turn.Papers)
	if len(turn.Proposals) > 0 {
		b.sendProposals(chatID, turn.Proposals)
	}
}

// keepTyping shows "typing..." in the chat at once and repeats it every
// typingEvery until the returned stop function is called or ctx ends. stop may
// be called more than once. It waits (for at most typingStopWait) for a request
// that is already on its way, so nothing is sent after stop returns.
func (b *Bot) keepTyping(ctx context.Context, chatID int64) (stop func()) {
	send := func() {
		_, _ = b.sender.Send(tgbotapi.NewChatAction(chatID, tgbotapi.ChatTyping))
	}
	send()

	done := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		ticker := time.NewTicker(b.typingEvery)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-done:
				return
			case <-ticker.C:
				send()
			}
		}
	}()

	var once sync.Once
	return func() {
		once.Do(func() { close(done) })
		select {
		case <-finished:
		case <-time.After(typingStopWait):
		}
	}
}

// handleProposalCommand serves /pending, /approve <id> and /reject <id>.
func (b *Bot) handleProposalCommand(ctx context.Context, chatID int64, userID uuid.UUID, command, args string) {
	if b.desk == nil {
		b.sendReply(chatID, "Предложенията не са налични.")
		return
	}

	if command == "pending" {
		list, err := b.desk.Pending(ctx, userID)
		if err != nil {
			slog.Error("Failed to list proposals", slog.Any("error", err), slog.Int64("chat_id", chatID))
			b.sendReply(chatID, "Възникна грешка при четенето на предложенията.")
			return
		}
		if len(list) == 0 {
			b.sendReply(chatID, "Няма предложения, които чакат потвърждение.")
			return
		}
		b.sendProposals(chatID, list)
		return
	}

	id, err := strconv.ParseInt(strings.TrimSpace(args), 10, 64)
	if err != nil || id < 1 {
		b.sendReply(chatID, fmt.Sprintf("Кажи кое предложение: /%s <номер>. Списъкът е с /pending.", command))
		return
	}

	decide := b.desk.Approve
	if command == "reject" {
		decide = b.desk.Reject
	}
	p, err := decide(ctx, userID, id)
	if err != nil {
		text, known := codeanswers.ProposalErrorText(err)
		if !known {
			slog.Error("Failed to decide a proposal", slog.Any("error", err), slog.Int64("chat_id", chatID), slog.Int64("proposal_id", id))
		}
		b.sendReply(chatID, text)
		return
	}
	if command == "approve" {
		b.sendReply(chatID, "✅ Запазено: "+p.Summary)
	} else {
		b.sendReply(chatID, "🗑 Отхвърлено: "+p.Summary)
	}
}

// sendProposals sends the list of proposals with a row of buttons for each (buttons.go).
func (b *Bot) sendProposals(chatID int64, list []proposals.Proposal) {
	ids := make([]int64, 0, len(list))
	for _, p := range list {
		ids = append(ids, p.ID)
	}
	b.sendReplyWith(chatID, proposalNotice(list), proposalMarkup(ids))
}

// proposalNotice lists proposals with the commands that decide them.
func proposalNotice(list []proposals.Proposal) string {
	var sb strings.Builder
	sb.WriteString("📝 Чака твоето потвърждение:")
	for _, p := range list {
		fmt.Fprintf(&sb, "\n\n%d. %s", p.ID, p.Summary)
		if warning := externalWarning(p.ExternalSources); warning != "" {
			sb.WriteString("\n" + warning)
		}
		fmt.Fprintf(&sb, "\n/approve %d  ·  /reject %d", p.ID, p.ID)
	}
	return sb.String()
}

// externalWarning tells where the text came from that the proposal may rest on.
func externalWarning(sources []string) string {
	var web, docs bool
	for _, source := range sources {
		switch source {
		case "web_search", "web_fetch":
			web = true
		default:
			docs = true
		}
	}
	switch {
	case web && docs:
		return "⚠️ Предложено след четене на интернет и документи — провери го."
	case web:
		return "⚠️ Предложено след четене на интернет — провери го."
	case docs:
		return "⚠️ Предложено след четене на документи — провери го."
	}
	return ""
}

// handleLink connects the (already authorised) chat to a backend user id.
func (b *Bot) handleLink(ctx context.Context, chatID int64, arg string) {
	uid, err := uuid.Parse(arg)
	if err != nil {
		b.sendReply(chatID, "Невалиден UUID.")
		return
	}

	// A failed lookup must not be read as "not linked yet": relinking on a
	// database hiccup would silently move the chat to another user.
	if _, linked, err := b.store.LinkedUser(ctx, chatID); err != nil {
		slog.Error("Failed to look up telegram link", slog.Any("error", err), slog.Int64("chat_id", chatID))
		b.sendReply(chatID, "Възникна грешка при свързването.")
		return
	} else if linked {
		b.sendReply(chatID, "Вече си свързан.")
		return
	}

	if err := b.store.UpsertUser(ctx, uid); err != nil {
		slog.Error("Failed to upsert user", slog.Any("error", err))
		b.sendReply(chatID, "Грешка при запазване на потребителя.")
		return
	}
	if err := b.store.LinkChat(ctx, chatID, uid); err != nil {
		slog.Error("Failed to link telegram user", slog.Any("error", err))
		b.sendReply(chatID, "Възникна грешка при свързването.")
		return
	}

	slog.Info("telegram chat linked", slog.Int64("chat_id", chatID), slog.String("user_id", uid.String()))
	b.sendReply(chatID, "Успешно свързан с бекенда! Вече имам достъп до твоите документи и памет.")
}

// turn is a place in the queue of one chat. The turns of a chat run one at a
// time, in the order their places were taken.
type turn struct {
	prev <-chan struct{} // closed when the turn before this one has finished
	done chan struct{}   // closed when this turn has finished
	once sync.Once
}

// closedChan is the "turn before" of the first turn of a chat.
var closedChan = func() <-chan struct{} {
	c := make(chan struct{})
	close(c)
	return c
}()

// reserveTurn takes the next place in the queue of msg's chat. It must be called
// in the order the messages arrived, and the place must be used: every turn after
// it waits for it. It returns nil for a message that needs no place - /id, which
// is answered at once, and a chat that is not allowed, which is ignored (and
// gets no entry, so strangers cannot grow the map).
func (b *Bot) reserveTurn(msg *tgbotapi.Message) *turn {
	chatID := msg.Chat.ID
	if !b.isAllowed(chatID) {
		return nil
	}
	if command, _ := parseCommand(msg.Text); command == "id" {
		return nil
	}

	t := &turn{done: make(chan struct{})}
	b.tailsMu.Lock()
	t.prev = b.chatTails[chatID]
	if t.prev == nil {
		t.prev = closedChan
	}
	b.chatTails[chatID] = t.done
	b.tailsMu.Unlock()
	return t
}

// wait blocks until the turn before this one has finished. It gives up when ctx
// is cancelled and then returns false; the place is still handed on, but only
// after the turn before it has finished, so the order of the others holds.
func (t *turn) wait(ctx context.Context) bool {
	select {
	case <-t.prev:
		return true
	case <-ctx.Done():
		go func() {
			<-t.prev
			t.finish()
		}()
		return false
	}
}

// finish hands the place on to the next turn. It may be called more than once.
func (t *turn) finish() { t.once.Do(func() { close(t.done) }) }

func (b *Bot) acquireSlot(ctx context.Context) bool {
	select {
	case b.slots <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

func (b *Bot) releaseSlot() { <-b.slots }

func (b *Bot) sendReply(chatID int64, text string) {
	b.sendReplyWith(chatID, text, nil)
}

// sendReplyWith sends a plain text in parts Telegram takes, with the keyboard under the last
// (nil: none).
func (b *Bot) sendReplyWith(chatID int64, text string, markup any) {
	runes := []rune(text)
	for len(runes) > 0 {
		if utf16Len(runes) <= maxReplyUnits {
			b.sendWith(chatID, string(runes), markup)
			return
		}

		fit := runesWithin(runes, maxReplyUnits)
		splitIndex := fit
		for i := fit; i > 0; i-- {
			if runes[i] == ' ' || runes[i] == '\n' || runes[i] == '\t' {
				splitIndex = i
				break
			}
		}

		b.send(chatID, string(runes[:splitIndex]))

		runes = runes[splitIndex:]
		if len(runes) > 0 && (runes[0] == ' ' || runes[0] == '\n' || runes[0] == '\t') {
			runes = runes[1:]
		}
	}
}

// maxMirroredQuestionRunes cuts the question that is repeated in the chat: it is there to say what
// the answer is about, and a pasted page of text would fill the screen.
const maxMirroredQuestionRunes = 500

// Mirror repeats in the Telegram chat an answer that was given in the app to the conversation
// shared with that chat ("tg-<chat id>"): what the person wrote there, then the answer as any
// other answer of the bot. Without it the Telegram side of the conversation would have gaps -
// only what was written in Telegram - while the app shows everything. agent.ReplyMirror.
//
// Nothing is sent to a chat the bot may not talk to, or that is not linked to this user: the
// session id comes from a request, and "tg-<any number>" must not be a way to write to a
// stranger's chat.
func (b *Bot) Mirror(ctx context.Context, userID uuid.UUID, sessionID, question, answer string, regenerated bool) {
	chatID, ok := api.ParseTelegramSession(sessionID)
	if !ok || !b.isAllowed(chatID) {
		metrics.TelegramMirror.WithLabelValues("not_allowed").Inc()
		return
	}
	linked, isLinked, err := b.store.LinkedUser(ctx, chatID)
	if err != nil {
		metrics.TelegramMirror.WithLabelValues("failed").Inc()
		slog.Error("Failed to look up the telegram link for a mirrored answer", slog.Any("error", err), slog.Int64("chat_id", chatID))
		return
	}
	if !isLinked || linked != userID {
		metrics.TelegramMirror.WithLabelValues("not_linked").Inc()
		return
	}

	if regenerated {
		b.sendReply(chatID, "🔄 Нов отговор на последния въпрос (от приложението):")
	} else {
		b.sendReply(chatID, "📱 Ти (в приложението):\n"+textutil.Cut(strings.TrimSpace(question), maxMirroredQuestionRunes, "…"))
	}
	b.sendAnswer(chatID, answer)
	metrics.TelegramMirror.WithLabelValues("sent").Inc()
}

// Notify sends to the chat of a shared conversation a text the server wrote there on its own (the
// report of a task it walked), with the same checks as Mirror: the chat is allowed and linked to
// the user.
func (b *Bot) Notify(ctx context.Context, userID uuid.UUID, sessionID, text string) {
	chatID, ok := api.ParseTelegramSession(sessionID)
	if !ok || !b.isAllowed(chatID) {
		metrics.TelegramMirror.WithLabelValues("not_allowed").Inc()
		return
	}
	linked, isLinked, err := b.store.LinkedUser(ctx, chatID)
	if err != nil {
		metrics.TelegramMirror.WithLabelValues("failed").Inc()
		slog.Error("Failed to look up the telegram link for a report of a task", slog.Any("error", err), slog.Int64("chat_id", chatID))
		return
	}
	if !isLinked || linked != userID {
		metrics.TelegramMirror.WithLabelValues("not_linked").Inc()
		return
	}
	b.sendAnswer(chatID, text)
	metrics.TelegramMirror.WithLabelValues("sent").Inc()
}

// sendAnswer sends an answer of the model: its Markdown as the HTML Telegram shows (bold, italics,
// code, links), in pieces that each convert on their own (sendPiece). An answer that waits for a
// yes has the buttons "Да" and "Не" under its last piece (buttons.go).
func (b *Bot) sendAnswer(chatID int64, text string) {
	b.sendAnswerWith(chatID, text, yesNoMarkup(text))
}

// lostPiece is said after an answer of which some pieces arrived and one was not confirmed by Telegram.
const lostPiece = "⚠️ Част от този отговор може да не е пристигнала тук. Целият е в приложението."

// sendAnswerWith is sendAnswer with the keyboard under the last piece given (nil: none). When only a part of
// it arrived the person is told: the other pieces came as if nothing was missing (2026-12-31).
func (b *Bot) sendAnswerWith(chatID int64, text string, markup any) {
	pieces := nonEmpty(splitReply(text, maxReplyUnits))
	if got := b.sendPieces(chatID, pieces, markup); got.arrived && got.lost {
		b.send(chatID, lostPiece)
	}
}

// delivery is what became of a text: some of it arrived, some of it was not confirmed by Telegram.
type delivery struct{ arrived, lost bool }

// sendPieces sends the pieces in order, with the keyboard under the last one. After one that is lost the rest
// are sent all the same.
func (b *Bot) sendPieces(chatID int64, pieces []string, markup any) delivery {
	var all delivery
	for i, piece := range pieces {
		var under any
		if i == len(pieces)-1 {
			under = markup
		}
		got := b.sendPiece(chatID, piece, under)
		all.arrived = all.arrived || got.arrived
		all.lost = all.lost || got.lost
	}
	return all
}

// nonEmpty keeps the pieces with more than white space.
func nonEmpty(pieces []string) []string {
	out := pieces[:0:0]
	for _, piece := range pieces {
		if strings.TrimSpace(piece) != "" {
			out = append(out, piece)
		}
	}
	return out
}

// sendPiece sends one piece of an answer, with the keyboard under it (nil: none). When Telegram
// refuses it as markup it cannot parse, it is sent again as the plain text it was; when Telegram
// finds it too long, it is sent in two halves (P82: the piece was only logged and lost), the
// keyboard under the second; any other failure is logged and the piece is not repeated (it may
// have arrived; deliver has repeated what surely has not).
func (b *Bot) sendPiece(chatID int64, piece string, markup any) delivery {
	formatted := markdownToHTML(piece)
	if strings.TrimSpace(formatted) == "" {
		return b.sendWith(chatID, piece, markup)
	}
	msg := tgbotapi.NewMessage(chatID, formatted)
	msg.ParseMode = tgbotapi.ModeHTML
	msg.ReplyMarkup = markup
	sent, err := b.deliver(chatID, msg)
	switch {
	case err == nil:
		b.noteSent(chatID, sent, markup)
		return delivery{arrived: true}
	case refusedMarkup(err):
		slog.Warn("Telegram refused the formatted reply; sending it as plain text", slog.Int64("chat_id", chatID))
		return b.sendWith(chatID, piece, markup)
	case tooLong(err) && utf16Len([]rune(piece)) >= minResplitUnits:
		units := utf16Len([]rune(piece))
		slog.Warn("Telegram found a piece of a reply too long; sending it in two", slog.Int64("chat_id", chatID),
			slog.Int("utf16_units", units))
		// Half of it, and the room splitReply keeps for closing a code block: two pieces.
		return b.sendPieces(chatID, nonEmpty(splitReply(piece, (units+1)/2+len("```")+1)), markup)
	default:
		slog.Error("Failed to send telegram reply", slog.Any("error", err), slog.Int64("chat_id", chatID))
		return delivery{lost: true}
	}
}

const (
	// sendTries is how many times a message Telegram surely did not take is sent, sendRetryPause the wait
	// before the second try (twice as long before the third), and maxRetryAfter the longest wait Telegram may ask for.
	sendTries      = 3
	sendRetryPause = 2 * time.Second
	maxRetryAfter  = time.Minute
)

// deliver sends a message, and again when Telegram surely did not take it: it asked to wait (429), or no
// connection to it was made. After any other failure the message may have arrived, and it is not repeated.
func (b *Bot) deliver(chatID int64, msg tgbotapi.Chattable) (tgbotapi.Message, error) {
	for try := 1; ; try++ {
		sent, err := b.sender.Send(msg)
		wait, again := retryWait(err, try)
		if !again || try == sendTries {
			return sent, err
		}
		slog.Warn("Telegram did not take a message; sending it again", slog.Any("error", err), slog.Int64("chat_id", chatID),
			slog.Duration("wait", wait))
		b.pause(wait)
	}
}

// retryWait tells whether the message that failed with err surely did not arrive, and how long to wait before
// it is sent again.
func retryWait(err error, try int) (time.Duration, bool) {
	var apiErr *tgbotapi.Error
	if errors.As(err, &apiErr) {
		wait := max(time.Duration(apiErr.RetryAfter)*time.Second, sendRetryPause)
		return wait, apiErr.Code == http.StatusTooManyRequests && wait <= maxRetryAfter
	}
	var op *net.OpError
	if errors.As(err, &op) && op.Op == "dial" {
		return time.Duration(try) * sendRetryPause, true
	}
	return 0, false
}

// tooLong reports whether Telegram answered "message is too long".
func tooLong(err error) bool {
	var apiErr *tgbotapi.Error
	return errors.As(err, &apiErr) && apiErr.Code == http.StatusBadRequest &&
		strings.Contains(strings.ToLower(apiErr.Message), "message is too long")
}

// refusedMarkup reports whether Telegram answered "can't parse entities": the HTML of a message
// was not accepted, and the same text without a parse mode would be.
func refusedMarkup(err error) bool {
	var apiErr *tgbotapi.Error
	return errors.As(err, &apiErr) && apiErr.Code == http.StatusBadRequest &&
		strings.Contains(strings.ToLower(apiErr.Message), "parse entities")
}

func (b *Bot) send(chatID int64, text string) {
	b.sendWith(chatID, text, nil)
}

// sendWith sends a plain text with the keyboard under it (nil: none).
func (b *Bot) sendWith(chatID int64, text string, markup any) delivery {
	if utf8.RuneCountInString(text) == 0 {
		return delivery{}
	}
	msg := tgbotapi.NewMessage(chatID, text)
	msg.ReplyMarkup = markup
	sent, err := b.deliver(chatID, msg)
	if err != nil {
		slog.Error("Failed to send telegram reply", slog.Any("error", err), slog.Int64("chat_id", chatID))
		return delivery{lost: true}
	}
	b.noteSent(chatID, sent, markup)
	return delivery{arrived: true}
}

// withBooks adds under an answer a line "📚 …" in italics for each book it rested on, with the chapter and
// the page: the answer names no book (P159) and Telegram, unlike Flet, shows no sources. A title is a file
// name: its Markdown marks are made literal.
func withBooks(answer string, books []string) string {
	if len(books) == 0 {
		return answer
	}
	return strings.TrimRight(answer, " \n\t") + "\n\n📚 _" + strings.Join(literalMarks(books), "_\n📚 _") + "_"
}

// withNoted adds under an answer the line "📅 Запомних: …" in italics when the message told an
// event of the future that was kept (P154). What the event is called is the model's text: its
// Markdown marks are made literal.
func withNoted(answer, noted string) string {
	if strings.TrimSpace(noted) == "" {
		return answer
	}
	return strings.TrimRight(answer, " \n\t") + "\n\n_" + literalMarks([]string{noted})[0] + "_"
}

// literalMarks are the texts with their Markdown marks made literal, so that a star in one cannot
// open a tag.
func literalMarks(texts []string) []string {
	escaped := make([]string, len(texts))
	for i, m := range texts {
		var sb strings.Builder
		for _, r := range m {
			if strings.ContainsRune(escapable, r) {
				sb.WriteRune('\\')
			}
			sb.WriteRune(r)
		}
		escaped[i] = sb.String()
	}
	return escaped
}
