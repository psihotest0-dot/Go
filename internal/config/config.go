package config

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const VectorDimension = 384

// DefaultEmbedModel is the embedding model of the whole system: every vector in
// the database (chunks, memories, the embedding cache) comes from it, and the
// embedding service must run exactly this one - llm.HTTPEmbedder refuses
// answers from any other. It is also the name services/embedder loads. Changing
// it means changing the service, re-embedding everything (cmd/reembed) and, if
// the dimension differs, VectorDimension and the vector(...) columns.
const DefaultEmbedModel = "intfloat/multilingual-e5-small"

// FileCategories are the categories a file can have: the ones the automatic
// classification (retrieval.CategoryManager) chooses from and the ones the
// category endpoint accepts. DefaultFileCategory is what a file gets when no
// other one fits. The Flet client lists them by hand, with their Bulgarian names
// (CATEGORIES in views/files.py): a new category needs a line there too.
var FileCategories = []string{"medicine", "economics", "programming", "law", "psychology", "literature", "philosophy", "self_help", "history", DefaultFileCategory}

const DefaultFileCategory = "general"

// IsFileCategory reports whether name is one of FileCategories.
func IsFileCategory(name string) bool {
	for _, category := range FileCategories {
		if category == name {
			return true
		}
	}
	return false
}

// DefaultListenAddr keeps the API on the loopback interface: identity is a bare
// X-User-ID header and /metrics is unauthenticated, so the server must not be
// reachable from other machines unless LISTEN_ADDR says so explicitly.
const DefaultListenAddr = "127.0.0.1:8080"

// DefaultMaxUploadMB is the upload size limit when MAX_UPLOAD_MB is not set.
const DefaultMaxUploadMB = 500

// DefaultLogMaxMB is the size at which backend.log is rotated (LOG_MAX_MB).
const DefaultLogMaxMB = 10

// DefaultMetricsLogMaxMB is the size at which metrics.log is emptied
// (METRICS_LOG_MAX_MB). It holds only polling (the Prometheus scrapes and the
// client's reads of the Oracle journal and the bot's pings), so nothing is kept.
const DefaultMetricsLogMaxMB = 5

// DefaultLLMSlots is how many completions the model server runs in parallel
// (Lemonade is started with two slots). DefaultLLMBackgroundSlots is the share
// of them background work (summaries, consolidation, distillation) may use.
const (
	DefaultLLMSlots           = 2
	DefaultLLMBackgroundSlots = 1
)

// DefaultEmbedderTimeout is the limit of one call to the embedding service. A
// batch of 64 texts takes 1-3 s on an idle CPU, so this is a wide margin.
const DefaultEmbedderTimeout = 30 * time.Second

// Config is every setting of the server, read once at the start.
type Config struct {
	ListenAddr     string
	MaxUploadBytes int64
	// PromptsDir is an optional directory of prompt templates that override the
	// ones compiled into the binary (internal/prompts). Empty means no override.
	PromptsDir string
	// AutoMigrate applies pending database migrations when the backend starts
	// (AUTO_MIGRATE, on by default). When off, a database that is behind makes the
	// start fail with the command to run (cmd/migrate), so a schema change can be
	// preceded by a backup.
	AutoMigrate bool
	// KeepOriginals keeps the uploaded file in storage/ after it was ingested
	// successfully (KEEP_ORIGINALS, on by default). The original is only needed to
	// ingest the file again (cmd/reingest); search and chat use the text and
	// vectors in the database. When off, the original is deleted as soon as the
	// ingest has finished; a file whose ingest failed keeps it, so it can be tried
	// again.
	KeepOriginals bool
	// LogMaxMB is the size, in megabytes, at which backend.log is rotated
	// (LOG_MAX_MB): the old file is compressed and kept as one backup, so the logs
	// take about this much and no more.
	LogMaxMB int
	// MetricsLogMaxMB is the size, in megabytes, at which metrics.log is emptied
	// (METRICS_LOG_MAX_MB). That file holds the "incoming request" lines of the
	// Prometheus scrapes, of the client's polling of /oracle/decisions and of the bot's /oracle/ping, which
	// would otherwise be most of backend.log; it keeps no backup.
	MetricsLogMaxMB int
	LLMBaseURL      string
	// LLMModel pins the model name sent to the LLM server. Empty means the
	// client asks the server which model it serves.
	LLMModel string
	// LLMSlots is the number of parallel completions the LLM server handles;
	// LLMBackgroundSlots is how many of them background work may occupy.
	LLMSlots           int
	LLMBackgroundSlots int
	// LLMContextTokens is the context window of ONE request, i.e. the server's
	// context divided by its slots (32768 / 2 = 16384). Zero means unknown: the
	// agent then keeps its conservative built-in budgets. The remaining LLM*
	// token fields override a single budget each; zero means "derive it from
	// LLMContextTokens" (see internal/agent/budgets.go).
	LLMContextTokens       int
	LLMAnswerTokens        int
	LLMPromptContextTokens int
	LLMHistoryTokens       int
	LLMHistoryMessages     int
	LLMToolResultTokens    int
	// LLMEnableThinking lets the model reason before it answers in the chat. It
	// is off by default: with Qwen 3.5 9B the reasoning leaked into the answer
	// (a closing </think> with no opening one, followed by a repeated reply) and
	// did not make a Bulgarian conversation better.
	LLMEnableThinking bool
	// LLMTemperature and LLMTopP are sent with every chat request, so the answer
	// style does not depend on how the model server was started. Lemonade starts
	// Qwen 3.5 with temperature 1.0 and top_p 0.95 (Qwen's values for thinking
	// mode); with those the 9B model produced non-words in Bulgarian about
	// 2.5 times as often as with 0.7 and 0.8, measured on 2026-11-02.
	LLMTemperature float32
	LLMTopP        float32
	// LLMPresencePenalty is sent with every chat request (LLM_PRESENCE_PENALTY, 0 to
	// 2). Zero is the default and is not sent at all, so the model server keeps its
	// own setting.
	LLMPresencePenalty float32
	EmbedderURL        string
	// EmbedderTimeout bounds one call to the embedding service, with its cache reads
	// and writes (EMBEDDER_TIMEOUT_SECONDS).
	EmbedderTimeout  time.Duration
	DatabaseURL      string
	TelegramBotToken string
	// TelegramAllowedChatIDs lists the chats the bot may talk to. Empty means
	// nobody: the bot token only controls the bot, not who can write to it.
	TelegramAllowedChatIDs []int64
	EnableAdaptiveSkip     bool
	EnableDistillation     bool
	// FilesDir (FILES_DIR) is the folder of those files, an absolute path outside any
	// folder that is synchronised to the cloud. Default: Lili-files in the home folder.
	FilesDir string
	// PaperworkExe (PAPERWORK_EXE) is the full path of IvodQuiet.exe, the windowless part of Ивод Офис, with which
	// documents are made and changed and a letter with them is opened (internal/paperwork, P202). Empty: off.
	PaperworkExe string
	// MailUser (MAIL_USER) is the Gmail address letters are sent from, MailPassword (MAIL_APP_PASSWORD) its app password -
	// never the one of the account - and MailServer (MAIL_SERVER) another server, "host:port" with TLS from the start.
	// Without the first two a letter is only opened in the browser (internal/letters).
	MailUser, MailPassword, MailServer string
	// WaybackEnabled (WAYBACK_ENABLED) lets web_fetch and save_page
	// and add_to_library read a link that is gone, refuses a program or does not answer from its
	// newest copy in the Wayback Machine of the Internet Archive (internal/agent/web_wayback.go). Off by
	// default: without it nothing changes.
	WaybackEnabled bool
	// TaskPlanEnabled (TASK_PLAN_ENABLED) turns on the plan of a task: the assistant makes a
	// plan of a task with several steps, the server keeps it and checks that a step is done
	// before it is marked so (package taskplan). Off by default: without it nothing changes.
	TaskPlanEnabled bool
	// DigestEnabled (DIGEST_ENABLED) sends the morning digest (P119.2, internal/digest) at DigestAt:
	// the overdue bills and those due in the next days, the reminders of the day, the tasks the server
	// walks - only on a day that has any, into the person's Telegram conversation. Off by default.
	DigestEnabled bool
	// DigestAt (DIGEST_AT, "HH:MM"; empty is 08:30) is the hour of the morning digest, on the clock of
	// the reminders (digest.ParseAt).
	DigestAt string
	// PhotoOCREnabled (PHOTO_OCR_ENABLED) reads a picture of a bill (POST /v1/bills, a photo sent to the
	// Telegram bot) as a phone photo of a page: scaled, the light flattened, the table's rules taken
	// out, read with --psm 6 in the languages of its script (ingest/photo_ocr.go). Off by default: the
	// picture is read as before. The library is never read this way.
	PhotoOCREnabled bool
	// DeepSeekOCREnabled (DEEPSEEK_OCR_ENABLED) reads a picture or a scanned page of a PDF a second time
	// with DeepSeek's OCR, next to Tesseract, and merges the two (ingest/cloud_ocr.go, P172). It needs
	// PAID_LLM_ENABLED and counts against PAID_LLM_DAILY_USD ($0.225 for 1000 pages). Off by default.
	DeepSeekOCREnabled bool
	// DeepSeekOCRPlaces (DEEPSEEK_OCR_PLACES, comma separated) are the places it reads in: library,
	// bills (a photo sent to Telegram is read as a bill first), attachments (the paperclip, a document
	// or picture sent to Telegram). Empty is all three.
	DeepSeekOCRPlaces []string
	// DiaryEnabled (DIARY_ENABLED) turns on the job of Lili's diary (P112, jobs.DiaryWorker): in a
	// quiet conversation the local model finds the person's praise and corrections of her work and
	// writes what she learns about herself; the entries go into her prompt. Off by default: without
	// it no entry is written (the ones there are still shown and used).
	DiaryEnabled bool
	// FutureEventsEnabled (FUTURE_EVENTS_ENABLED) turns on the memory of the future (P154,
	// internal/future): an important event with a day the person tells in the chat is kept, named in
	// the morning digest on its day, and after it Lili asks once how it went (so too after a
	// reminder of an appointment). Off by default: without it nothing is kept or asked.
	FutureEventsEnabled bool
	// BooksLiftEnabled (BOOKS_LIFT_ENABLED) lets the code put passages of the books next to a message
	// they can lift - his mood, his health, a question of knowledge - when nothing else took it
	// (P153, internal/agent/books_lift.go). Off by default: one more short call of the local model.
	BooksLiftEnabled bool
	// BooksLiftSiftEnabled (BOOKS_LIFT_SIFT_ENABLED, with BOOKS_LIFT_ENABLED): the ideas of the books are
	// sifted before they come next to a message of his feelings or his life (P198,
	// internal/agent/books_sift.go), and a job reads for whom every idea is (internal/jobs/book_moments.go).
	// Off by default: the three ideas nearest to the subject come, as before.
	BooksLiftSiftEnabled bool
	// BooksLiftRerankModel (BOOKS_LIFT_RERANK_MODEL) is the reranking model on the local model's
	// server that chooses those passages (P165; measured with bge-reranker-v2-m3-GGUF, which Lemonade
	// must hold pinned: a load that fails there unloads the chat model too). Empty (the default): the
	// order of the search, as before.
	BooksLiftRerankModel string
	// LibraryRerankEnabled (LIBRARY_RERANK_ENABLED): the same model reads the first passages the
	// search of the library finds and chooses the ones the answer is written from (P181,
	// internal/agent/library_rerank.go). It needs BOOKS_LIFT_RERANK_MODEL. Off by default.
	LibraryRerankEnabled bool
	// ThinkAheadEnabled (THINK_AHEAD_ENABLED): a message that tells a plan of his gets a note to
	// picture him a little later doing it (P157, internal/agent/think_ahead.go); the words pick the
	// candidates and one short call of the local model says yes or no. Off by default.
	ThinkAheadEnabled bool
	// ToneNotesEnabled (TONE_NOTES_ENABLED): a message that says how Lili should talk to him ("не ми давай
	// съвети, когато съм уморен") is read by the local model and proposed as a note on how to talk
	// (internal/agent/tone_note.go, P176).
	ToneNotesEnabled bool
	// RouteByModelEnabled (ROUTE_BY_MODEL_ENABLED): the local model chooses where the first round of a
	// question goes - the books, the internet, the list of the library or nowhere - and the broad
	// words of forcedFirstTool step back (P171, internal/agent/route_by_model.go). Off by default.
	RouteByModelEnabled bool
	// RulesLookupCountry (RULES_LOOKUP_ENABLED and RULES_LOOKUP_COUNTRY): when he tells of a step that a rule
	// of this country decides, the rule is searched on the internet before the answer, although he asked
	// nothing (internal/agent/rules_lookup.go). Empty, the default, is off.
	RulesLookupCountry string
	// RelationLevelsEnabled (RELATION_LEVELS_ENABLED): the levels of the relationship (P163). Every
	// night the local model reads the person's messages of the day before (a compliment to her,
	// something personal, a warm moment; jobs/relation_days.go) and the code raises the level one
	// step after 7 days on it with 4 warm ones; a chat message no tool takes gets a note of the level
	// (internal/agent/relation_level.go). Off by default: no day is read and no note is added.
	RelationLevelsEnabled bool
	// RelationCharactersEnabled (RELATION_CHARACTERS_ENABLED, only with RELATION_LEVELS_ENABLED): each of the four
	// levels has its own character in the system prompt (internal/agent/relation_character.go) instead of a note,
	// and she raises the level herself: at least 30 days on it and 3, 3 and 4 evenings when his words brought him
	// closer to her (jobs/relation_closer.go). Off by default.
	RelationCharactersEnabled bool
	// RelationThoughtsEnabled (RELATION_THOUGHTS_ENABLED, only with RELATION_LEVELS_ENABLED): her own
	// thoughts about him (P163, 2026-12-20). After a day is read, the local model writes 1-2 of her
	// thoughts in English and once a week her picture of him; a chat message no tool takes gets
	// them in a note, from level 1. The person's switch of the reproaches (off by default, "включи
	// упреците") lets a day he hurt her show in her thoughts, in one gentle reproach and in a step
	// down of the level; "нулирай връзката" starts it all again. Off by default.
	RelationThoughtsEnabled bool
	// MemoryEmotionEnabled (MEMORY_EMOTION_ENABLED): a periodic job asks the local model how
	// emotionally strong each memory is for him (1-10) and its tone (P155, jobs/memory_emotion.go);
	// the weight takes part in which memories come into the profile and the search. Off by default:
	// no memory is weighed and the order stays by importance alone.
	MemoryEmotionEnabled bool
	// MemoryRaiseEnabled (MEMORY_RAISE_ENABLED, only with MEMORY_EMOTION_ENABLED): she raises a light
	// thing of his herself - an interest or a hobby, weighed light - in the first chat message after a
	// pause, at most once a day, and that one not again until he mentions it (P155,
	// internal/agent/note_raise.go). Off by default.
	MemoryRaiseEnabled bool
	// CuriousRepliesEnabled (CURIOUS_REPLIES_ENABLED): livelier replies (P173,
	// internal/agent/note_curious.go): another rule in the prompt, a question asked for by the code
	// after two replies without one, and a history without her stock phrases for the model.
	// CHAT_QUESTION_EVERY does nothing while it is on. Off by default.
	CuriousRepliesEnabled bool
	// VariedOpeningsEnabled (VARIED_OPENINGS_ENABLED): an answer that begins as two of her last five did is
	// cut before anything of it is shown and asked for once more (internal/agent/worn_opening.go). Off by
	// default.
	VariedOpeningsEnabled bool
	// ExplainLLM (EXPLAIN_LLM) says which model writes an explanation from the library ("не разбирам
	// какво е X", internal/agent/explain.go): "local" or empty (the default) - the local model,
	// even though it is a library question; "health" - the paid one for the subjects of health only
	// (internal/agent/explain_health.go); "deepseek" - the paid one for all of them. Both need
	// PAID_LLM_ENABLED. The button of a conversation in the client still decides first.
	ExplainLLM string
	// GuideLLM (GUIDE_LLM) says which model writes a guide from pages of the internet ("направи ми
	// справочник за …", internal/taskrun/guide_model.go): "local" or empty (the default) - the local
	// model; "deepseek" - the paid one (it needs PAID_LLM_ENABLED).
	GuideLLM string
	// ProjectLLM (PROJECT_LLM) says which model writes the plan of a business ("направи ми бизнес план за
	// …", internal/taskrun/project.go): "local" or empty (the default) - the local model; "deepseek" - the
	// paid one (it needs PAID_LLM_ENABLED).
	ProjectLLM string
	// ProgramLLM (PROGRAM_LLM) says which model writes a small program the person orders ("направи ми
	// програма, която …", internal/taskrun/program.go): "local" or empty (the default) - the local model;
	// "deepseek" - the paid one (it needs PAID_LLM_ENABLED).
	ProgramLLM string
	// CodeLLM (CODE_LLM), WebLLM (WEB_LLM) and AnalyzeLLM (ANALYZE_LLM) say which model answers three kinds
	// of messages in the chat (P197, internal/agent/paid_task.go): code ("напиши ми функция", "провери този
	// код"), an answer from the internet, and the analysis of an attached document. "local" or empty (the
	// default) - the local model; "deepseek" - the paid one (it needs PAID_LLM_ENABLED), which gets the task
	// alone: no profile, memories, diary or conversation. The button of a conversation still decides first.
	CodeLLM    string
	WebLLM     string
	AnalyzeLLM string
	// BookLLM (BOOK_LLM) says which model writes the summary of a whole book of the library ("обобщи
	// книгата …", internal/taskrun/book.go): "local" or empty (the default) - the local model; "deepseek" -
	// the paid one (it needs PAID_LLM_ENABLED).
	BookLLM string
	// CodeProjectLLM (CODE_PROJECT_LLM) says which model answers about a whole project of code attached to a
	// conversation (internal/agent/codeanswers/code_project.go): "deepseek" - the paid one (it needs
	// PAID_LLM_ENABLED), after the person's yes for the folder; "local" or empty (the default) - none, the local
	// model was wrong in nearly half of the trial.
	CodeProjectLLM string
	// OracleToken is the bearer token the trading bot presents to POST
	// /oracle/evaluate (ORACLE_TOKEN). Empty, or shorter than internal/oracle
	// accepts, means the Oracle routes are not served at all.
	OracleToken string
	// BotMetrics (BOT_METRICS) names the /metrics pages of the trading bot that "какво прави
	// ботът?" reads the open positions from: "paper3=http://127.0.0.1:9103/metrics", more of them
	// with commas (oracle.ParseGaugeSources). Empty: the answer says nothing of positions.
	BotMetrics string
	// OracleLLM (ORACLE_LLM) says which model answers the Oracle: "local" (the default,
	// the same model as the chat) or "deepseek" (the paid API; it needs DEEPSEEK_API_KEY).
	// Lower case, "" when not set. OracleLLMModel (ORACLE_LLM_MODEL) names the model at the
	// paid provider; empty means the cheap one.
	OracleLLM      string
	OracleLLMModel string
	// PaidLLMEnabled (PAID_LLM_ENABLED) is the master switch of the paid model: false (the
	// default) keeps everything on the local model, whatever ORACLE_LLM says; true sends
	// to the paid one what ORACLE_LLM leaves to it (the Oracle, unless it says local).
	PaidLLMEnabled bool
	// PaidLLMDailyUSD (PAID_LLM_DAILY_USD) is the most the paid model may cost in a day,
	// estimated at the peak prices; at the limit the Oracle answers HOLD until tomorrow.
	PaidLLMDailyUSD float64
	// PaidLLMModel (PAID_LLM_MODEL) is the model the chat uses at the paid provider (the
	// questions to the library and a conversation sent to the cloud); empty means the cheap one.
	PaidLLMModel string
	// LibraryLLM (LIBRARY_LLM): "local" keeps the questions to the books on the local model even when
	// the paid provider is on; "deepseek" or empty lets them follow it (only the question, the query and
	// the passages go out).
	LibraryLLM string
	// TelegramLLM (TELEGRAM_LLM): "local" keeps every Telegram turn on the local model, even
	// a question to the library; "auto" or empty lets Telegram follow the same rules as the
	// web chat's default (a library question goes to the paid model when LIBRARY_LLM allows).
	TelegramLLM string
	// DeepSeekAPIKey (DEEPSEEK_API_KEY) is the key of the paid API; the web tools use it too.
	// It is never logged.
	DeepSeekAPIKey string
	// ChatQuestionEvery (CHAT_QUESTION_EVERY) is the distance between the replies of Lili that
	// end with a question: every 4th by default, 0 puts the dose off (the rule of the prompt,
	// "end with a statement", then stands alone). See internal/agent/note_closing.go.
	ChatQuestionEvery int
}

// Validate checks the settings that must agree with each other, right after Load and before
// anything starts (plan item P98). err holds every problem that stops the start, all of them at
// once: an unknown model name, where a typo must not choose a model, and the paid model without its
// key. warnings are the combinations that quietly do not work as written (more background slots
// than slots). Load has already warned about a single value it could not read.
func (c *Config) Validate() (warnings []string, err error) {
	var problems []error
	for _, setting := range []struct{ name, value string }{
		{"ORACLE_LLM", c.OracleLLM}, {"LIBRARY_LLM", c.LibraryLLM}, {"EXPLAIN_LLM", c.ExplainLLM}, {"GUIDE_LLM", c.GuideLLM}, {"PROJECT_LLM", c.ProjectLLM}, {"PROGRAM_LLM", c.ProgramLLM},
		{"CODE_LLM", c.CodeLLM}, {"WEB_LLM", c.WebLLM}, {"ANALYZE_LLM", c.AnalyzeLLM}, {"BOOK_LLM", c.BookLLM},
		{"CODE_PROJECT_LLM", c.CodeProjectLLM},
	} {
		switch {
		case setting.value == "", setting.value == "local", setting.value == "deepseek":
		case setting.name == "EXPLAIN_LLM" && setting.value == "health":
		case setting.name == "EXPLAIN_LLM":
			problems = append(problems, fmt.Errorf("%s=%q is not known: use local, health or deepseek", setting.name, setting.value))
		default:
			problems = append(problems, fmt.Errorf("%s=%q is not known: use local or deepseek", setting.name, setting.value))
		}
	}
	switch c.TelegramLLM {
	case "", "auto", "local":
	default:
		problems = append(problems, fmt.Errorf("TELEGRAM_LLM=%q is not known: use auto or local", c.TelegramLLM))
	}
	if c.PaidLLMEnabled && c.DeepSeekAPIKey == "" {
		problems = append(problems, errors.New("PAID_LLM_ENABLED=true needs DEEPSEEK_API_KEY"))
	}

	for _, place := range c.DeepSeekOCRPlaces {
		if !slices.Contains(DeepSeekOCRPlaceNames, place) {
			problems = append(problems, fmt.Errorf("DEEPSEEK_OCR_PLACES: %q is not known: use %s", place, strings.Join(DeepSeekOCRPlaceNames, ",")))
		}
	}
	if c.DeepSeekOCREnabled && !c.PaidLLMEnabled {
		warnings = append(warnings, "DEEPSEEK_OCR_ENABLED=true is ignored: PAID_LLM_ENABLED is not true, the pictures are read by Tesseract alone")
	}

	if (c.MailUser == "") != (c.MailPassword == "") {
		warnings = append(warnings, "MAIL_USER and MAIL_APP_PASSWORD are needed together: letters are only opened in the browser")
	}

	if c.LLMBackgroundSlots > c.LLMSlots {
		warnings = append(warnings, fmt.Sprintf("LLM_BACKGROUND_SLOTS=%d is more than LLM_SLOTS=%d: the background work gets all %d", c.LLMBackgroundSlots, c.LLMSlots, c.LLMSlots))
	}
	return warnings, errors.Join(problems...)
}

// DeepSeekOCRPlaceNames are the places DEEPSEEK_OCR_PLACES can name (ingest.PlaceLibrary,
// PlaceBills, PlaceAttachments).
var DeepSeekOCRPlaceNames = []string{"library", "bills", "attachments"}

// ocrPlaces reads DEEPSEEK_OCR_PLACES: the names, trimmed and in lower case; empty is all of them.
func ocrPlaces(raw string) []string {
	var places []string
	for p := range strings.SplitSeq(raw, ",") {
		if p = strings.ToLower(strings.TrimSpace(p)); p != "" && !slices.Contains(places, p) {
			places = append(places, p)
		}
	}
	if len(places) == 0 {
		return slices.Clone(DeepSeekOCRPlaceNames)
	}
	return places
}

// DefaultChatQuestionEvery is the dose of questions when CHAT_QUESTION_EVERY is not set: a
// reply of four (plan item P49).
const DefaultChatQuestionEvery = 4

// DefaultPaidLLMDailyUSD is the daily limit of the paid model when PAID_LLM_DAILY_USD is
// not set: the cost measured for the Oracle on a day of 40 signals (about $0.02, 2026-11-14)
// plus one dollar, as the owner asked.
const DefaultPaidLLMDailyUSD = 1.0

// parseChatIDs reads a comma, semicolon or space separated list of Telegram chat
// ids. Entries that are not integers are logged and skipped.
func parseChatIDs(raw string) []int64 {
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';' || unicode.IsSpace(r)
	})

	ids := make([]int64, 0, len(fields))
	for _, field := range fields {
		id, err := strconv.ParseInt(field, 10, 64)
		if err != nil {
			slog.Warn("ignoring invalid entry in TELEGRAM_ALLOWED_CHAT_IDS", slog.String("entry", field))
			continue
		}
		ids = append(ids, id)
	}
	return ids
}

// positiveIntEnv reads a positive integer from the environment (see intEnvFrom).
func positiveIntEnv(name string, def int) int { return intEnvFrom(name, def, 1) }

// nonNegativeIntEnv reads a whole number from 0 up from the environment, where 0 is a
// meaningful value (a switch put off); see intEnvFrom.
func nonNegativeIntEnv(name string, def int) int { return intEnvFrom(name, def, 0) }

// intEnvFrom reads an integer of at least least from the environment. An unset variable
// gives def silently; an unparsable or smaller one gives def with a warning.
func intEnvFrom(name string, def, least int) int {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < least {
		slog.Warn("ignoring invalid "+name, slog.String("value", raw), slog.Int("using", def))
		return def
	}
	return n
}

// filesDir is FILES_DIR, or Lili-files in the home folder when it is not set.
func filesDir() string {
	if dir := strings.TrimSpace(os.Getenv("FILES_DIR")); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, "Lili-files")
}

// boolEnv reads a boolean from the environment (true/false/1/0, any case). An
// unset variable gives def silently; an unparsable one gives def with a warning.
// maxUploadMBLimit is the largest MAX_UPLOAD_MB taken: a terabyte.
const maxUploadMBLimit = 1 << 20

func boolEnv(name string, def bool) bool {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return def
	}
	value, err := strconv.ParseBool(raw)
	if err != nil {
		slog.Warn("ignoring invalid "+name, slog.String("value", raw), slog.Bool("using", def))
		return def
	}
	return value
}

// floatEnv reads a number from lo to hi from the environment. An unset variable
// gives def silently; an unparsable, NaN or out-of-range one gives def with a
// warning.
func floatEnv(name string, def, lo, hi float64) float32 {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return float32(def)
	}
	value, err := strconv.ParseFloat(raw, 32)
	if err != nil || math.IsNaN(value) || value < lo || value > hi {
		slog.Warn(fmt.Sprintf("ignoring invalid %s (expected %g to %g)", name, lo, hi), slog.String("value", raw), slog.Float64("using", def))
		return float32(def)
	}
	return float32(value)
}

// Load reads the settings from the environment; a value that makes no sense is logged and its default is
// used.
func Load() *Config {
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		dbURL = "postgres://postgres:postgres@localhost:5432/postgres?sslmode=disable" //nolint:gosec // G101: the development database of docker-compose, not a secret
	}

	// As every other switch (the code review of 2026-11-27: "False" or "FALSE" left them on).
	adaptiveSkip := boolEnv("ENABLE_ADAPTIVE_SKIP", true)
	distillation := boolEnv("ENABLE_DISTILLATION", true)

	listenAddr := strings.TrimSpace(os.Getenv("LISTEN_ADDR"))
	if listenAddr == "" {
		listenAddr = DefaultListenAddr
	}

	maxUploadMB := int64(DefaultMaxUploadMB)
	if raw := strings.TrimSpace(os.Getenv("MAX_UPLOAD_MB")); raw != "" {
		// The bound keeps the bytes (mb << 20) from overflowing; a value over it is a mistake.
		if mb, err := strconv.ParseInt(raw, 10, 64); err == nil && mb > 0 && mb <= maxUploadMBLimit {
			maxUploadMB = mb
		} else {
			slog.Warn("ignoring invalid MAX_UPLOAD_MB", slog.String("value", raw), slog.Int64("using_mb", maxUploadMB))
		}
	}

	return &Config{
		ListenAddr:         listenAddr,
		MaxUploadBytes:     maxUploadMB << 20,
		PromptsDir:         strings.TrimSpace(os.Getenv("PROMPTS_DIR")),
		AutoMigrate:        boolEnv("AUTO_MIGRATE", true),
		KeepOriginals:      boolEnv("KEEP_ORIGINALS", true),
		LogMaxMB:           positiveIntEnv("LOG_MAX_MB", DefaultLogMaxMB),
		MetricsLogMaxMB:    positiveIntEnv("METRICS_LOG_MAX_MB", DefaultMetricsLogMaxMB),
		LLMBaseURL:         os.Getenv("LLM_BASE_URL"),
		LLMModel:           strings.TrimSpace(os.Getenv("LLM_MODEL")),
		LLMSlots:           positiveIntEnv("LLM_SLOTS", DefaultLLMSlots),
		LLMBackgroundSlots: positiveIntEnv("LLM_BACKGROUND_SLOTS", DefaultLLMBackgroundSlots),

		LLMContextTokens:       positiveIntEnv("LLM_CONTEXT_TOKENS", 0),
		LLMAnswerTokens:        positiveIntEnv("LLM_ANSWER_TOKENS", 0),
		LLMPromptContextTokens: positiveIntEnv("LLM_PROMPT_CONTEXT_TOKENS", 0),
		LLMHistoryTokens:       positiveIntEnv("LLM_HISTORY_TOKENS", 0),
		LLMHistoryMessages:     positiveIntEnv("LLM_HISTORY_MESSAGES", 0),
		LLMToolResultTokens:    positiveIntEnv("LLM_TOOL_RESULT_TOKENS", 0),
		LLMEnableThinking:      boolEnv("LLM_ENABLE_THINKING", false),
		LLMTemperature:         floatEnv("LLM_TEMPERATURE", 0.7, 0, 2),
		LLMTopP:                floatEnv("LLM_TOP_P", 0.8, 0.01, 1),
		LLMPresencePenalty:     floatEnv("LLM_PRESENCE_PENALTY", 0, 0, 2),

		EmbedderURL:           os.Getenv("EMBEDDER_URL"),
		EmbedderTimeout:       time.Duration(positiveIntEnv("EMBEDDER_TIMEOUT_SECONDS", int(DefaultEmbedderTimeout/time.Second))) * time.Second,
		DatabaseURL:           dbURL,
		TelegramBotToken:      os.Getenv("TELEGRAM_BOT_TOKEN"),
		EnableAdaptiveSkip:    adaptiveSkip,
		EnableDistillation:    distillation,
		FilesDir:              filesDir(),
		PaperworkExe:          strings.TrimSpace(os.Getenv("PAPERWORK_EXE")),
		MailUser:              strings.TrimSpace(os.Getenv("MAIL_USER")),
		MailPassword:          strings.TrimSpace(os.Getenv("MAIL_APP_PASSWORD")),
		MailServer:            strings.TrimSpace(os.Getenv("MAIL_SERVER")),
		WaybackEnabled:        boolEnv("WAYBACK_ENABLED", false),
		TaskPlanEnabled:       boolEnv("TASK_PLAN_ENABLED", false),
		DigestEnabled:         boolEnv("DIGEST_ENABLED", false),
		DigestAt:              strings.TrimSpace(os.Getenv("DIGEST_AT")),
		PhotoOCREnabled:       boolEnv("PHOTO_OCR_ENABLED", false),
		DeepSeekOCREnabled:    boolEnv("DEEPSEEK_OCR_ENABLED", false),
		DeepSeekOCRPlaces:     ocrPlaces(os.Getenv("DEEPSEEK_OCR_PLACES")),
		DiaryEnabled:          boolEnv("DIARY_ENABLED", false),
		FutureEventsEnabled:   boolEnv("FUTURE_EVENTS_ENABLED", false),
		BooksLiftEnabled:      boolEnv("BOOKS_LIFT_ENABLED", false),
		BooksLiftSiftEnabled:  boolEnv("BOOKS_LIFT_ENABLED", false) && boolEnv("BOOKS_LIFT_SIFT_ENABLED", false),
		BooksLiftRerankModel:  strings.TrimSpace(os.Getenv("BOOKS_LIFT_RERANK_MODEL")),
		LibraryRerankEnabled:  boolEnv("LIBRARY_RERANK_ENABLED", false),
		ThinkAheadEnabled:     boolEnv("THINK_AHEAD_ENABLED", false),
		ToneNotesEnabled:      boolEnv("TONE_NOTES_ENABLED", false),
		RouteByModelEnabled:   boolEnv("ROUTE_BY_MODEL_ENABLED", false),
		RulesLookupCountry:    rulesLookupCountry(),
		RelationLevelsEnabled: boolEnv("RELATION_LEVELS_ENABLED", false),
		RelationCharactersEnabled: boolEnv("RELATION_LEVELS_ENABLED", false) &&
			boolEnv("RELATION_CHARACTERS_ENABLED", false),
		RelationThoughtsEnabled: boolEnv("RELATION_LEVELS_ENABLED", false) &&
			boolEnv("RELATION_THOUGHTS_ENABLED", false),
		MemoryEmotionEnabled: boolEnv("MEMORY_EMOTION_ENABLED", false),
		MemoryRaiseEnabled: boolEnv("MEMORY_EMOTION_ENABLED", false) &&
			boolEnv("MEMORY_RAISE_ENABLED", false),
		CuriousRepliesEnabled: boolEnv("CURIOUS_REPLIES_ENABLED", false),
		VariedOpeningsEnabled: boolEnv("VARIED_OPENINGS_ENABLED", false),
		ExplainLLM:            strings.ToLower(strings.TrimSpace(os.Getenv("EXPLAIN_LLM"))),
		GuideLLM:              strings.ToLower(strings.TrimSpace(os.Getenv("GUIDE_LLM"))),
		ProjectLLM:            strings.ToLower(strings.TrimSpace(os.Getenv("PROJECT_LLM"))),
		ProgramLLM:            strings.ToLower(strings.TrimSpace(os.Getenv("PROGRAM_LLM"))),
		CodeLLM:               strings.ToLower(strings.TrimSpace(os.Getenv("CODE_LLM"))),
		WebLLM:                strings.ToLower(strings.TrimSpace(os.Getenv("WEB_LLM"))),
		AnalyzeLLM:            strings.ToLower(strings.TrimSpace(os.Getenv("ANALYZE_LLM"))),
		BookLLM:               strings.ToLower(strings.TrimSpace(os.Getenv("BOOK_LLM"))),
		CodeProjectLLM:        strings.ToLower(strings.TrimSpace(os.Getenv("CODE_PROJECT_LLM"))),

		TelegramAllowedChatIDs: parseChatIDs(os.Getenv("TELEGRAM_ALLOWED_CHAT_IDS")),
		OracleToken:            strings.TrimSpace(os.Getenv("ORACLE_TOKEN")),
		BotMetrics:             strings.TrimSpace(os.Getenv("BOT_METRICS")),
		OracleLLM:              strings.ToLower(strings.TrimSpace(os.Getenv("ORACLE_LLM"))),
		OracleLLMModel:         strings.TrimSpace(os.Getenv("ORACLE_LLM_MODEL")),
		DeepSeekAPIKey:         strings.TrimSpace(os.Getenv("DEEPSEEK_API_KEY")),
		PaidLLMEnabled:         boolEnv("PAID_LLM_ENABLED", false),
		PaidLLMModel:           strings.TrimSpace(os.Getenv("PAID_LLM_MODEL")),
		LibraryLLM:             strings.ToLower(strings.TrimSpace(os.Getenv("LIBRARY_LLM"))),
		TelegramLLM:            strings.ToLower(strings.TrimSpace(os.Getenv("TELEGRAM_LLM"))),
		PaidLLMDailyUSD:        float64(floatEnv("PAID_LLM_DAILY_USD", DefaultPaidLLMDailyUSD, 0.01, 1000)),
		ChatQuestionEvery:      nonNegativeIntEnv("CHAT_QUESTION_EVERY", DefaultChatQuestionEvery),
	}
}

// rulesLookupCountry is the country of RULES_LOOKUP_COUNTRY while RULES_LOOKUP_ENABLED is true, else "".
func rulesLookupCountry() string {
	if !boolEnv("RULES_LOOKUP_ENABLED", false) {
		return ""
	}
	return strings.TrimSpace(os.Getenv("RULES_LOOKUP_COUNTRY"))
}
