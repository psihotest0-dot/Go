package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	QPS = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "api_requests_total",
		Help: "The total number of processed API requests",
	}, []string{"method", "path", "status"})

	Latency = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "api_request_duration_seconds",
		Help:    "API request latency distributions.",
		Buckets: prometheus.DefBuckets,
	}, []string{"method", "path"})

	StageLatency = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "stage_duration_seconds",
		Help:    "Latency distributions for different stages like embed, search, llm.",
		Buckets: prometheus.DefBuckets,
	}, []string{"stage"})

	TokenCount = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "llm_tokens_total",
		Help: "Total number of tokens processed by the LLM.",
	}, []string{"type"}) // type: prompt, completion, total

	LLMQueueWait = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "llm_queue_wait_seconds",
		Help:    "Time LLM requests waited for a free model slot.",
		Buckets: []float64{0.01, 0.1, 0.5, 1, 5, 15, 60, 180, 600},
	}, []string{"priority"}) // priority: interactive, background

	// LLMSilentStreams counts chat completions that went silent after they started: the
	// model kept generating but llama-server sent nothing (Gemma 4 repeating its empty
	// thought marker until the token limit, found 2026-11-13). "retried" means nothing
	// had been shown yet and the turn was asked again as it was, "thinking_on" that the
	// second try was silent too and the third goes with thinking on, "kept_partial" that
	// the text shown so far was kept as the answer, and "failed" that thinking was
	// already on, so the turn ended with an error.
	LLMSilentStreams = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "llm_silent_streams_total",
		Help: "Chat completions cut off after the model streamed nothing for too long, by outcome.",
	}, []string{"outcome"}) // outcome: retried, thinking_on, kept_partial, failed

	// LLMBrokenStreams counts chat completions whose stream sent a line that is not a JSON
	// chunk (2026-11-29: an empty "data:" line, "unexpected end of JSON input"). "retried"
	// means nothing had been shown yet and the same request was sent once more, "failed" that
	// text was already shown or the second stream broke too, so the turn ended with an error.
	LLMBrokenStreams = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "llm_broken_streams_total",
		Help: "Chat completions whose stream sent a line that is not a JSON chunk, by outcome.",
	}, []string{"outcome"}) // outcome: retried, failed

	// LLMRunawayCalls counts chat completions cut off because the arguments of a query tool ran
	// past their bound (2026-12-15: a forced search_documents repeated "стоицизъм" for 65 s).
	// "retried" means the same request was sent once more, "thinking_on" that it ran away again and
	// the request went with thinking on.
	LLMRunawayCalls = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "llm_runaway_tool_calls_total",
		Help: "Chat completions cut off because the arguments of a query tool ran away, by outcome.",
	}, []string{"outcome"}) // outcome: retried, thinking_on

	// LLMLoopedAnswers counts answers cut off because their text repeated itself (P192). "retried" means the
	// request was sent again with a penalty for repetition, "cut" that what stood before the loop was kept.
	LLMLoopedAnswers = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "llm_looped_answers_total",
		Help: "Answers cut off because their text repeated itself, by outcome.",
	}, []string{"outcome"}) // outcome: retried, cut

	// Proposals counts the writes the model asked for that wait for the user.
	// MemorySecretRejected counts the memories and rules refused because their text holds a secret (P123):
	// path is where the memory came from ("tool" for create_memory of the chat, "api" for the HTTP
	// API, "facts" for the background fact job, "store" for any other writer, such as a proposal
	// confirmed after it waited; "rule" for a rule or a note on how to talk), kind is iban, card or password.
	MemorySecretRejected = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "memory_secret_rejected_total",
		Help: "Memories and rules refused because their text holds a password, a PIN, a card number or an IBAN.",
	}, []string{"path", "kind"})

	// Digests counts the morning digest (P119.2): "sent", "empty" (a person's day had nothing, no
	// message).
	Digests = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "morning_digest_total",
		Help: "The morning digest: sent, and empty days.",
	}, []string{"outcome"})

	Proposals = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "agent_proposals_total",
		Help: "Rule and memory proposals made by the model, by kind and outcome.",
	}, []string{"kind", "outcome"}) // kind: save_global_rule, create_memory; outcome: created, approved, rejected

	// ChatAttachments counts what happens to the files attached to a conversation:
	// "added" is a new file, "replaced" a new version of one with the same name,
	// "unchanged" the same content again, "read" a part read by the model's tool, and
	// "rejected" an upload that was refused (empty, binary, too large, too many).
	ChatAttachments = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "chat_attachments_total",
		Help: "Files attached to a conversation, by outcome.",
	}, []string{"outcome"}) // outcome: added, replaced, unchanged, read, rejected

	// ToolGroupUnlocks counts the times the model asked for a group of tools that is not on
	// offer from the start (plan item P44): "files" is the one there is.
	ToolGroupUnlocks = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "agent_tool_group_unlocks_total",
		Help: "Groups of tools unlocked by the model during a chat turn, by group.",
	}, []string{"group"})

	// ToolCalls counts the calls of the model's tools in the chat, by tool and result: "ok" the
	// tool ran, "refused" the model got the call wrong (a missing argument, a link it did not
	// get from the user; the reason went back to it), "failed" the server failed, "bad_args" the
	// arguments were not a JSON object, "duplicate" the same call (tool and arguments) was made
	// already in the turn and was not run again. The tool is one of the names the server knows, or
	// "unknown" (a name the model made up), so the label cannot grow without bound.
	ToolCalls = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "agent_tool_calls_total",
		Help: "Calls of the model's tools during chat turns, by tool and result.",
	}, []string{"tool", "result"})

	// BackgroundLoopRunning and BackgroundLoopPanics watch the loops the server starts beside its
	// routes (package background): the sender of the reminders, the Telegram bot and the rest. A loop
	// that panics is started again a few times and counts as running meanwhile; at 0 it has stopped for
	// good and waits for a restart of the server.
	BackgroundLoopRunning = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "background_loop_running",
		Help: "How many loops of this name run (or are about to be started again); 0 is one that has stopped for good.",
	}, []string{"loop"})
	BackgroundLoopPanics = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "background_loop_panics_total",
		Help: "Panics of the background loops, by loop.",
	}, []string{"loop"})

	// SystemCheckUp is what the page of the state says of the services nobody notices are gone
	// (api.Status.Watch): "model", "embedder" and "backup". A check that is turned off has no series.
	SystemCheckUp = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "system_check_up",
		Help: "1 while a service the backend needs works, 0 while it does not, by check.",
	}, []string{"check"})

	// UserFileOps counts what the model's file tools do to the user's files: list, read, write
	// (a new file), append and propose (a write that waits for the user), each ended "ok",
	// "saved", "appended", "created", "not_found", "exists", "refused" (a call the tool
	// would not do: bad name, too big, over a limit) or "failed" (the server). Two more
	// count the checks of what the assistant says: "removal"/"note" (the request asked to
	// delete or rename a file and the model was told it cannot) and "claim"/"corrected" (an
	// answer claimed a change of the files that did not happen and got a correction), and
	// "claim"/"retried" (an answer claimed a write and no file tool was called: the turn was
	// asked again with the file tools, plan item P52). "stall"/"retried" and "stall"/"corrected"
	// are the same for an answer that promised the work for later, or did nothing about a
	// request to write, after no tool was called (plan item P53); "status"/"corrected" is an answer
	// to "успя ли?" that says the work is done while no file of the user was changed (P54);
	// "extraction"/"noted" is a long answer that hands over an extraction of a source after no
	// tool opened one (claim_extraction.go). "retry_failed" is a second request that ended with an
	// error, so that the person got the first answer (agent/answer_retries.go).
	UserFileOps = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "user_files_operations_total",
		Help: "Operations of the file tools on the user's files, by operation and result.",
	}, []string{"op", "result"})

	// TaskPlanEvents counts what happens to the plans of the tasks (package taskplan): "set" a
	// plan was made, "step_done", "step_failed", "step_skipped" and "step_doing" a step was
	// reported on, "step_refused" a step was claimed done without a call of its tool on record,
	// "completed" the last step was finished, "evidence" a tool call was written to a ledger,
	// "withdrawn" the plan tools were refused too often in a turn and taken away for its rest.
	TaskPlanEvents = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "task_plan_events_total",
		Help: "Events of the plans of the tasks, by event.",
	}, []string{"event"})

	// OracleRequests counts the calls of the trading bot to POST /oracle/evaluate by how they
	// ended. "answered" is a verdict from the model, "cached" one repeated from memory,
	// "failed" a call the model could not answer (the bot treats it as a HOLD),
	// "unauthorized" a wrong or missing token and "bad_request" a body that cannot be used.
	//
	// All three Oracle series carry the mode the bot said it asks in (see OracleMode): the bot
	// asks the same signal in shadow mode for its evaluation and in active mode from a
	// container that follows the verdict, and the one that comes second is answered from
	// what the first caused. The alerts add the modes up (sum), so they do not change.
	OracleRequests = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "oracle_requests_total",
		Help: "Calls to the Oracle route by outcome and mode.",
	}, []string{"outcome", "mode"}) // outcome: answered, cached, failed, unauthorized, bad_request

	// OracleVerdicts counts the verdicts the model gave (cached repeats are not counted again),
	// by the mode of the call that made the model give it.
	OracleVerdicts = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "oracle_verdicts_total",
		Help: "Verdicts given by the Oracle model, by verdict and mode.",
	}, []string{"verdict", "mode"}) // verdict: APPROVE, VETO, HOLD

	// OracleLatency is the time of one call that reached the model, with its repeat, by the
	// mode of the call that started it.
	OracleLatency = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "oracle_latency_seconds",
		Help:    "Time to answer one Oracle call that went to the model, by mode.",
		Buckets: []float64{0.5, 1, 2, 3, 5, 8, 13, 20, 30},
	}, []string{"mode"})

	// PaidLLMTokens counts the tokens a paid LLM provider reported (DeepSeek, for the Oracle
	// when ORACLE_LLM=deepseek): the input that came from its cache, the input that did not,
	// and the output. The money is worked out from these three and the price list.
	PaidLLMTokens = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "paid_llm_tokens_total",
		Help: "Tokens used at a paid LLM provider, by provider and kind.",
	}, []string{"provider", "kind"}) // kind: cache_hit, cache_miss, output

	// PaidLLMRequests counts the requests to a paid LLM provider by the class of the answer
	// ("2xx", "4xx", "5xx") or "network_error".
	PaidLLMRequests = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "paid_llm_requests_total",
		Help: "Requests to a paid LLM provider, by provider and status class.",
	}, []string{"provider", "status"})

	// PaidLLMSpendToday is what the paid model has cost today, estimated at the peak prices
	// of the provider; PaidLLMSpendLimit is the daily limit (PAID_LLM_DAILY_USD). Both are
	// set only when the paid model is on.
	PaidLLMSpendToday = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "paid_llm_spend_today_usd",
		Help: "Estimated cost of the paid LLM today, dollars, at the peak prices.",
	})
	PaidLLMSpendLimit = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "paid_llm_spend_limit_usd",
		Help: "Daily limit of the paid LLM, dollars (PAID_LLM_DAILY_USD).",
	})

	// PaidLLMBalance is the money left on the account of the paid provider, read from its
	// balance endpoint once an hour.
	PaidLLMBalance = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "paid_llm_balance",
		Help: "Balance left at the paid LLM provider, in its currency.",
	}, []string{"currency"})

	// ChatRoutes counts the turns of the chat by the model that answered: "paid" (the reason
	// is "library" for a question to the books, "chosen" for a conversation the owner sent to
	// the cloud, "explain" or "explain_health" for an explanation: EXPLAIN_LLM, "code_task", "web_task" and
	// "analysis_task" for CODE_LLM, WEB_LLM and ANALYZE_LLM, "code_project" for CODE_PROJECT_LLM), "local" ("default", "chosen_local", or "fallback" after the paid model failed
	// before it did anything) and "paid_failed" (it failed after it had begun). Counted only
	// while the paid provider is configured.
	ChatRoutes = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "chat_model_route_total",
		Help: "Chat turns by the model that answered and why.",
	}, []string{"route", "reason"})

	// ChatSessionWaits counts the turns that found their conversation taken by another turn (a
	// message from the app while Telegram's was still being answered, or the other way round) and
	// waited: "served" got its turn, "gave_up" ran out of time or left first. A turn that found the
	// conversation free is not counted. ChatSessionWaitSeconds is how long those waits took.
	ChatSessionWaits = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "chat_session_waits_total",
		Help: "Chat turns that had to wait for their conversation to be free, by how the wait ended.",
	}, []string{"result"})
	ChatSessionWaitSeconds = promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "chat_session_wait_seconds",
		Help:    "How long chat turns waited for their conversation to be free.",
		Buckets: []float64{0.5, 2, 5, 15, 30, 60, 120, 180, 300},
	})

	// TelegramMirror counts the answers given in the app to a conversation shared with Telegram
	// that the bot was asked to repeat in the Telegram chat: "sent" (handed to Telegram),
	// "not_allowed" (the chat is not on TELEGRAM_ALLOWED_CHAT_IDS), "not_linked" (the chat is not
	// linked to this user - nothing is sent to a chat that is not the user's) and "failed" (the
	// link could not be read). The texts the server writes on its own (a reminder, a report) count
	// here too, and "held" (it came before the bot was connected and waits for it), "dropped" (more
	// than 50 waited) and "expired" (it waited more than a day).
	TelegramMirror = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "telegram_mirror_total",
		Help: "Answers given in the app that were repeated in the Telegram chat of the conversation, and texts of the server held for the bot.",
	}, []string{"result"}) // result: sent, not_allowed, not_linked, failed, held, dropped, expired

	// AnswerRatings counts the presses of 👍/👎 under an answer (P167): "up", "down", "cleared" (the
	// chosen one pressed again), and where - "app" or "telegram".
	AnswerRatings = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "answer_ratings_total",
		Help: "Ratings given to answers with the thumbs under them.",
	}, []string{"rating", "channel"}) // rating: up, down, cleared; channel: app, telegram

	// TelegramUploads counts the documents and pictures sent to the bot (P164): "asked" (the
	// question bill or document was put), "bill", "document" (the choice, or the only road that is
	// on), "attached" (its text was attached to the conversation), "failed" (it was not: unread,
	// too large, of a kind that cannot be read), "stale" (a button of an upload the bot no longer
	// holds), "too_large" (over the 20 MB Telegram gives a bot), "typed" (a message typed before the
	// press chose for him), "no_text" (a photo with nothing to read on it).
	TelegramUploads = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "telegram_uploads_total",
		Help: "Documents and pictures sent to the Telegram bot, by what became of them.",
	}, []string{"result"})

	// WebToolRequests counts the paid web_search / web_fetch calls.
	WebToolRequests = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "agent_web_tool_requests_total",
		Help: "Requests to the paid web search / fetch API, by tool and result.",
	}, []string{"tool", "result"}) // tool: web_search, web_fetch; result: ok, rejected, error

	// LibraryAdd counts the links of the tool add_to_library (plan item P53) by how each
	// ended: "queued" (saved, waiting for the ingest), "duplicate" (the library had the file),
	// or why it was not added: "not_written" (the person did not write that link),
	// "not_public", "blocked" (401/403), "rate_limited" (429), "not_found", "unreachable",
	// "timeout", "too_large", "unsupported", "abstract_only", "bad_url", "empty", "error"
	// (the server failed).
	LibraryAdd = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "library_add_links_total",
		Help: "Links of the add_to_library tool, by result.",
	}, []string{"result"})

	// IngestJobs counts file ingest attempts by how they ended. "failed" is an attempt
	// River will repeat (or the last one); "cancelled" is input that can never be
	// ingested; "interrupted" is a stop (shutdown, timeout) with attempts left.
	IngestJobs = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "ingest_jobs_total",
		Help: "File ingest attempts by result.",
	}, []string{"result"}) // result: completed, failed, cancelled, interrupted

	// IngestDuration is how long a file ingest attempt took, by result. A long OCR of
	// a scanned book takes an hour or more, hence the wide buckets.
	IngestDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "ingest_job_duration_seconds",
		Help:    "Duration of file ingest attempts by result.",
		Buckets: []float64{1, 5, 15, 30, 60, 120, 300, 600, 1800, 3600, 7200, 14400},
	}, []string{"result"})

	// DistillationSummaries counts the concept summaries the background LLM pass made
	// (ok) and the batches it could not (error).
	DistillationSummaries = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "distillation_summaries_total",
		Help: "Concept summaries made by the distillation pass, by result.",
	}, []string{"result"}) // result: ok, error

	// MemoryFactsDropped counts the facts of the background memory analysis that were not stored
	// because they do not stand on the person's words (jobs/fact_evidence.go): no_evidence (the
	// model quoted nothing), not_in_message (its quote is not in the message), name_not_a_name (a
	// fact of the kind "name" whose value is long or is not in the message).
	MemoryFactsDropped = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "memory_facts_dropped_total",
		Help: "Facts of the memory analysis dropped because they do not stand on the person's words, by reason.",
	}, []string{"reason"})

	// HelpAnswers counts the answers of the code to "какво можеш / какви инструменти имаш"
	// (internal/agent/codeanswers/help.go).
	HelpAnswers = promauto.NewCounter(prometheus.CounterOpts{
		Name: "help_answers_total",
		Help: "Answers of the code to a question about what the assistant can do.",
	})

	// ExplainDossiers counts the dossiers of the explanation from the library (step 2.8,
	// internal/agent/explain.go), by result: "built", "empty" (no search found anything),
	// "failed" (every search failed), "scoped" (the question named a file: an ordinary search
	// of that file).
	ExplainDossiers = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "explain_dossier_total",
		Help: "Dossiers of the explanation from the library, by result.",
	}, []string{"result"})
	// BooksMiss counts the checks of a question to the books whose search may hold nothing on its
	// subject (internal/agent/books_miss.go), by result: "offered" (no passage on it: the code offered
	// the internet), "empty" (no passage at all: offered too), "found" (the model answers), "failed"
	// (the short call failed: the model answers), "earlier" (only passages the earlier answer already
	// used: the model answers), "web" (nothing on it, and the books were not his choice: the internet
	// is searched in the next round), "web_empty" and "web_failed" (the internet searched after them had
	// no results or failed: the code says that nothing was found, internal/agent/nothing_found.go).
	BooksMiss = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "books_miss_total",
		Help: "Checks whether the passages of a question to the books are on its subject, by result.",
	}, []string{"result"})
	// CodeProjects counts what happens with a project of code attached to a conversation (internal/codeproject,
	// agent/codeanswers/code_project.go): "attached", "removed", "refused" by the app; "asked", "allowed" and
	// "declined" for the yes to the paid model; "answered", "lines" (what a change would touch), "no_answer" and
	// "failed" for the questions.
	CodeProjects = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "code_projects_total",
		Help: "Projects of code attached to a conversation and the questions about them, by what happened.",
	}, []string{"event"})
	// SessionBookPins counts the words and the requests about the book a conversation is pinned to
	// (agent/codeanswers/pinned_book.go, api/session_book.go): "pinned", "unpinned", "choice" (several books of
	// the name, a list to choose from), "not_found"; and SessionBookSearches the turns whose first
	// round the pin made search the book.
	SessionBookPins = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "session_book_pins_total",
		Help: "Pins and unpins of the book of a conversation, by result.",
	}, []string{"result"})
	SessionBookSearches = promauto.NewCounter(prometheus.CounterOpts{
		Name: "session_book_searches_total",
		Help: "Turns of a conversation pinned to a book whose first round searched the book.",
	})

	// MemoryThemes counts the memories the theme job (step 2.12, jobs.MemoryThemesWorker) looked
	// at, by result: themed (themes stored, the vector made from them), empty (the model gave
	// none), changed (the text changed or the memory went meanwhile), failed (the model or the
	// embedder failed; the next run tries again).
	MemoryThemes = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "memory_themes_total",
		Help: "Memories the theme job looked at, by result (themed, empty, changed, failed).",
	}, []string{"result"})

	// BookCards counts the files the job of the cards (P179 В, jobs.BookCardsWorker) looked at, by
	// result: read (by the model), name (the model gave no card: made from the name of the file), gone
	// (the file was deleted meanwhile), failed (the next run tries again).
	BookCards = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "book_cards_total",
		Help: "Files of the library that got their card, by result (read, name, gone, failed).",
	}, []string{"result"})

	// BookMoments counts the ideas of the library map the job of the moments (P198,
	// jobs.BookMomentsWorker) read, by result: him (for him, with its moment), other (for a specialist,
	// learned or vague), gone (the idea was deleted meanwhile), failed (requests the model or the embedder
	// did not answer; the next run tries again).
	BookMoments = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "book_moments_total",
		Help: "Ideas of the library map read for whom they are, by result (him, other, gone, failed).",
	}, []string{"result"})

	// MemoryEmotion counts the memories the weight job (P155, jobs.MemoryEmotionWorker) looked at,
	// by result: weighed, changed (the text changed or the memory went meanwhile), failed (the next
	// run tries again).
	MemoryEmotion = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "memory_emotion_total",
		Help: "Memories the weight job looked at, by result (weighed, changed, failed).",
	}, []string{"result"})

	// MemoryFactRelations counts what the local model said about a new fact and a memory kept next to
	// it (P179, package G; jobs.relationTo): same (the memory already says it), contradicts, both
	// (true side by side), failed (no answer; the key of the fact decides, as before).
	MemoryFactRelations = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "memory_fact_relations_total",
		Help: "Pairs of a new fact and a kept memory the local model compared, by its answer (same, contradicts, both, failed).",
	}, []string{"relation"})

	// MemoryRaise counts what happened to the light things of his she may raise herself (P155):
	// noted (the note went with his message and the memory waits until he mentions it), judged_no
	// (his words touched a memory, the local model said a friend would not mention it now), reopened
	// (he mentioned it, she may raise it again), failed (a read, write or the yes/no failed; no note).
	MemoryRaise = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "memory_raise_total",
		Help: "Light memories she was told to raise, by result (noted, judged_no, reopened, failed).",
	}, []string{"result"})

	// LiliDiary counts the messages of the person the diary job (P112, jobs.DiaryWorker) looked at,
	// by result: written (an entry stored), not_a_moment (the judge: no praise or correction),
	// nothing (the writer found nothing for her diary), invalid (the entry broke a rule of the
	// code: length, digits, addresses, third person), reversed (the check: the conclusion says the
	// opposite of his words), repeat (the same lesson as a recent entry), skipped (no reply of hers
	// before it, a reply that read an outside source, a long or empty message), rude (a praise or
	// correction that is rude to her: no lesson), failed (the model failed; the next run tries
	// again). Only while DIARY_ENABLED is on.
	LiliDiary = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "lili_diary_total",
		Help: "Messages the diary job looked at, by result (written, not_a_moment, nothing, invalid, reversed, repeat, skipped, rude, failed).",
	}, []string{"result"})

	// TaskRunSteps counts the steps of the tasks the server walks itself (package taskrun), by kind
	// (key_facts, summary) and result: done (the file is written), failed (with its reason in the
	// plan), stopped (the person stopped the task while the step ran).
	TaskRunSteps = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "task_run_steps_total",
		Help: "Steps of the tasks the server walks, by kind and result (done, failed, stopped).",
	}, []string{"kind", "result"})

	// TaskRunRetries counts the second requests of a step: the first answer had numbers that are
	// not in the passages of the document.
	TaskRunRetries = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "task_run_retries_total",
		Help: "Second requests of a step of a task, after numbers that are not in the passages.",
	}, []string{"kind"})

	// TaskRunDroppedLines counts the lines left out of the files of the tasks because a number of
	// theirs is not in the passages of the document.
	TaskRunDroppedLines = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "task_run_dropped_lines_total",
		Help: "Lines left out of the files of the tasks: a number of theirs is not in the passages.",
	}, []string{"kind"})

	// TaskRuns counts the tasks the server walks, by kind and event: proposed (the person was
	// asked), started (the person said yes), declined (the person asked for something else),
	// stopped (the person stopped it), done (the report is in the conversation).
	TaskRuns = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "task_runs_total",
		Help: "Tasks the server walks, by kind and event (proposed, started, declined, superseded, stopped, done).",
	}, []string{"kind", "event"})

	// Analyses counts the turns of the button "Анализ" by result: books (passages of the books of
	// the subject were found), no_books, no_file, topic_failed, and the parts of a big file the
	// local model wrote notes on: part, part_failed. whole_file: a turn without the button that asked
	// about the whole of an attached file too big for it, read in parts the same way (P66). by_words: an
	// analysis by the books asked for in words, without the button (P63).
	Analyses = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "analyses_total",
		Help: "Analyses of an attached file by result (books, no_books, no_file, topic_failed, part, part_failed, whole_file, by_words).",
	}, []string{"result"})

	// CodeRuns counts the messages about attached code that asked for a run or a check, by result
	// (attachment_run.go): ran, not_python, no_place (no Docker), not_started (the closed place did not start
	// it), no_version (no corrected code of hers to run); and the runs of what an answer corrected
	// (mended_code.go) or wrote on a wish (own_code.go): mended, mended_failed, written, written_failed.
	CodeRuns = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "attached_code_runs_total",
		Help: "Messages that asked to run or check attached code by result (ran, not_python, no_place, not_started, no_version, mended, mended_failed, written, written_failed).",
	}, []string{"result"})

	// Reminders counts the reminders by event (plan item И8): proposed (said back to the person),
	// corrected_<field> (the code changed a field the model read: date, time, from_now, next_day),
	// kept (the person said yes), declined, problem_<kind>, extract_failed, listed, cancelled,
	// sent_on_time, sent_late.
	Reminders = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "reminders_total",
		Help: "Reminders by event (proposed, corrected_*, kept, declined, superseded, problem_*, extract_failed, listed, cancelled, sent_on_time, sent_late).",
	}, []string{"event"})

	// MemoryForget counts the answers to "забрави, че …" (plan item P103) by event: asked_one and
	// asked_many (the memories that match were shown), not_found, forgot (a memory was deleted after
	// the person's answer), kept (the person said no), gone (the memory was not there any more).
	MemoryForget = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "memory_forget_total",
		Help: "Requests to forget a memory by event (asked_one, asked_many, not_found, forgot, kept, gone).",
	}, []string{"event"})

	// ArchiveRecall counts the messages about something said earlier (plan item P107 part B, P179) by what
	// the code gave the model: found, not_found, latest (no subject: the newest archived conversations),
	// named (the end of the conversation he named, P177),
	// empty (no archive), day (what was said on a day), empty_day, fact (what is known of him, for a
	// question about himself), fact_said (with messages of his that hold its words), error.
	ArchiveRecall = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "archive_recall_total",
		Help: "Messages about an earlier conversation by the result of the search (found, not_found, latest, named, empty, day, empty_day, fact, fact_said, error).",
	}, []string{"event"})

	// CopiedSentences counts the sentences of an old answer of hers that were taken out of a new one
	// (P179, package G).
	CopiedSentences = promauto.NewCounter(prometheus.CounterOpts{
		Name: "copied_sentences_total",
		Help: "Sentences of an earlier answer taken out of a new one.",
	})

	// WornOpenings counts the answers that began as two of her last five did (worn_opening.go): "asked_again"
	// each of them, "same_again" the ones whose second answer begins with a worn beginning too.
	WornOpenings = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "worn_openings_total",
		Help: "Answers cut off because they began as too many before them, by outcome.",
	}, []string{"outcome"}) // outcome: asked_again, same_again

	// BooksLift counts the messages the local model read for the books of the conversation (P153) by
	// the result: added (passages next to the message), map (ideas of the library map), no (the books
	// have no place), empty (nothing of the sections was found), none_fits (no idea fits what he said,
	// P198), error.
	BooksLift = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "books_lift_total",
		Help: "Messages read for the books of the conversation by result (added, map, no, empty, none_fits, error).",
	}, []string{"event"})

	// BooksLiftRerank counts the rerankings of the passages next to a message (P165) by the result:
	// reranked, error (failed or slow: the order of the search was kept).
	BooksLiftRerank = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "books_lift_rerank_total",
		Help: "Rerankings of the passages of the books next to a message by result (reranked, error).",
	}, []string{"event"})

	// LibraryRerank counts the rerankings of the passages of search_documents (P181) by the result:
	// reranked, error (failed or slow: the order of the search was kept).
	LibraryRerank = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "library_rerank_total",
		Help: "Rerankings of the passages a question to the library is answered from by result (reranked, error).",
	}, []string{"event"})

	// ThinkAhead counts the plans the local model was asked about (P157) by its answer: yes (the note
	// "picture him a little later" went next to the message), no, error.
	ThinkAhead = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "think_ahead_total",
		Help: "Messages whose words may tell a plan, by the local model's answer (yes, no, error).",
	}, []string{"event"})

	// ToneNotes counts the messages that may say how Lili should talk (P176, agent/tone_note.go) by the
	// local model's answer: yes (a note is proposed), no, error.
	ToneNotes = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "tone_notes_total",
		Help: "Messages that may say how Lili should talk, by the local model's answer (yes, no, error).",
	}, []string{"event"})

	// RelationDays counts the days of the relationship the nightly job read (P163, jobs/relation_days.go)
	// by what they held: warm (a compliment, something personal or a warm moment), cool, failed (the
	// model failed; the day is read again), raised (the level went up one step after the day).
	RelationDays = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "relation_days_total",
		Help: "Days of the relationship read by the nightly job, by result (warm, cool, closer, hurt, failed, raised, lowered).",
	}, []string{"event"})

	// RouteByModel counts the candidate messages the local model chose a road for (P171): books,
	// web, library, none, or error (the words of the code decided).
	RouteByModel = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "route_by_model_total",
		Help: "Candidate messages by the road the local model chose (books, web, library, none, error).",
	}, []string{"event"})

	// RulesLookup counts the messages the local model was asked about a rule that decides what he tells
	// (agent/rules_lookup.go): searched, and then not_found when the results do not state it; none, again (the
	// talk has it already), failed.
	RulesLookup = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "rules_lookup_total",
		Help: "Messages asked about a rule the person may not know, by result (searched, not_found, none, again, failed).",
	}, []string{"event"})

	// AboutAttached counts the messages of a conversation with an attached file the local model was asked
	// about (P180, attachment_turn.go): document, other, or error (the file took the message).
	AboutAttached = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "about_attached_total",
		Help: "Messages next to an attached file by what the local model says they are about (document, other, error).",
	}, []string{"event"})

	// RollingSummary counts the passes of the conversation's rolling summary by result: stored (the
	// new points added), nothing_new (the model found nothing to keep; the messages count as read),
	// cut (the answer hit its limit: not stored, the messages stay pending), empty, error,
	// compressed (the older points were folded), dropped (the oldest points were cut to keep the cap).
	RollingSummary = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "rolling_summary_total",
		Help: "Passes of the rolling summary by result (stored, nothing_new, cut, empty, error, compressed, dropped).",
	}, []string{"event"})

	// Bills counts the bills read from documents by event: proposed, kept, reminder (a reminder of
	// its due day was kept), declined, paid, same_file, unsupported, unread, no_text, not_a_bill,
	// amount_missing, extract_failed, dropped_<date> (a date the model gave that the text does not hold).
	Bills = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "bills_total",
		Help: "Bills read from documents by event (proposed, kept, reminder, declined, superseded, paid, same_file, unread, not_a_bill, amount_missing, dropped_*).",
	}, []string{"event"})

	// OCRPhotos counts the pictures read as phone photos of a page (PHOTO_OCR_ENABLED,
	// ingest/photo_ocr.go) by the preparation kept (scaled, straightened), or why the picture was read
	// as it is: skipped_format (not a JPEG or PNG), skipped_small, skipped_dark, failed.
	OCRPhotos = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "ocr_photos_total",
		Help: "Pictures read as phone photos of a page, by the preparation kept (scaled, straightened) or skipped_*/failed.",
	}, []string{"result"})

	// CloudOCRReadings counts the pictures and scanned pages read in the cloud too (DEEPSEEK_OCR_ENABLED,
	// ingest/cloud_ocr.go, P172) by the place (library, bills, attachments) and the outcome: read (merged
	// with Tesseract's reading), cloud_only (Tesseract failed), and the ones that left Tesseract's
	// reading alone - cut (looped to the length limit; paid), empty, failed, busy (429), no_balance,
	// limit (the daily limit of the paid model; nothing sent).
	CloudOCRReadings = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "cloud_ocr_readings_total",
		Help: "Pictures and scanned pages read by the cloud's OCR too, by place and outcome.",
	}, []string{"place", "outcome"})

	// CloudOCRLinesAdded counts the lines of Tesseract put back into the cloud's text: lines the cloud
	// left out (it can drop lines of a page without a sign of it).
	CloudOCRLinesAdded = promauto.NewCounter(prometheus.CounterOpts{
		Name: "cloud_ocr_tesseract_lines_added_total",
		Help: "Lines of Tesseract's reading put back into the cloud's text, which had left them out.",
	})

	// The embedding cache, by the kind of text: "query" is a search question (embedded with the
	// "query: " prefix), "passage" is everything else - the pieces of a book, summaries, memories,
	// category sentences. Split on 2026-11-08 to find out whether the pieces of books are ever
	// found again (plan item P14): they were not, 0.2 % in three days.
	CacheHits = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "cache_hits_total",
		Help: "Total number of embedding cache hits, by kind of text (query, passage)",
	}, []string{"kind"})

	CacheMisses = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "cache_misses_total",
		Help: "Total number of embedding cache misses, by kind of text (query, passage)",
	}, []string{"kind"})

	// The quality of the searches (plan item P30): the distance limits of the search
	// (retrieval.go: 0.20 for passages, 0.23 across languages) were set by hand on measured
	// questions, and a drift - new books, a new embedding model - showed only in a new
	// measurement. Both are observed after the limits, once per search: a tool call with
	// query_en is two "chunks" searches.
	//
	// RetrievalNearestDistance is the cosine distance of the nearest result that the
	// vector half of a search found. A search that returned nothing, or only what the
	// text half found, adds nothing here; it shows in RetrievalResults.
	RetrievalNearestDistance = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "retrieval_nearest_distance",
		Help:    "Cosine distance of the nearest result a search returned, by search.",
		Buckets: []float64{0.06, 0.08, 0.10, 0.12, 0.14, 0.16, 0.17, 0.18, 0.20, 0.23, 0.25},
	}, []string{"search"})

	// RetrievalResults is how many results a search returned, 0 included.
	RetrievalResults = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "retrieval_results",
		Help:    "Number of results a search returned, by search.",
		Buckets: []float64{0, 1, 2, 3, 4, 5, 6, 8},
	}, []string{"search"})
)

// RetrievalSearchChunks is the value of the search label of RetrievalNearestDistance and
// RetrievalResults: the search of the search_documents tool (passages of the books). Until
// 2026-12-24 there was "context" too, the summaries that went into the prompt (P185).
const RetrievalSearchChunks = "chunks"

// init makes the series that alerts and panels read exist at zero from the start.
func init() {
	// The Oracle series exist at zero from the start. A counter that first shows up at 1
	// has no earlier sample to grow from, so increase() would miss the first event of its
	// kind, and the alerts on refused or failed calls would miss the first refused or
	// failed call.
	for _, event := range []string{"set", "step_done", "step_failed", "step_skipped", "step_doing", "step_refused", "completed", "evidence"} {
		TaskPlanEvents.WithLabelValues(event)
	}
	for _, mode := range OracleModes {
		OracleLatency.WithLabelValues(mode)
		for _, outcome := range []string{"answered", "cached", "failed", "unauthorized", "bad_request"} {
			OracleRequests.WithLabelValues(outcome, mode)
		}
		for _, verdict := range []string{"APPROVE", "VETO", "HOLD"} {
			OracleVerdicts.WithLabelValues(verdict, mode)
		}
	}
	// The same for the cache, so that the first hit of a kind shows in rate().
	for _, kind := range []string{CacheKindQuery, CacheKindPassage} {
		CacheHits.WithLabelValues(kind)
		CacheMisses.WithLabelValues(kind)
	}
	for _, reason := range []string{"no_evidence", "not_in_message", "name_not_a_name"} {
		MemoryFactsDropped.WithLabelValues(reason)
	}
	// And for the search of the books, so that its panels show it from the start.
	RetrievalNearestDistance.WithLabelValues(RetrievalSearchChunks)
	RetrievalResults.WithLabelValues(RetrievalSearchChunks)
}

// The values of the mode label of the Oracle series. "none" is a call that did not say (the
// field is optional), and a call refused or unreadable before its mode could be read.
const (
	OracleModeShadow = "shadow"
	OracleModeActive = "active"
	OracleModeNone   = "none"
)

// OracleModes is every value the mode label can have; each series exists at zero from the start.
var OracleModes = []string{OracleModeShadow, OracleModeActive, OracleModeNone}

// OracleMode turns the mode of a request ("shadow", "active", or "" when it did not say) into
// the label of the Oracle series. Anything else is "none": the label never takes a value a
// caller made up, so the number of series is bounded.
func OracleMode(mode string) string {
	switch mode {
	case OracleModeShadow, OracleModeActive:
		return mode
	default:
		return OracleModeNone
	}
}

// The values of the kind label of CacheHits and CacheMisses.
const (
	CacheKindQuery   = "query"
	CacheKindPassage = "passage"
)
