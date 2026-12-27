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
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/joho/godotenv"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/rs/cors"
	"gopkg.in/natefinch/lumberjack.v2"

	"go-monolith/internal/agent"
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
	"go-monolith/internal/llm"
	"go-monolith/internal/logfile"
	"go-monolith/internal/oracle"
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

func run() error {
	// When the server started, for the page of the state of the system (P102).
	started := time.Now()
	// One signal-aware context for the whole process: Ctrl+C / SIGTERM cancels
	// it, which stops River and the Telegram bot and starts the HTTP shutdown.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		fmt.Printf("warning: failed to load .env file: %v\n", err)
	}

	// Read once, right after .env: the size limit of the log file is part of it.
	cfg := config.Load()

	logFile := newLogFile("backend.log", cfg.LogMaxMB)
	defer logFile.Close()

	// The Prometheus scrapes ask /metrics every 15 s, and the "Бот" tab of the client
	// reads /oracle/decisions every 10 s, and the bot pings /oracle/ping (api.polledPaths); their "incoming request"
	// lines go to their own file, which is emptied at METRICS_LOG_MAX_MB, instead of
	// burying backend.log.
	metricsLog := logfile.NewTruncating("metrics.log", int64(cfg.MetricsLogMaxMB)<<20)
	defer metricsLog.Close()
	metricsLogger := slog.New(slog.NewJSONHandler(metricsLog, nil))

	fileHandler := slog.NewJSONHandler(logFile, nil)
	stdoutHandler := slog.NewJSONHandler(os.Stdout, nil)

	// The context handler adds request_id and user_id to every line logged with a
	// request context, so a failure can be found by the X-Request-ID the client saw.
	logger := slog.New(api.NewContextHandler(&LevelFilterHandler{
		fileHandler:   fileHandler,
		stdoutHandler: stdoutHandler,
	}))
	slog.SetDefault(logger)

	fmt.Println("Starting server...")

	logger.Info("loaded config", slog.String("db_url", databaseURLForLog(cfg.DatabaseURL)))
	// Settings that do not agree stop the start here, all of them in one message, before the
	// database and the jobs (P98); the ones that only turn something off are warnings.
	warnings, err := cfg.Validate()
	for _, warning := range warnings {
		logger.Warn("settings: " + warning)
	}
	if err != nil {
		return fmt.Errorf("the settings in .env do not agree, fix them and start again:\n%w", err)
	}

	prompts.Init(cfg.PromptsDir)
	if err := prompts.GlobalManager.Preload(prompts.TemplateNames()...); err != nil {
		return fmt.Errorf("failed to preload prompt templates: %w", err)
	}
	if cfg.PromptsDir != "" {
		promptsDir, absErr := filepath.Abs(cfg.PromptsDir)
		if absErr != nil {
			promptsDir = cfg.PromptsDir
		}
		logger.Info("prompt templates: files in PROMPTS_DIR override the built-in ones", "dir", promptsDir)
	}

	logWorkingPaths(logger)
	if err := prepareSchema(logger, cfg); err != nil {
		return err
	}

	startupCtx, startupCancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer startupCancel()

	database, err := db.Connect(startupCtx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("failed to connect to database: %w", err)
	}
	defer database.Close()

	llmClient := llm.NewLemonadeClient()
	embedder := llm.NewHTTPEmbedder(database).WithTimeout(cfg.EmbedderTimeout)
	// A wrong model is loud here and refused in EmbedTexts; an embedder that is
	// merely not up yet is not fatal, the backend retries on every request.
	if err := embedder.CheckModel(ctx); err != nil {
		logger.Error("embedding service check failed", slog.Any("error", err))
	} else {
		logger.Info("embedding service ready", slog.String("model", config.DefaultEmbedModel))
	}

	catMgr, err := retrieval.NewCategoryManager(ctx, embedder)
	if err != nil {
		logger.Error("failed to create category manager", slog.Any("error", err))
		// don't exit, just continue without it if it fails
	}

	// The paid model (PAID_LLM_ENABLED): one account and one daily limit for everything that
	// uses it - the Oracle, the questions to the library, the conversations the owner sends
	// to the cloud and the cloud's OCR. The limit survives a restart: what the day has cost is
	// kept in the table paid_llm_spend (and, before that table held it, estimated from the
	// Oracle's journal). It is made before River, whose library job may read in the cloud.
	oracleStore := oracle.NewDBStore(database.Queries)
	paid, err := llm.NewPaid(cfg, logger)
	if err != nil {
		return err
	}
	if paid != nil {
		spent, err := oracle.SpentToday(ctx, oracleStore, time.Now())
		if err != nil {
			logger.Warn("could not work out what the paid model cost today; counting from zero", slog.Any("error", err))
		}
		paid.Guard().Resume(ctx, db.NewPaidSpendStore(database.Queries), spent)
	}
	// The cloud's OCR (DEEPSEEK_OCR_ENABLED, P172): a picture or a scanned page is read by DeepSeek
	// too, next to Tesseract, in the places of DEEPSEEK_OCR_PLACES; it needs the paid provider.
	var cloudOCR *ingest.CloudOCR
	if cfg.DeepSeekOCREnabled && paid != nil {
		cloudOCR = ingest.NewCloudOCR(paid.Key(), paid.Guard(), cfg.DeepSeekOCRPlaces)
		logger.Warn("pictures and scanned pages are also read by the paid DeepSeek OCR",
			slog.String("places", strings.Join(cfg.DeepSeekOCRPlaces, ",")), slog.Float64("daily_limit_usd", cfg.PaidLLMDailyUSD))
	}

	// The notice of a file whose distillation has finished goes to Telegram; who sends it (the
	// orchestrator) is built after River starts, so it is set below.
	distillationNotice := &jobs.DistillationNotice{}
	riverClient, err := jobs.NewRiverClient(startupCtx, database.Pool, database, llmClient, embedder, catMgr,
		jobs.Options{DistillationNotice: distillationNotice, Diary: cfg.DiaryEnabled, RelationLevels: cfg.RelationLevelsEnabled,
			RelationThoughts: cfg.RelationThoughtsEnabled, MemoryEmotion: cfg.MemoryEmotionEnabled,
			BookMoments: cfg.BooksLiftSiftEnabled, CloudOCR: cloudOCR.For(ingest.PlaceLibrary)})
	if err != nil {
		return fmt.Errorf("failed to create river client: %w", err)
	}

	// jobs.NewRiverClient has just brought River's own tables up to date.

	// The job queue and the files by ingest status, for the Grafana dashboard.
	prometheus.MustRegister(jobs.NewStateCollector(database.SqlDB))

	jobs.EnqueueIncompleteDistillations(ctx, riverClient, database)

	if err := riverClient.Start(ctx); err != nil {
		return fmt.Errorf("failed to start river client: %w", err)
	}
	defer func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := riverClient.Stop(stopCtx); err != nil {
			logger.Error("failed to stop river client safely", slog.Any("error", err))
		}
	}()

	apiService := api.New(database, embedder).WithUploadLimit(cfg.MaxUploadBytes)

	retrievalService := retrieval.NewRetrievalService(database, embedder)
	proposalService := proposals.NewService(database, retrievalService)
	// Files the user attaches to a conversation (code, a long paste): kept per session,
	// shown in the prompt within a small budget and read in parts by the model.
	// The paperclip also takes documents (PDF, DOCX, EPUB, a picture of text): their text is read
	// as the library reads it and attached (P117).
	// A picture is read as a phone photo of a page first when PHOTO_OCR_ENABLED (the paperclip and
	// the documents sent to Telegram, P164), as the pictures of bills are.
	documentOptions := []ingest.Option{ingest.WithLimits(ingest.Limits{MaxInputBytes: attachments.MaxDocumentBytes})}
	if cfg.PhotoOCREnabled {
		documentOptions = append(documentOptions, ingest.WithPhotos())
	}
	documentOptions = append(documentOptions, ingest.WithCloud(cloudOCR.For(ingest.PlaceAttachments)))
	attachmentService := attachments.NewService(database).WithDocuments(ingest.NewManager(documentOptions...))
	toolRegistry := agent.NewDefaultToolRegistry(retrievalService, database, proposalService).WithAttachments(attachmentService).WithFactModel(llmClient)
	orchestrator := agent.NewOrchestrator(database, retrievalService, llmClient, toolRegistry).WithAttachments(attachmentService)
	// The passport of every answer: the way its message went, names and numbers only (P174).
	orchestrator.WithPassports(cfg.SwitchedOn())
	distillationNotice.Set(orchestrator.NotifyPerson)

	// The user's own text files (plan item P44). If the folder
	// cannot be opened the server runs without them.
	var fileStore *userfiles.Store
	store, err := userfiles.Open(cfg.FilesDir, userfiles.Limits{})
	if err != nil {
		logger.Error("the file tools are off: the folder of the user's files cannot be opened", slog.String("dir", cfg.FilesDir), slog.Any("error", err))
	} else {
		defer store.Close()
		// The button "Запази в библиотеката" of the folder (POST /workspace/files/{name}/library).
		fileStore = store.WithLibrary(apiService.NewLibraryAdder(riverClient))
		proposalService.WithFiles(store)
		toolRegistry.WithFiles(store)
		orchestrator.WithFileTools()
		logger.Info("the file tools are on", slog.String("dir", cfg.FilesDir))
	}

	// The tool that downloads the documents behind the links the user wrote and adds them
	// to the library (plan item P53).
	toolRegistry.WithLibraryAdd(agent.NewLibraryFetcher(min(webfetch.DefaultMaxBytes, cfg.MaxUploadBytes)), apiService.NewLibraryAdder(riverClient))
	// web_fetch from this machine first, the paid API after it (plan step 3.1).
	toolRegistry.WithLocalWebFetch(agent.NewLocalPageFetcher())
	// The copy in the Wayback Machine when a link cannot be read (internal/agent/web_wayback.go).
	if cfg.WaybackEnabled {
		toolRegistry.WithWayback()
		logger.Info("a link that cannot be read is read from its copy in the Wayback Machine")
	}

	// The loops of the server: cancelled and waited for before the files, River and the database
	// close (P74). The deferred Stop is for a start that fails after them; a normal shutdown stops
	// them below, after the HTTP server and before the rolling summaries.
	loops := background.New(ctx, logger)
	defer loops.Stop(backgroundShutdownWait)

	orchestrator.WithDistillationStatus(func(ctx context.Context, userID uuid.UUID, since time.Time) ([]jobs.DistillationFile, error) {
		return jobs.DistillationProgress(ctx, database, userID, since)
	})
	if cfg.BooksLiftEnabled {
		orchestrator.WithBooksLift()
		logger.Info("the books lift the conversation: passages next to a message they fit (P153)")
		if cfg.BooksLiftSiftEnabled {
			orchestrator.WithBooksSift()
			logger.Info("the ideas of the books are sifted: whom each is for is read in the background, the local model chooses (P198)")
		}
		if cfg.BooksLiftRerankModel != "" {
			orchestrator.WithBooksLiftRerank(llm.NewReranker(cfg.LLMBaseURL, cfg.BooksLiftRerankModel))
			logger.Info("a reranker chooses the passages of the books next to a message (P165)", "model", cfg.BooksLiftRerankModel)
		}
	}
	// The same model finds what a question asks about in a page or a file too long for the conversation
	// (P176, internal/agent/places); without it the words of the question do.
	if cfg.BooksLiftRerankModel != "" {
		reranker := llm.NewReranker(cfg.LLMBaseURL, cfg.BooksLiftRerankModel)
		orchestrator.WithPlaceRank(reranker)
		toolRegistry.WithPlaceRank(reranker)
		// And it chooses the passages a question to the library is answered from (P181).
		if cfg.LibraryRerankEnabled {
			toolRegistry.WithLibraryRerank(reranker)
			logger.Info("a reranker chooses the passages of the library", "model", cfg.BooksLiftRerankModel)
		}
	} else if cfg.LibraryRerankEnabled {
		logger.Warn("LIBRARY_RERANK_ENABLED does nothing without BOOKS_LIFT_RERANK_MODEL")
	}
	if cfg.ToneNotesEnabled {
		orchestrator.WithToneNotes()
	}
	if cfg.ThinkAheadEnabled {
		orchestrator.WithThinkAhead()
		logger.Info("Lili thinks ahead of a plan he tells (P157)")
	}
	if cfg.RouteByModelEnabled {
		orchestrator.WithRouteByModel()
		logger.Info("the local model chooses the road of a question (P171)")
	}
	if cfg.RelationLevelsEnabled {
		orchestrator.WithRelationLevels()
		logger.Info("the levels of the relationship: the days are read at night, the level shows in a note (P163)")
	}
	if cfg.RelationThoughtsEnabled {
		orchestrator.WithRelationThoughts()
		logger.Info("her thoughts about him: written at night, they show in a note; reproaches by the person's switch (P163)")
	}
	if cfg.MemoryEmotionEnabled {
		logger.Info("the memories are weighed: the weight takes part in which come into the profile (P155)")
	}
	if cfg.MemoryRaiseEnabled {
		orchestrator.WithMemoryRaise()
		logger.Info("Lili raises a light thing of his herself, once, until he mentions it (P155)")
	}
	if cfg.CuriousRepliesEnabled {
		orchestrator.WithCuriousReplies()
		logger.Info("livelier replies: something of her own instead of a wish, and a question after two replies without one (P173)")
	}
	if cfg.VariedOpeningsEnabled {
		orchestrator.WithVariedOpenings()
		logger.Info("the same beginning for the third time in five answers is asked for again")
	}
	if cfg.DiaryEnabled {
		orchestrator.WithDiary()
		logger.Info("Lili's diary is written: praise and corrections in quiet conversations (P112)")
	}
	// The memory of the future (P154, internal/future): off unless FUTURE_EVENTS_ENABLED.
	var futureStore *future.Store
	if cfg.FutureEventsEnabled {
		futureStore = future.NewStore(database)
		orchestrator.WithFuture(futureStore, future.NewReader(llmClient))
		apiService.WithNotedLines(futureStore.NotedLines)
		logger.Info("the memory of the future is on: events with a day are kept, and Lili asks how they went (P154)")
	}
	// The plan of a task (package taskplan): off unless TASK_PLAN_ENABLED. The server keeps the
	// plan of a conversation and checks that a step is done before it is marked so.
	if cfg.TaskPlanEnabled {
		plans := taskplan.NewStore(database)
		toolRegistry.WithPlans(plans)
		orchestrator.WithTaskPlans(plans)
		logger.Info("the plan of a task is on")
	}

	// A task over many documents that the server walks itself (package taskrun). It writes its
	// files in the folder of the file tools.
	if fileStore == nil {
		logger.Error("the tasks of the server stay off: the folder of the user's files cannot be opened")
	} else {
		runPlans := taskplan.NewStore(database)
		// The report of a task walked in a conversation shared with Telegram goes to the chat too.
		runner := taskrun.New(database, runPlans, retrievalService, llmClient, fileStore).WithNotifier(orchestrator.NotifyOutside)
		// A task over the links of a conversation puts each link into the library first.
		runner.WithLinks(toolRegistry)
		// A research on the internet reads the pages the search found, from this machine.
		runner.WithPages(toolRegistry).WithGuideModel(llm.GuideClient(cfg, paid, logger))
		// The summary of a whole book of the library, by the paid model when BOOK_LLM says so (P197).
		runner.WithBookModel(llm.BookClient(cfg, paid, logger))
		// The plan of a business (P193): the searches are the tools', the sections are the paid model's when
		// PROJECT_LLM says so.
		runner.WithProjects(toolRegistry, llm.ProjectClient(cfg, paid, logger))
		// The programs he orders (P194) are tried in a closed container; without Docker they are not offered.
		runner.WithPrograms(codebox.Box{}, llm.ProgramClient(cfg, paid, logger))
		// Python code he attaches to a conversation runs there too.
		orchestrator.WithCodeRuns(coderun.New(codebox.Box{}, llmClient))
		loops.Go("the runner of tasks", "the tasks wait for a restart", runner.Run)
		orchestrator.WithTaskRun(runPlans, runner)
		logger.Info("the server walks tasks over many documents itself")
	}

	// The reminders (package reminders). The local model reads a
	// request; the sender writes a reminder into its conversation and sends it to Telegram.
	var reminderStore *reminders.Store
	var reminderWake func()
	reminderStore = reminders.NewStore(database)
	reminderRunner := reminders.NewRunner(database, reminderStore, orchestrator.NotifyOutside)
	reminderWake = reminderRunner.Wake
	loops.Go("the sender of the reminders", "the reminders wait for a restart", reminderRunner.Run)
	orchestrator.WithReminders(reminderStore, reminders.NewExtractor(llmClient), reminderRunner.Wake)
	logger.Info("the reminders are on")

	// The bills (package bills). A PDF or a picture of a bill is read by the
	// local model (a bill holds an address and an account: never the paid one), checked against its
	// text and kept after "да"; with the reminders on, its due day gets a reminder.
	var billService *bills.Service
	// The bills are mostly German: their scans are read with German first, when Tesseract has it
	// (deu.traineddata); the library keeps Bulgarian and English.
	billLangs := ingest.DefaultOCRLanguages
	if ingest.OCRLanguagesInstalled(ctx, bills.OCRLanguages) {
		billLangs = bills.OCRLanguages
	}
	billImages := ingest.NewImageOCRExtractor().WithLanguages(billLangs)
	if cfg.PhotoOCREnabled {
		// A photo from the phone is cleaned before it is read (ingest/photo_prep.go).
		billImages = billImages.WithPhotoCleanup()
		logger.Info("pictures of bills are read as phone photos of a page")
	}
	billCloud := cloudOCR.For(ingest.PlaceBills)
	billService = bills.NewService(database, ingest.NewPDFExtractor().WithOCRLanguages(billLangs).WithCloud(billCloud),
		billImages.WithCloud(billCloud), bills.NewExtractor(llmClient), reminderStore, reminderWake)
	// The text of an upload that is no bill is attached to the conversation ("какво пише?").
	billService.WithAttachments(func(ctx context.Context, userID uuid.UUID, session, name, text string) error {
		_, err := attachmentService.Add(ctx, userID, session, name, text)
		return err
	})
	orchestrator.WithBills(billService)
	// The payments of the standing bills, a few days before each of their days (bills/standing.go).
	loops.Go("the payments of the standing bills", "they wait for a restart", billService.RunStanding)
	loops.Go("the monthly report of the bills", "it waits for a restart", func(ctx context.Context) {
		billService.RunReports(ctx, orchestrator.NotifyOutside)
	})
	logger.Info("the bills are on", "reminders", reminderStore != nil, "ocr_languages", billLangs)

	// The morning digest (P119.2, internal/digest): off unless DIGEST_ENABLED. The code decides whether
	// the day has anything and writes all of it.
	if cfg.DigestEnabled {
		if minute, err := digest.ParseAt(cfg.DigestAt); err != nil {
			logger.Error("the morning digest stays off", "err", err)
		} else {
			var unpaid digest.UnpaidBills
			if billService != nil {
				unpaid = func(ctx context.Context, userID uuid.UUID) ([]bills.Bill, error) {
					list, _, err := billService.Unpaid(ctx, userID)
					return list, err
				}
			}
			digestService := digest.New(database, minute, unpaid)
			if futureStore != nil {
				digestService.WithFuture(futureStore)
			}
			loops.Go("the morning digest", "it waits for a restart", func(ctx context.Context) {
				digestService.Run(ctx, orchestrator.NotifyOutside)
			})
		}
	}

	if cfg.TelegramBotToken != "" {
		// telegram.Run returns after the turns it started have ended (waitForTurns): waiting for it
		// is waiting for them.
		loops.Go("the telegram bot", "it waits for a restart", func(ctx context.Context) {
			telegram.Run(ctx, cfg.TelegramBotToken, cfg.TelegramAllowedChatIDs, orchestrator, database, proposalService, cfg.TelegramLLM == "local")
		})
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", apiService.HealthzHandler)
	mux.HandleFunc("/metrics", apiService.MetricsHandler)

	protectedMux := http.NewServeMux()
	protectedMux.HandleFunc("/chat/stream", orchestrator.HandleStreamChat)
	protectedMux.HandleFunc("/chat/regenerate", orchestrator.HandleRegenerate)

	protectedMux.HandleFunc("/messages", getOrPost(apiService.GetMessagesHandler, apiService.CreateMessageHandler))

	protectedMux.HandleFunc("/memories", getOrPost(apiService.GetMemoriesHandler, apiService.CreateMemoryHandler))

	protectedMux.HandleFunc("/memories/", apiService.MemoryByIDHandler)

	// What the model proposes to remember waits here for the user, and the saved
	// global rules can be read and deleted.
	proposalService.RegisterRoutes(protectedMux)
	apiService.RegisterRuleRoutes(protectedMux)
	apiService.RegisterDiaryRoutes(protectedMux)
	apiService.RegisterRelationRoutes(protectedMux, cfg.RelationThoughtsEnabled)
	apiService.RegisterSessionRoutes(protectedMux)
	apiService.RegisterTaskPlanRoutes(protectedMux)
	apiService.RegisterRatingRoutes(protectedMux)
	orchestrator.RegisterWayRoutes(protectedMux)
	attachmentService.RegisterRoutes(protectedMux)
	codeProjects := codeproject.NewStore(database)
	codeProjects.RegisterRoutes(protectedMux)
	if billService != nil {
		billService.RegisterRoutes(protectedMux)
	}
	if fileStore != nil {
		fileStore.RegisterRoutes(protectedMux)
	}

	// The Oracle: the trading bot's second opinion on a signal (APPROVE / VETO / HOLD).
	// The bot's routes carry their own token and sit outside the user check; without a
	// usable ORACLE_TOKEN they are not served at all. The journal of the answers is read
	// through the ordinary user check.
	// The paid provider and its daily limit are made before River (see there); the balance of the
	// account is watched.
	if paid != nil {
		loops.Go("the balance of the paid account", "it waits for a restart", func(ctx context.Context) {
			llm.WatchBalance(ctx, paid.Key(), llm.BalanceInterval, logger)
		})
		if client, name, library := llm.ChatClient(cfg, paid, logger); client != nil {
			orchestrator.WithPaidModel(client, name, library)
		}
	}
	// A whole project of code attached to a conversation: the paid model answers about it when CODE_PROJECT_LLM
	// says so, after a yes for each folder.
	orchestrator.WithCodeProjects(codeProjects, llm.CodeProjectClient(cfg, paid, logger))
	// The explanation from the library (step 2.8): EXPLAIN_LLM says whether the local model or
	// the paid one writes it.
	explainCloud := cfg.ExplainLLM == "deepseek" && paid != nil
	explainHealth := cfg.ExplainLLM == "health" && paid != nil
	orchestrator.WithExplainCloud(explainCloud).WithExplainHealth(explainHealth)
	logger.Info("the explanation from the library", slog.Bool("written_by_the_paid_model", explainCloud), slog.Bool("about_health_by_the_paid_model", explainHealth))
	// The single functions of the chat the paid model answers (P197): each has its own switch, and only the task
	// goes out.
	if paid != nil {
		tasks := agent.PaidTasks{Code: cfg.CodeLLM == "deepseek", Web: cfg.WebLLM == "deepseek", Analyze: cfg.AnalyzeLLM == "deepseek"}
		orchestrator.WithPaidTasks(tasks)
		logger.Info("the functions of the chat the paid model answers", slog.Bool("code", tasks.Code), slog.Bool("internet", tasks.Web), slog.Bool("attached_documents", tasks.Analyze))
	}
	oracleModel := llm.OracleClient(cfg, llmClient, paid, logger)
	oracleService := oracle.NewService(oracleModel, oracleStore)
	// The rows of the answers served from memory are written in the background; the shutdown
	// waits for them after the server has stopped (below): a loop that waited at the signal found
	// none yet, while srv.Shutdown still let a request start one (review 2026-12-19, #16).
	oracleHandler := oracle.NewHandler(oracleService, oracleStore, cfg.OracleToken)
	oracleHandler.RegisterReadRoutes(protectedMux)
	// What the trading bot does (Р4, Ф8): the page of the state and "какво прави ботът?".
	tradingBot := oracle.NewBot(oracleStore, oracleHandler.Watch(), oracle.TokenUsable(cfg.OracleToken), started, reminders.Location())
	orchestrator.WithBot(tradingBot)
	switch {
	case oracle.TokenUsable(cfg.OracleToken):
		oracleHandler.RegisterBotRoutes(mux)
		logger.Info("Oracle route is on", slog.String("path", "/oracle/evaluate"))
	case cfg.OracleToken != "":
		logger.Warn("ORACLE_TOKEN is too short: the Oracle route is off", slog.Int("min_length", oracle.MinTokenLength))
	default:
		logger.Info("Oracle route is off (ORACLE_TOKEN is not set)")
	}

	// The tabs of Flet (P102): the reminders and the page of the state of the system (the bills
	// are with their service above).
	if reminderStore != nil {
		reminders.NewRoutes(reminderStore, reminders.Location()).Register(protectedMux)
	}
	var paidSpent func() float64
	if paid != nil {
		paidSpent = paid.Guard().Spent
	}
	system := api.NewStatus(started,
		api.DatabaseCheck(database),
		api.ModelCheck(llm.BaseURL(cfg.LLMBaseURL), &http.Client{Timeout: 5 * time.Second}),
		api.EmbedderCheck(embedder.CheckModel),
		api.JobsCheck(database),
		api.TelegramCheck(cfg.TelegramBotToken != ""),
		tradingBot.Check(),
		api.PaidCheck(paidSpent, cfg.PaidLLMDailyUSD),
		api.BackupCheck(backupDir(), backupInterval(), reminders.Location(), time.Now),
	)
	system.Register(protectedMux)
	loops.Go("the watch of the services", "nobody is told of a stopped service", func(ctx context.Context) {
		system.Watch(ctx, api.WatchEvery)
	})

	// File endpoints are served under both /v1/files and /files; see
	// api.RegisterFileRoutes for why both prefixes exist.
	apiService.RegisterFileRoutes(protectedMux, riverClient)

	userMiddleware := api.UserMiddleware(database.Pool)

	mux.Handle("/", userMiddleware(api.RecordRoute(protectedMux)))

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
	allowedHosts := api.AllowedHosts(cfg.ListenAddr)
	logger.Info("accepted Host names", slog.String("hosts", strings.Join(allowedHosts, ", ")))
	hostCheck := api.HostCheck(allowedHosts)

	handler := api.Middleware(logger, api.WithMetricsLogger(metricsLogger))(hostCheck(api.RecoveryMiddleware(logger)(c.Handler(api.RecordRoute(mux)))))

	// LISTEN_ADDR defaults to loopback only (config.DefaultListenAddr). Bind
	// before announcing the address so that a port already taken by a stale
	// instance is reported as a startup error, not as a fake "listening" line.
	listener, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		return fmt.Errorf("failed to listen on %s (is another instance of the server already running, or is LISTEN_ADDR invalid? check the port with: netstat -ano | findstr :8080): %w", cfg.ListenAddr, err)
	}
	addr := listener.Addr().String()
	if api.ListensBeyondLoopback(addr) {
		logger.Warn(api.BeyondLoopbackWarning, slog.String("address", addr))
	}

	// No ReadTimeout: it would cut off slow large uploads. Body deadlines are set
	// per request where the body is read (see api.NewHTTPServer).
	srv := api.NewHTTPServer(handler)
	srv.Addr = addr

	srvErr := make(chan error, 1)

	go func() {
		logger.Info("server listening on " + addr)
		if err := srv.Serve(listener); err != nil && err != http.ErrServerClosed {
			srvErr <- err
		}
	}()

	select {
	case err := <-srvErr:
		return fmt.Errorf("server failed: %w", err)
	case <-ctx.Done():
		logger.Info("shutting down server gracefully...")
	}

	shutdownTimeoutCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := srv.Shutdown(shutdownTimeoutCtx); err != nil {
		logger.Error("server shutdown failed", slog.Any("error", err))
	} else {
		logger.Info("server stopped gracefully")
		// No request runs any more, so no row of the Oracle's journal starts: the ones on their way
		// are written before the database closes. After a failed shutdown a request may still start
		// one, and a wait then could race it (sync.WaitGroup); those rows may be lost, as before.
		oracleService.WaitJournal()
	}

	// The loops end before the summaries are waited for: a turn of the Telegram bot that is still
	// running may start one.
	if loops.Stop(backgroundShutdownWait) {
		logger.Info("background loops stopped")
	}

	// A rolling summary that is still being written when the database closes is lost
	// (it is made again at the next turn of that chat); give the running ones a moment.
	if !orchestrator.WaitForSummaries(summaryShutdownWait) {
		logger.Warn("rolling summaries were still running at shutdown; they are made again at the next turn", slog.Duration("waited", summaryShutdownWait))
	}

	return nil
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
