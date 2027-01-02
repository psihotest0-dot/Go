package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/joho/godotenv"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/riverqueue/river"
	"github.com/rs/cors"
	"gopkg.in/natefinch/lumberjack.v2"

	"go-monolith/internal/agent"
	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/api"
	"go-monolith/internal/attachments"
	"go-monolith/internal/background"
	"go-monolith/internal/bills"
	"go-monolith/internal/codebox"
	"go-monolith/internal/codeproject"
	"go-monolith/internal/coderun"
	"go-monolith/internal/config"
	"go-monolith/internal/db"
	"go-monolith/internal/digest"
	"go-monolith/internal/future"
	"go-monolith/internal/ingest"
	"go-monolith/internal/jobs"
	"go-monolith/internal/letters"
	"go-monolith/internal/llm"
	"go-monolith/internal/logfile"
	"go-monolith/internal/oracle"
	"go-monolith/internal/paperwork"
	"go-monolith/internal/prompts"
	"go-monolith/internal/proposals"
	"go-monolith/internal/reminders"
	"go-monolith/internal/retrieval"
	"go-monolith/internal/taskplan"
	"go-monolith/internal/taskrun"
	"go-monolith/internal/telegram"
	"go-monolith/internal/userfiles"
	"go-monolith/internal/webfetch"
)

// LevelFilterHandler writes every record into the log file, and only the errors and the lines about the start
// on the console too.
type LevelFilterHandler struct {
	fileHandler   slog.Handler
	stdoutHandler slog.Handler
}

func (h *LevelFilterHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.fileHandler.Enabled(ctx, level)
}

func (h *LevelFilterHandler) Handle(ctx context.Context, r slog.Record) error {
	if err := h.fileHandler.Handle(ctx, r); err != nil {
		return err
	}
	if r.Level >= slog.LevelError || strings.HasPrefix(r.Message, "server listening on") || r.Message == api.BeyondLoopbackWarning {
		return h.stdoutHandler.Handle(ctx, r)
	}
	return nil
}

func (h *LevelFilterHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &LevelFilterHandler{
		fileHandler:   h.fileHandler.WithAttrs(attrs),
		stdoutHandler: h.stdoutHandler.WithAttrs(attrs),
	}
}

func (h *LevelFilterHandler) WithGroup(name string) slog.Handler {
	return &LevelFilterHandler{
		fileHandler:   h.fileHandler.WithGroup(name),
		stdoutHandler: h.stdoutHandler.WithGroup(name),
	}
}

// summaryShutdownWait is how long shutdown waits for the rolling summaries that chat turns
// started in the background.
const summaryShutdownWait = 15 * time.Second

// backgroundShutdownWait is how long shutdown waits for the loops of the server (package
// background) before it closes the files, River and the database.
const backgroundShutdownWait = 15 * time.Second

// newLogFile is the rotating backend.log. When it reaches maxMB megabytes it is
// compressed and kept as the one backup (backend-<time>.log.gz), so the logs
// never take much more than maxMB. A file that is already larger than the limit
// is rotated on the first write.
//
// The name is made absolute here: lumberjack archives and prunes the old files
// in a goroutine of its own and looks the name up against the current directory
// each time, so a relative name followed a later change of directory and could
// write or delete a backup in the wrong folder.
func newLogFile(name string, maxMB int) *lumberjack.Logger {
	if abs, err := filepath.Abs(name); err == nil {
		name = abs
	}
	return &lumberjack.Logger{
		Filename:   name,
		MaxSize:    maxMB, // megabytes
		MaxBackups: 1,
		Compress:   true,
	}
}

// server is what run puts together. Each part is made by a function of its own, in the order of run, and
// may use only what the ones before it have made; nil stands for what is switched off.
type server struct {
	cfg *config.Config
	// started is when the server started, for the page of the state of the system (P102).
	started               time.Time
	logger, metricsLogger *slog.Logger

	database  *db.Database
	llmClient *llm.LemonadeClient
	embedder  *llm.HTTPEmbedder
	catMgr    *retrieval.CategoryManager
	paid      *llm.Paid
	cloudOCR  *ingest.CloudOCR

	riverClient        *river.Client[pgx.Tx]
	distillationNotice *jobs.DistillationNotice
	loops              *background.Loops

	apiService        *api.API
	retrievalService  *retrieval.RetrievalService
	proposalService   *proposals.Service
	attachmentService *attachments.Service
	toolRegistry      *agent.DefaultToolRegistry
	orchestrator      *agent.Orchestrator

	fileStore     *userfiles.Store
	futureStore   *future.Store
	reminderStore *reminders.Store
	reminderWake  func()
	billService   *bills.Service
	codeProjects  *codeproject.Store
	oracleStore   *oracle.DBStore
	oracleService *oracle.Service
	tradingBot    *oracle.Bot

	// mux takes every request; what it does not know goes to protectedMux, behind the check of the user.
	mux, protectedMux *http.ServeMux

	closers []func()
}

// onClose keeps what is to be closed at the end of the process.
func (s *server) onClose(f func()) { s.closers = append(s.closers, f) }

// close closes it, the last opened first.
func (s *server) close() {
	for _, f := range slices.Backward(s.closers) {
		f()
	}
}

// run starts the server: it only names the parts of the start in their order, since a part may use what those
// before it made, and serves until it is told to stop.
func run() error {
	s := &server{started: time.Now()}
	// One signal-aware context for the whole process: Ctrl+C / SIGTERM cancels
	// it, which stops River and the Telegram bot and starts the HTTP shutdown.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// Also when the start fails half way.
	defer s.close()

	s.readSettings()
	s.openLogs()
	if err := s.checkSettings(); err != nil {
		return err
	}
	if err := s.loadPrompts(); err != nil {
		return err
	}
	logWorkingPaths(s.logger)
	if err := prepareSchema(s.logger, s.cfg); err != nil {
		return err
	}

	startupCtx, startupCancel := context.WithTimeout(context.Background(), 30*time.Second)
	s.onClose(startupCancel)
	if err := s.connect(startupCtx); err != nil {
		return err
	}
	s.openModels(ctx)
	if err := s.openPaid(ctx); err != nil {
		return err
	}
	if err := s.startJobs(ctx, startupCtx); err != nil {
		return err
	}

	s.makeLili()
	s.openFiles()
	s.openLoops(ctx)
	s.withBooks()
	s.withTalk()
	s.withFuture()
	s.startTasks()
	s.startReminders()
	s.startBills(ctx)
	s.startDigest()
	s.startTelegram()

	s.addRoutes()
	s.withPaidModel()
	s.startOracle()
	s.watchServices()
	return s.serve(ctx, s.handler())
}

// readSettings reads .env and the settings.
func (s *server) readSettings() {
	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		fmt.Printf("warning: failed to load .env file: %v\n", err)
	}

	// Read once, right after .env: the size limit of the log file is part of it.
	s.cfg = config.Load()
}

// openLogs opens the log files and makes the logger of the whole server.
func (s *server) openLogs() {
	logFile := newLogFile("backend.log", s.cfg.LogMaxMB)
	s.onClose(func() { logFile.Close() })

	// The Prometheus scrapes ask /metrics every 15 s, the "Бот" tab of the client reads
	// /oracle/decisions and the client looks for a new message every 10 s, and the bot pings
	// /oracle/ping (polled in api/middleware.go); their "incoming request" lines go to their own file, which is emptied at METRICS_LOG_MAX_MB, instead of
	// burying backend.log.
	metricsLog := logfile.NewTruncating("metrics.log", int64(s.cfg.MetricsLogMaxMB)<<20)
	s.onClose(func() { metricsLog.Close() })
	s.metricsLogger = slog.New(slog.NewJSONHandler(metricsLog, nil))

	fileHandler := slog.NewJSONHandler(logFile, nil)
	stdoutHandler := slog.NewJSONHandler(os.Stdout, nil)

	// The context handler adds request_id and user_id to every line logged with a
	// request context, so a failure can be found by the X-Request-ID the client saw.
	s.logger = slog.New(api.NewContextHandler(&LevelFilterHandler{
		fileHandler:   fileHandler,
		stdoutHandler: stdoutHandler,
	}))
	slog.SetDefault(s.logger)

	fmt.Println("Starting server...")
}

// checkSettings stops a start with settings that do not agree.
func (s *server) checkSettings() error {
	s.logger.Info("loaded config", slog.String("db_url", databaseURLForLog(s.cfg.DatabaseURL)))
	// Settings that do not agree stop the start here, all of them in one message, before the
	// database and the jobs (P98); the ones that only turn something off are warnings.
	warnings, err := s.cfg.Validate()
	for _, warning := range warnings {
		s.logger.Warn("settings: " + warning)
	}
	if err != nil {
		return fmt.Errorf("the settings in .env do not agree, fix them and start again:\n%w", err)
	}
	return nil
}

// loadPrompts reads the prompt templates.
func (s *server) loadPrompts() error {
	prompts.Init(s.cfg.PromptsDir)
	if err := prompts.GlobalManager.Preload(prompts.TemplateNames()...); err != nil {
		return fmt.Errorf("failed to preload prompt templates: %w", err)
	}
	if s.cfg.PromptsDir != "" {
		promptsDir, absErr := filepath.Abs(s.cfg.PromptsDir)
		if absErr != nil {
			promptsDir = s.cfg.PromptsDir
		}
		s.logger.Info("prompt templates: files in PROMPTS_DIR override the built-in ones", "dir", promptsDir)
	}
	return nil
}

// connect opens the database.
func (s *server) connect(startupCtx context.Context) error {
	var err error
	s.database, err = db.Connect(startupCtx, s.cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("failed to connect to database: %w", err)
	}
	s.onClose(func() { s.database.Close() })
	return nil
}

// openModels makes the clients of the local model and of the embedder.
func (s *server) openModels(ctx context.Context) {
	s.llmClient = llm.NewLemonadeClient()
	s.embedder = llm.NewHTTPEmbedder(s.database).WithTimeout(s.cfg.EmbedderTimeout)
	// A wrong model is loud here and refused in EmbedTexts; an embedder that is
	// merely not up yet is not fatal, the backend retries on every request.
	if err := s.embedder.CheckModel(ctx); err != nil {
		s.logger.Error("embedding service check failed", slog.Any("error", err))
	} else {
		s.logger.Info("embedding service ready", slog.String("model", config.DefaultEmbedModel))
	}

	var err error
	s.catMgr, err = retrieval.NewCategoryManager(ctx, s.embedder)
	if err != nil {
		s.logger.Error("failed to create category manager", slog.Any("error", err))
		// don't exit, just continue without it if it fails
	}
}

// openPaid makes the paid model and the cloud's OCR; both stay nil when they are off.
func (s *server) openPaid(ctx context.Context) error {
	// The paid model (PAID_LLM_ENABLED): one account and one daily limit for everything that
	// uses it - the Oracle, the questions to the library, the conversations the owner sends
	// to the cloud and the cloud's OCR. The limit survives a restart: what the day has cost is
	// kept in the table paid_llm_spend (and, before that table held it, estimated from the
	// Oracle's journal). It is made before River, whose library job may read in the cloud.
	s.oracleStore = oracle.NewDBStore(s.database.Queries)
	var err error
	s.paid, err = llm.NewPaid(s.cfg, s.logger)
	if err != nil {
		return err
	}
	if s.paid != nil {
		spent, err := oracle.SpentToday(ctx, s.oracleStore, time.Now())
		if err != nil {
			s.logger.Warn("could not work out what the paid model cost today; counting from zero", slog.Any("error", err))
		}
		s.paid.Guard().Resume(ctx, db.NewPaidSpendStore(s.database.Queries), spent)
	}
	// The cloud's OCR (DEEPSEEK_OCR_ENABLED, P172): a picture or a scanned page is read by DeepSeek
	// too, next to Tesseract, in the places of DEEPSEEK_OCR_PLACES; it needs the paid provider.
	if s.cfg.DeepSeekOCREnabled && s.paid != nil {
		s.cloudOCR = ingest.NewCloudOCR(s.paid.Key(), s.paid.Guard(), s.cfg.DeepSeekOCRPlaces)
		s.logger.Warn("pictures and scanned pages are also read by the paid DeepSeek OCR",
			slog.String("places", strings.Join(s.cfg.DeepSeekOCRPlaces, ",")), slog.Float64("daily_limit_usd", s.cfg.PaidLLMDailyUSD))
	}
	return nil
}

// startJobs starts River: the library, the memories, what is done at night.
func (s *server) startJobs(ctx, startupCtx context.Context) error {
	// The notice of a file whose distillation has finished goes to Telegram; who sends it (the
	// orchestrator) is built after River starts, so it is set in makeLili.
	s.distillationNotice = &jobs.DistillationNotice{}
	var err error
	s.riverClient, err = jobs.NewRiverClient(startupCtx, s.database.Pool, s.database, s.llmClient, s.embedder, s.catMgr,
		jobs.Options{DistillationNotice: s.distillationNotice, Diary: s.cfg.DiaryEnabled, RelationLevels: s.cfg.RelationLevelsEnabled,
			RelationCharacters: s.cfg.RelationCharactersEnabled, RelationThoughts: s.cfg.RelationThoughtsEnabled, MemoryEmotion: s.cfg.MemoryEmotionEnabled,
			BookMoments: s.cfg.BooksLiftSiftEnabled, CloudOCR: s.cloudOCR.For(ingest.PlaceLibrary)})
	if err != nil {
		return fmt.Errorf("failed to create river client: %w", err)
	}

	// jobs.NewRiverClient has just brought River's own tables up to date.

	// The job queue and the files by ingest status, for the Grafana dashboard.
	prometheus.MustRegister(jobs.NewStateCollector(s.database.SqlDB))

	jobs.EnqueueIncompleteDistillations(ctx, s.riverClient, s.database)

	if err := s.riverClient.Start(ctx); err != nil {
		return fmt.Errorf("failed to start river client: %w", err)
	}
	s.onClose(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := s.riverClient.Stop(stopCtx); err != nil {
			s.logger.Error("failed to stop river client safely", slog.Any("error", err))
		}
	})
	return nil
}

// makeLili makes the services a turn of the conversation needs, her tools and the orchestrator.
func (s *server) makeLili() {
	s.apiService = api.New(s.database, s.embedder).WithUploadLimit(s.cfg.MaxUploadBytes)

	s.retrievalService = retrieval.NewRetrievalService(s.database, s.embedder)
	s.proposalService = proposals.NewService(s.database, s.retrievalService)
	// Files the user attaches to a conversation (code, a long paste): kept per session,
	// shown in the prompt within a small budget and read in parts by the model.
	// The paperclip also takes documents (PDF, DOCX, EPUB, a picture of text): their text is read
	// as the library reads it and attached (P117).
	// A picture is read as a phone photo of a page first when PHOTO_OCR_ENABLED (the paperclip and
	// the documents sent to Telegram, P164), as the pictures of bills are.
	documentOptions := []ingest.Option{ingest.WithLimits(ingest.Limits{MaxInputBytes: attachments.MaxDocumentBytes})}
	if s.cfg.PhotoOCREnabled {
		documentOptions = append(documentOptions, ingest.WithPhotos())
	}
	documentOptions = append(documentOptions, ingest.WithCloud(s.cloudOCR.For(ingest.PlaceAttachments)))
	s.attachmentService = attachments.NewService(s.database).WithDocuments(ingest.NewManager(documentOptions...))
	s.toolRegistry = agent.NewDefaultToolRegistry(s.retrievalService, s.database, s.proposalService).WithAttachments(s.attachmentService).WithFactModel(s.llmClient)
	s.orchestrator = agent.NewOrchestrator(s.database, s.retrievalService, s.llmClient, s.toolRegistry).WithAttachments(s.attachmentService)
	// The passport of every answer: the way its message went, names and numbers only (P174).
	s.orchestrator.WithPassports(s.cfg.SwitchedOn())
	s.distillationNotice.Set(s.orchestrator.NotifyPerson)
}

// openFiles gives her the files and the pages: the folder of the user, the links for the library, the internet.
func (s *server) openFiles() {
	// The user's own text files (plan item P44). If the folder
	// cannot be opened the server runs without them.
	store, err := userfiles.Open(s.cfg.FilesDir, userfiles.Limits{})
	if err != nil {
		s.logger.Error("the file tools are off: the folder of the user's files cannot be opened", slog.String("dir", s.cfg.FilesDir), slog.Any("error", err))
	} else {
		s.onClose(func() { store.Close() })
		// The button "Запази в библиотеката" of the folder (POST /workspace/files/{name}/library).
		s.fileStore = store.WithLibrary(s.apiService.NewLibraryAdder(s.riverClient))
		s.proposalService.WithFiles(store)
		s.toolRegistry.WithFiles(store)
		s.orchestrator.WithFileTools()
		s.logger.Info("the file tools are on", slog.String("dir", s.cfg.FilesDir))
		s.openPapers(store)
	}

	// The tool that downloads the documents behind the links the user wrote and adds them
	// to the library (plan item P53).
	s.toolRegistry.WithLibraryAdd(agent.NewLibraryFetcher(min(webfetch.DefaultMaxBytes, s.cfg.MaxUploadBytes)), s.apiService.NewLibraryAdder(s.riverClient))
	// web_fetch from this machine first, the paid API after it (plan step 3.1).
	s.toolRegistry.WithLocalWebFetch(agent.NewLocalPageFetcher())
	// The copy in the Wayback Machine when a link cannot be read (internal/agent/web_wayback.go).
	if s.cfg.WaybackEnabled {
		s.toolRegistry.WithWayback()
		s.logger.Info("a link that cannot be read is read from its copy in the Wayback Machine")
	}
}

// openPapers lets her make documents - PDF, Word - and letters with them, when the program for it is there (P202).
func (s *server) openPapers(store *userfiles.Store) {
	if s.cfg.PaperworkExe == "" {
		return
	}
	tool, err := paperwork.New(s.cfg.PaperworkExe)
	if err != nil {
		s.logger.Error("no documents are made: the program is not found", slog.Any("error", err))
		return
	}
	s.attachmentService.WithOriginals(store)
	s.orchestrator.WithPapers(&codeanswers.PaperDesk{Maker: tool, Files: store})
	s.logger.Info("documents are made and changed (P202)", slog.String("program", s.cfg.PaperworkExe))
	s.openLetters()
}

// openLetters lets her send letters after a yes, when there is an address and a password for it. That the password is
// taken is looked at once, without sending anything: the log says it before the first letter does.
func (s *server) openLetters() {
	if s.cfg.MailUser == "" || s.cfg.MailPassword == "" {
		return
	}
	mailer, err := letters.NewMailer(s.cfg.MailUser, s.cfg.MailPassword, s.cfg.MailServer)
	if err != nil {
		s.logger.Error("no letters are sent", slog.Any("error", err))
		return
	}
	s.orchestrator.WithLetters(&codeanswers.LetterDesk{Store: letters.NewStore(s.database), Send: mailer.Send, From: mailer.From()})
	s.logger.Info("letters are sent after a yes")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := mailer.Check(ctx); err != nil {
			s.logger.Error("the mail server does not let us in; letters will not go", slog.Any("error", err))
			return
		}
		s.logger.Info("the mail server takes the password")
	}()
}

// openLoops makes the loops of the server; each part after it starts its own.
func (s *server) openLoops(ctx context.Context) {
	// The loops of the server: cancelled and waited for before the files, River and the database
	// close (P74). The Stop here is for a start that fails after them; a normal shutdown stops
	// them in shutDown, after the HTTP server and before the rolling summaries.
	s.loops = background.New(ctx, s.logger)
	s.onClose(func() { s.loops.Stop(backgroundShutdownWait) })
}

// withBooks switches on what the books do in the conversation.
func (s *server) withBooks() {
	s.orchestrator.WithDistillationStatus(func(ctx context.Context, userID uuid.UUID, since time.Time) ([]jobs.DistillationFile, error) {
		return jobs.DistillationProgress(ctx, s.database, userID, since)
	})
	if s.cfg.BooksLiftEnabled {
		s.orchestrator.WithBooksLift()
		s.logger.Info("the books lift the conversation: passages next to a message they fit (P153)")
		if s.cfg.BooksLiftSiftEnabled {
			s.orchestrator.WithBooksSift()
			s.logger.Info("the ideas of the books are sifted: whom each is for is read in the background, the local model chooses (P198)")
		}
		if s.cfg.BooksLiftRerankModel != "" {
			s.orchestrator.WithBooksLiftRerank(llm.NewReranker(s.cfg.LLMBaseURL, s.cfg.BooksLiftRerankModel))
			s.logger.Info("a reranker chooses the passages of the books next to a message (P165)", "model", s.cfg.BooksLiftRerankModel)
		}
	}
	// The same model finds what a question asks about in a page or a file too long for the conversation
	// (P176, internal/agent/places); without it the words of the question do.
	if s.cfg.BooksLiftRerankModel != "" {
		reranker := llm.NewReranker(s.cfg.LLMBaseURL, s.cfg.BooksLiftRerankModel)
		s.orchestrator.WithPlaceRank(reranker)
		s.toolRegistry.WithPlaceRank(reranker)
		// And it chooses the passages a question to the library is answered from (P181).
		if s.cfg.LibraryRerankEnabled {
			s.toolRegistry.WithLibraryRerank(reranker)
			s.logger.Info("a reranker chooses the passages of the library", "model", s.cfg.BooksLiftRerankModel)
		}
	} else if s.cfg.LibraryRerankEnabled {
		s.logger.Warn("LIBRARY_RERANK_ENABLED does nothing without BOOKS_LIFT_RERANK_MODEL")
	}
}

// withTalk switches on what makes the talk hers: tone, thoughts, the relationship, the diary.
func (s *server) withTalk() {
	if s.cfg.ToneNotesEnabled {
		s.orchestrator.WithToneNotes()
	}
	if s.cfg.ThinkAheadEnabled {
		s.orchestrator.WithThinkAhead()
		s.logger.Info("Lili thinks ahead of a plan he tells (P157)")
	}
	if s.cfg.RouteByModelEnabled {
		s.orchestrator.WithRouteByModel()
		s.logger.Info("the local model chooses the road of a question (P171)")
	}
	if s.cfg.RulesLookupCountry != "" {
		s.orchestrator.WithRulesLookup(s.cfg.RulesLookupCountry)
		s.logger.Info("a rule he may not know is looked up before the answer")
	}
	if s.cfg.RelationLevelsEnabled {
		s.orchestrator.WithRelationLevels()
		s.logger.Info("the levels of the relationship: the days are read at night, the level shows in a note (P163)")
	}
	if s.cfg.RelationCharactersEnabled {
		s.orchestrator.WithRelationCharacters()
		s.logger.Info("each level of the relationship has its own character, and she raises the level herself")
	}
	if s.cfg.RelationThoughtsEnabled {
		s.orchestrator.WithRelationThoughts()
		s.logger.Info("her thoughts about him: written at night, they show in a note; reproaches by the person's switch (P163)")
	}
	if s.cfg.MemoryEmotionEnabled {
		s.logger.Info("the memories are weighed: the weight takes part in which come into the profile (P155)")
	}
	if s.cfg.MemoryRaiseEnabled {
		s.orchestrator.WithMemoryRaise()
		s.logger.Info("Lili raises a light thing of his herself, once, until he mentions it (P155)")
	}
	if s.cfg.CuriousRepliesEnabled {
		s.orchestrator.WithCuriousReplies()
		s.logger.Info("livelier replies: something of her own instead of a wish, and a question after two replies without one (P173)")
	}
	if s.cfg.VariedOpeningsEnabled {
		s.orchestrator.WithVariedOpenings()
		s.logger.Info("the same beginning for the third time in five answers is asked for again")
	}
	if s.cfg.DiaryEnabled {
		s.orchestrator.WithDiary()
		s.logger.Info("Lili's diary is written: praise and corrections in quiet conversations (P112)")
	}
}

// withFuture switches on the memory of the future.
func (s *server) withFuture() {
	// The memory of the future (P154, internal/future): off unless FUTURE_EVENTS_ENABLED.
	if s.cfg.FutureEventsEnabled {
		s.futureStore = future.NewStore(s.database)
		s.orchestrator.WithFuture(s.futureStore, future.NewReader(s.llmClient))
		s.apiService.WithNotedLines(s.futureStore.NotedLines)
		s.logger.Info("the memory of the future is on: events with a day are kept, and Lili asks how they went (P154)")
	}
}

// startTasks switches on the plan of a task and starts the runner of the long ones.
func (s *server) startTasks() {
	// The plan of a task (package taskplan): off unless TASK_PLAN_ENABLED. The server keeps the
	// plan of a conversation and checks that a step is done before it is marked so.
	if s.cfg.TaskPlanEnabled {
		plans := taskplan.NewStore(s.database)
		s.toolRegistry.WithPlans(plans)
		s.orchestrator.WithTaskPlans(plans)
		s.logger.Info("the plan of a task is on")
	}

	// A task over many documents that the server walks itself (package taskrun). It writes its
	// files in the folder of the file tools.
	if s.fileStore == nil {
		s.logger.Error("the tasks of the server stay off: the folder of the user's files cannot be opened")
	} else {
		runPlans := taskplan.NewStore(s.database)
		// The report of a task walked in a conversation shared with Telegram goes to the chat too.
		runner := taskrun.New(s.database, runPlans, s.retrievalService, s.llmClient, s.fileStore).WithNotifier(s.orchestrator.NotifyOutside)
		// A task over the links of a conversation puts each link into the library first.
		runner.WithLinks(s.toolRegistry)
		// A research on the internet reads the pages the search found, from this machine.
		runner.WithPages(s.toolRegistry).WithGuideModel(llm.GuideClient(s.cfg, s.paid, s.logger))
		// The summary of a whole book of the library, by the paid model when BOOK_LLM says so (P197).
		runner.WithBookModel(llm.BookClient(s.cfg, s.paid, s.logger))
		// The plan of a business (P193): the searches are the tools', the sections are the paid model's when
		// PROJECT_LLM says so.
		runner.WithProjects(s.toolRegistry, llm.ProjectClient(s.cfg, s.paid, s.logger))
		// The programs he orders (P194) are tried in a closed container; without Docker they are not offered.
		runner.WithPrograms(codebox.Box{}, llm.ProgramClient(s.cfg, s.paid, s.logger))
		// Python code he attaches to a conversation runs there too.
		s.orchestrator.WithCodeRuns(coderun.New(codebox.Box{}, s.llmClient))
		s.loops.Go("the runner of tasks", "the tasks wait for a restart", runner.Run)
		s.orchestrator.WithTaskRun(runPlans, runner)
		s.logger.Info("the server walks tasks over many documents itself")
	}
}

// startReminders starts the reminders.
func (s *server) startReminders() {
	// The reminders (package reminders). The local model reads a
	// request; the sender writes a reminder into its conversation and sends it to Telegram.
	s.reminderStore = reminders.NewStore(s.database)
	reminderRunner := reminders.NewRunner(s.database, s.reminderStore, s.orchestrator.NotifyOutside)
	s.reminderWake = reminderRunner.Wake
	s.loops.Go("the sender of the reminders", "the reminders wait for a restart", reminderRunner.Run)
	s.orchestrator.WithReminders(s.reminderStore, reminders.NewExtractor(s.llmClient), reminderRunner.Wake)
	s.logger.Info("the reminders are on")
}

// startBills starts the bills: how they are read, their standing payments and the monthly report.
func (s *server) startBills(ctx context.Context) {
	// The bills (package bills). A PDF or a picture of a bill is read by the
	// local model (a bill holds an address and an account: never the paid one), checked against its
	// text and kept after "да"; with the reminders on, its due day gets a reminder.
	// The bills are mostly German: their scans are read with German first, when Tesseract has it
	// (deu.traineddata); the library keeps Bulgarian and English.
	billLangs := ingest.DefaultOCRLanguages
	if ingest.OCRLanguagesInstalled(ctx, bills.OCRLanguages) {
		billLangs = bills.OCRLanguages
	}
	billImages := ingest.NewImageOCRExtractor().WithLanguages(billLangs)
	if s.cfg.PhotoOCREnabled {
		// A photo from the phone is cleaned before it is read (ingest/photo_prep.go).
		billImages = billImages.WithPhotoCleanup()
		s.logger.Info("pictures of bills are read as phone photos of a page")
	}
	billCloud := s.cloudOCR.For(ingest.PlaceBills)
	s.billService = bills.NewService(s.database, ingest.NewPDFExtractor().WithOCRLanguages(billLangs).WithCloud(billCloud),
		billImages.WithCloud(billCloud), bills.NewExtractor(s.llmClient), s.reminderStore, s.reminderWake)
	// The text of an upload that is no bill is attached to the conversation ("какво пише?").
	s.billService.WithAttachments(func(ctx context.Context, userID uuid.UUID, session, name, text string) error {
		_, err := s.attachmentService.Add(ctx, userID, session, name, text)
		return err
	})
	s.orchestrator.WithBills(s.billService)
	// The payments of the standing bills, a few days before each of their days (bills/standing.go).
	s.loops.Go("the payments of the standing bills", "they wait for a restart", s.billService.RunStanding)
	s.loops.Go("the monthly report of the bills", "it waits for a restart", func(ctx context.Context) {
		s.billService.RunReports(ctx, s.orchestrator.NotifyOutside)
	})
	s.logger.Info("the bills are on", "reminders", s.reminderStore != nil, "ocr_languages", billLangs)
}

// startDigest starts the morning digest.
func (s *server) startDigest() {
	// The morning digest (P119.2, internal/digest): off unless DIGEST_ENABLED. The code decides whether
	// the day has anything and writes all of it.
	if s.cfg.DigestEnabled {
		if minute, err := digest.ParseAt(s.cfg.DigestAt); err != nil {
			s.logger.Error("the morning digest stays off", "err", err)
		} else {
			var unpaid digest.UnpaidBills
			if s.billService != nil {
				unpaid = func(ctx context.Context, userID uuid.UUID) ([]bills.Bill, error) {
					list, _, err := s.billService.Unpaid(ctx, userID)
					return list, err
				}
			}
			digestService := digest.New(s.database, minute, unpaid)
			if s.futureStore != nil {
				digestService.WithFuture(s.futureStore)
			}
			s.loops.Go("the morning digest", "it waits for a restart", func(ctx context.Context) {
				digestService.Run(ctx, s.orchestrator.NotifyOutside)
			})
		}
	}
}

// startTelegram starts the Telegram bot.
func (s *server) startTelegram() {
	if s.cfg.TelegramBotToken != "" {
		// telegram.Run returns after the turns it started have ended (waitForTurns): waiting for it
		// is waiting for them.
		s.loops.Go("the telegram bot", "it waits for a restart", func(ctx context.Context) {
			telegram.Run(ctx, s.cfg.TelegramBotToken, s.cfg.TelegramAllowedChatIDs, s.orchestrator, s.database, s.proposalService, s.cfg.TelegramLLM == "local")
		})
	}
}

// addRoutes makes the two routers and adds the routes of the services made so far.
func (s *server) addRoutes() {
	s.mux = http.NewServeMux()
	s.mux.HandleFunc("/healthz", s.apiService.HealthzHandler)
	s.mux.HandleFunc("/metrics", s.apiService.MetricsHandler)

	s.protectedMux = http.NewServeMux()
	s.protectedMux.HandleFunc("/chat/stream", s.orchestrator.HandleStreamChat)
	s.protectedMux.HandleFunc("/chat/regenerate", s.orchestrator.HandleRegenerate)

	s.protectedMux.HandleFunc("/messages", getOrPost(s.apiService.GetMessagesHandler, s.apiService.CreateMessageHandler))

	s.protectedMux.HandleFunc("/memories", getOrPost(s.apiService.GetMemoriesHandler, s.apiService.CreateMemoryHandler))

	s.protectedMux.HandleFunc("/memories/", s.apiService.MemoryByIDHandler)

	// What the model proposes to remember waits here for the user, and the saved
	// global rules can be read and deleted.
	s.proposalService.RegisterRoutes(s.protectedMux)
	s.apiService.RegisterRuleRoutes(s.protectedMux)
	s.apiService.RegisterDiaryRoutes(s.protectedMux)
	s.apiService.RegisterRelationRoutes(s.protectedMux, s.cfg.RelationThoughtsEnabled)
	s.apiService.RegisterSessionRoutes(s.protectedMux)
	s.apiService.RegisterTaskPlanRoutes(s.protectedMux)
	s.apiService.RegisterRatingRoutes(s.protectedMux)
	s.orchestrator.RegisterWayRoutes(s.protectedMux)
	s.attachmentService.RegisterRoutes(s.protectedMux)
	s.codeProjects = codeproject.NewStore(s.database)
	s.codeProjects.RegisterRoutes(s.protectedMux)
	if s.billService != nil {
		s.billService.RegisterRoutes(s.protectedMux)
	}
	if s.fileStore != nil {
		s.fileStore.RegisterRoutes(s.protectedMux)
	}
}

// withPaidModel says which functions the paid model answers.
func (s *server) withPaidModel() {
	// The paid provider and its daily limit are made before River (openPaid); the balance of the
	// account is watched.
	if s.paid != nil {
		s.loops.Go("the balance of the paid account", "it waits for a restart", func(ctx context.Context) {
			llm.WatchBalance(ctx, s.paid.Key(), llm.BalanceInterval, s.logger)
		})
		if client, name, library := llm.ChatClient(s.cfg, s.paid, s.logger); client != nil {
			s.orchestrator.WithPaidModel(client, name, library)
		}
	}
	// A whole project of code attached to a conversation: the paid model answers about it when CODE_PROJECT_LLM
	// says so, after a yes for each folder.
	s.orchestrator.WithCodeProjects(s.codeProjects, llm.CodeProjectClient(s.cfg, s.paid, s.logger))
	// The explanation from the library (step 2.8): EXPLAIN_LLM says whether the local model or
	// the paid one writes it.
	explainCloud := s.cfg.ExplainLLM == "deepseek" && s.paid != nil
	explainHealth := s.cfg.ExplainLLM == "health" && s.paid != nil
	s.orchestrator.WithExplainCloud(explainCloud).WithExplainHealth(explainHealth)
	s.logger.Info("the explanation from the library", slog.Bool("written_by_the_paid_model", explainCloud), slog.Bool("about_health_by_the_paid_model", explainHealth))
	// The single functions of the chat the paid model answers (P197): each has its own switch, and only the task
	// goes out.
	if s.paid != nil {
		tasks := agent.PaidTasks{Code: s.cfg.CodeLLM == "deepseek", Web: s.cfg.WebLLM == "deepseek", Analyze: s.cfg.AnalyzeLLM == "deepseek"}
		s.orchestrator.WithPaidTasks(tasks)
		s.logger.Info("the functions of the chat the paid model answers", slog.Bool("code", tasks.Code), slog.Bool("internet", tasks.Web), slog.Bool("attached_documents", tasks.Analyze))
	}
}

// startOracle makes the Oracle of the trading bot and its routes.
func (s *server) startOracle() {
	// The Oracle: the trading bot's second opinion on a signal (APPROVE / VETO / HOLD).
	// The bot's routes carry their own token and sit outside the user check; without a
	// usable ORACLE_TOKEN they are not served at all. The journal of the answers is read
	// through the ordinary user check.
	oracleModel := llm.OracleClient(s.cfg, s.llmClient, s.paid, s.logger)
	s.oracleService = oracle.NewService(oracleModel, s.oracleStore)
	// The rows of the answers served from memory are written in the background; the shutdown
	// waits for them after the server has stopped (shutDown): a loop that waited at the signal found
	// none yet, while srv.Shutdown still let a request start one (review 2026-12-19, #16).
	oracleHandler := oracle.NewHandler(s.oracleService, s.oracleStore, s.cfg.OracleToken)
	oracleHandler.RegisterReadRoutes(s.protectedMux)
	// What the trading bot does (Р4, Ф8): the page of the state and "какво прави ботът?".
	gauges, err := oracle.ParseGaugeSources(s.cfg.BotMetrics)
	if err != nil {
		s.logger.Warn("a page of the trading bot's metrics is left out", slog.Any("error", err))
	}
	s.tradingBot = oracle.NewBot(s.oracleStore, oracleHandler.Watch(), oracle.TokenUsable(s.cfg.OracleToken), s.started, reminders.Location()).
		WithGauges(gauges)
	s.orchestrator.WithBot(s.tradingBot)
	switch {
	case oracle.TokenUsable(s.cfg.OracleToken):
		oracleHandler.RegisterBotRoutes(s.mux)
		s.logger.Info("Oracle route is on", slog.String("path", "/oracle/evaluate"))
	case s.cfg.OracleToken != "":
		s.logger.Warn("ORACLE_TOKEN is too short: the Oracle route is off", slog.Int("min_length", oracle.MinTokenLength))
	default:
		s.logger.Info("Oracle route is off (ORACLE_TOKEN is not set)")
	}
}

// watchServices makes the page of the state of the system and its watch.
func (s *server) watchServices() {
	// The tabs of Flet (P102): the reminders and the page of the state of the system (the bills
	// are in addRoutes).
	if s.reminderStore != nil {
		reminders.NewRoutes(s.reminderStore, reminders.Location()).Register(s.protectedMux)
	}
	var paidSpent func() float64
	if s.paid != nil {
		paidSpent = s.paid.Guard().Spent
	}
	system := api.NewStatus(s.started,
		api.DatabaseCheck(s.database),
		api.ModelCheck(llm.BaseURL(s.cfg.LLMBaseURL), &http.Client{Timeout: 5 * time.Second}),
		api.EmbedderCheck(s.embedder.CheckModel),
		api.JobsCheck(s.database),
		api.TelegramCheck(s.cfg.TelegramBotToken != ""),
		s.tradingBot.Check(),
		api.PaidCheck(paidSpent, s.cfg.PaidLLMDailyUSD),
		api.BackupCheck(backupDir(), backupInterval(), reminders.Location(), time.Now),
	)
	system.Register(s.protectedMux)
	s.loops.Go("the watch of the services", "nobody is told of a stopped service", func(ctx context.Context) {
		system.Watch(ctx, api.WatchEvery)
	})
}

// handler adds the last routes and puts the checks of every request around them.
func (s *server) handler() http.Handler {
	// File endpoints are served under both /v1/files and /files; see
	// api.RegisterFileRoutes for why both prefixes exist.
	s.apiService.RegisterFileRoutes(s.protectedMux, s.riverClient)

	userMiddleware := api.UserMiddleware(s.database.Pool)

	s.mux.Handle("/", userMiddleware(api.RecordRoute(s.protectedMux)))

	c := cors.New(cors.Options{
		AllowedOrigins: []string{"http://localhost:*", "http://127.0.0.1:*"},
		// PATCH is required by the file category endpoint; without it the
		// preflight for that call fails and the UI never sends the request.
		AllowedMethods: []string{
			http.MethodGet,
			http.MethodPost,
			http.MethodPut,
			http.MethodPatch,
			http.MethodDelete,
			http.MethodOptions,
		},
		// X-User-ID is not a CORS-safelisted header, so the browser preflights
		// every file/memory call. Omitting it here makes the preflight fail and
		// the client reports the endpoint as unreachable even though the handler
		// answers correctly.
		AllowedHeaders: []string{
			"Accept",
			"Content-Type",
			"Authorization",
			"X-Request-ID",
			"X-User-ID",
		},
		ExposedHeaders:   []string{"X-Request-ID"},
		AllowCredentials: true,
	})

	// The API has no token, so a web page must not reach it by DNS rebinding: only
	// requests addressed to this machine by name are served (api.HostCheck).
	allowedHosts := api.AllowedHosts(s.cfg.ListenAddr)
	s.logger.Info("accepted Host names", slog.String("hosts", strings.Join(allowedHosts, ", ")))
	hostCheck := api.HostCheck(allowedHosts)

	return api.Middleware(s.logger, api.WithMetricsLogger(s.metricsLogger))(hostCheck(api.RecoveryMiddleware(s.logger)(c.Handler(api.RecordRoute(s.mux)))))
}

// serve listens until the process is told to stop, or the server fails.
func (s *server) serve(ctx context.Context, handler http.Handler) error {
	// LISTEN_ADDR defaults to loopback only (config.DefaultListenAddr). Bind
	// before announcing the address so that a port already taken by a stale
	// instance is reported as a startup error, not as a fake "listening" line.
	listener, err := net.Listen("tcp", s.cfg.ListenAddr)
	if err != nil {
		return fmt.Errorf("failed to listen on %s (is another instance of the server already running, or is LISTEN_ADDR invalid? check the port with: netstat -ano | findstr :8080): %w", s.cfg.ListenAddr, err)
	}
	addr := listener.Addr().String()
	if api.ListensBeyondLoopback(addr) {
		s.logger.Warn(api.BeyondLoopbackWarning, slog.String("address", addr))
	}

	// No ReadTimeout: it would cut off slow large uploads. Body deadlines are set
	// per request where the body is read (see api.NewHTTPServer).
	srv := api.NewHTTPServer(handler)
	srv.Addr = addr

	srvErr := make(chan error, 1)

	go func() {
		s.logger.Info("server listening on " + addr)
		if err := srv.Serve(listener); err != nil && err != http.ErrServerClosed {
			srvErr <- err
		}
	}()

	select {
	case err := <-srvErr:
		return fmt.Errorf("server failed: %w", err)
	case <-ctx.Done():
		s.logger.Info("shutting down server gracefully...")
	}
	s.shutDown(srv)
	return nil
}

// shutDown ends the requests, the loops and the summaries; what is left open run closes.
func (s *server) shutDown(srv *http.Server) {
	shutdownTimeoutCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := srv.Shutdown(shutdownTimeoutCtx); err != nil {
		s.logger.Error("server shutdown failed", slog.Any("error", err))
	} else {
		s.logger.Info("server stopped gracefully")
		// No request runs any more, so no row of the Oracle's journal starts: the ones on their way
		// are written before the database closes. After a failed shutdown a request may still start
		// one, and a wait then could race it (sync.WaitGroup); those rows may be lost, as before.
		s.oracleService.WaitJournal()
	}

	// The loops end before the summaries are waited for: a turn of the Telegram bot that is still
	// running may start one.
	if s.loops.Stop(backgroundShutdownWait) {
		s.logger.Info("background loops stopped")
	}

	// A rolling summary that is still being written when the database closes is lost
	// (it is made again at the next turn of that chat); give the running ones a moment.
	if !s.orchestrator.WaitForSummaries(summaryShutdownWait) {
		s.logger.Warn("rolling summaries were still running at shutdown; they are made again at the next turn", slog.Duration("waited", summaryShutdownWait))
	}
}

// absPath is the absolute form of a path for the log; the path itself when it
// cannot be resolved.
// getOrPost serves GET with get and POST with post; any other method is a 405.
func getOrPost(get, post http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			get(w, r)
		case http.MethodPost:
			post(w, r)
		default:
			slog.WarnContext(r.Context(), "method not allowed", slog.String("method", r.Method), slog.String("path", r.URL.Path))
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		}
	}
}

func absPath(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	return abs
}

// logWorkingPaths says where the backend is looking for the folders that are
// given relative to the working directory. A backend started from another folder
// (a scheduled task, a shortcut) would otherwise read other migrations and save
// uploads somewhere else without a word.
func logWorkingPaths(logger *slog.Logger) {
	cwd, _ := os.Getwd()
	storage := absPath(api.UploadDir())
	logger.Info("working directory and the folders resolved against it",
		slog.String("cwd", cwd),
		slog.String("migrations", absPath(db.MigrationsDir)),
		slog.String("storage", storage))

	if _, err := os.Stat(api.UploadDir()); err != nil {
		logger.Warn("the storage folder does not exist yet; uploads will create it here. If files were uploaded before, the backend was started from another folder",
			slog.String("storage", storage))
	}
}

// ensureSchema brings the database to the version of the migration files, or
// stops the start when it must not do that by itself. It is separate from the
// database calls so the decision can be tested.
func ensureSchema(logger *slog.Logger, autoMigrate bool, status db.MigrationStatus, apply func() error) error {
	if len(status.Pending) == 0 {
		logger.Info("database schema is up to date", slog.Int64("version", status.Current))
		return nil
	}

	if !autoMigrate {
		return fmt.Errorf("the database is at version %d and %d migrations are pending (%s), but AUTO_MIGRATE is off: "+
			"take a backup (scripts\\backup.ps1), run `go run ./cmd/migrate` from the repository root, then start the backend again",
			status.Current, len(status.Pending), strings.Join(status.Pending, ", "))
	}

	logger.Warn("applying pending database migrations; a backup first is a good idea (AUTO_MIGRATE=false lets you apply them by hand)",
		slog.Int64("from_version", status.Current),
		slog.String("pending", strings.Join(status.Pending, ", ")))
	if err := apply(); err != nil {
		return fmt.Errorf("failed to run migrations: %w", err)
	}
	logger.Info("migrations ran successfully", slog.Int("applied", len(status.Pending)))
	return nil
}

// prepareSchema applies the pending migrations when AUTO_MIGRATE allows it.
func prepareSchema(logger *slog.Logger, cfg *config.Config) error {
	if _, err := os.Stat(db.MigrationsDir); err != nil {
		return fmt.Errorf("the migrations folder %s does not exist: start the backend from the repository root (%w)",
			absPath(db.MigrationsDir), err)
	}

	status, err := db.PendingMigrations(cfg.DatabaseURL)
	if err != nil {
		return err
	}
	return ensureSchema(logger, cfg.AutoMigrate, status, func() error {
		return db.RunMigrations(cfg.DatabaseURL)
	})
}

// backupDir is the folder of the backups as docker-compose.override.yml gives it to the backup
// container: BACKUP_DIR, or ./backups next to the compose file - the root of the repository, where
// the backend is started from (prepareSchema).
func backupDir() string {
	if dir := os.Getenv("BACKUP_DIR"); dir != "" {
		return dir
	}
	return "backups"
}

// backupInterval is how often the backup container writes a dump (DB_BACKUP_INTERVAL_SECONDS, 6 h
// by default, as in docker-compose.override.yml).
func backupInterval() time.Duration {
	if n, err := strconv.Atoi(os.Getenv("DB_BACKUP_INTERVAL_SECONDS")); err == nil && n > 0 {
		return time.Duration(n) * time.Second
	}
	return 6 * time.Hour
}

func main() {
	if err := run(); err != nil {
		slog.Error("fatal error", slog.Any("error", err))
		os.Exit(1)
	}
}

// databaseURLForLog is the address of the database as the log may show it: the password masked, in
// the user part and in the query. A value that is not a URL with a host is not shown at all (the
// code review of 2026-11-27): one url.Parse refused was logged whole, and a "host=... password=..."
// string passes url.Parse as a path, with its password.
func databaseURLForLog(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "(not shown: not a URL)"
	}
	if q := u.Query(); q.Has("password") {
		q.Set("password", "xxxxx")
		u.RawQuery = q.Encode()
	}
	return u.Redacted()
}
