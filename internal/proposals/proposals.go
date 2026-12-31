// Package proposals holds the writes the model asks for that outlive the
// conversation: a global rule, a note on how to talk with the user, or a memory.
//
// A global rule is the first thing in the system prompt of every session, and
// text from a web page or a book can talk the model into saving one. So the
// tools do not write such things themselves; they leave a proposal that the user
// confirms or rejects (HTTP API for the web client, commands in Telegram). A
// memory is saved directly only when the turn read nothing but the conversation.
package proposals

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/sqlc-dev/pqtype"

	"go-monolith/internal/db"
	"go-monolith/internal/retrieval"
	"go-monolith/internal/textutil"
	"go-monolith/internal/userfiles"
	"go-monolith/metrics"
)

// The kinds of proposal; they are the names of the tools that make them.
const (
	KindSaveRule      = "save_global_rule"
	KindSaveStyleNote = "save_style_note"
	KindCreateMemory  = "create_memory"
	// KindWriteFile is made by write_file and append_file when the write may not be done
	// at once (plan item P44): it replaces a file that exists, or the turn had read text
	// from outside.
	KindWriteFile = "write_file"
)

// The modes of a write_file proposal.
const (
	WriteCreate  = "create"
	WriteReplace = "replace"
	WriteAppend  = "append"
)

// The kinds of row in global_rules: a rule is an instruction the user gave, a style
// note an observation of how he likes to be talked to (plan item P42). Both are in
// every prompt, each in its own section.
const (
	RuleKindRule  = "rule"
	RuleKindStyle = "style"
)

// Statuses of a proposal.
const (
	StatusPending  = "pending"
	StatusApproved = "approved"
	StatusRejected = "rejected"
)

const (
	// MaxRuleKeyRunes and MaxRuleValueRunes bound a rule. The value limit is the
	// per-rule cap of the system prompt (maxRuleChars in the agent): a longer rule
	// would be cut there anyway.
	MaxRuleKeyRunes   = 64
	MaxRuleValueRunes = 400

	// MaxActiveRules bounds the rules one user can have. Rules are always in the
	// prompt, so each one costs context on every turn.
	MaxActiveRules = 20

	// MaxStyleNotes bounds the notes on how to talk with the user. A handful of
	// observations shape the tone; a long list would be read as noise.
	MaxStyleNotes = 8

	// MaxMemoryRunes bounds a memory written by a tool. The prompt shows at most
	// 800 characters of a memory, and the tool is for short facts.
	MaxMemoryRunes = 1000

	// MinImportance, MaxImportance and DefaultImportance are the importance of a
	// memory: 1 = trivia, 10 = critical, as in the HTTP API.
	MinImportance     = 1
	MaxImportance     = 10
	DefaultImportance = 5

	// MaxPending bounds the proposals one user has open, so a looping model (or a
	// page that keeps asking) cannot bury the ones that matter.
	MaxPending = 20

	// PendingTTL is how long a proposal waits for an answer.
	PendingTTL = 14 * 24 * time.Hour
)

var (
	// ErrNotFound: no such proposal for this user (the same for another user's id).
	ErrNotFound = errors.New("proposal not found")
	// ErrNotPending: the proposal has been decided already.
	ErrNotPending = errors.New("proposal already decided")
	// ErrExpired: the proposal waited longer than PendingTTL (P78). The list hides it already;
	// an answer to it (an old button in Telegram, a page left open) is not applied either.
	ErrExpired = errors.New("proposal expired")
	// ErrTooManyPending: the user has MaxPending open proposals.
	ErrTooManyPending = errors.New("too many proposals are waiting for an answer")
	// ErrTooManyRules: the user has MaxActiveRules rules.
	ErrTooManyRules = errors.New("too many global rules")
	// ErrTooManyStyleNotes: the user has MaxStyleNotes notes.
	ErrTooManyStyleNotes = errors.New("too many notes on how to talk")
)

// InvalidError is a proposal the model got wrong; its message says how to fix the
// call.
type InvalidError struct{ Reason string }

func (e *InvalidError) Error() string { return e.Reason }

// RulePayload is the stored form of a save_global_rule or save_style_note proposal.
type RulePayload struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// MemoryPayload is the stored form of a create_memory proposal.
type MemoryPayload struct {
	Content    string `json:"content"`
	Importance int    `json:"importance"`
}

// NormalizeRule trims and checks the arguments of save_global_rule.
func NormalizeRule(key, value string) (RulePayload, error) {
	key, value = strings.TrimSpace(key), strings.TrimSpace(value)
	if key == "" || value == "" {
		return RulePayload{}, &InvalidError{"a rule needs a non-empty key and value"}
	}
	if n := utf8.RuneCountInString(key); n > MaxRuleKeyRunes {
		return RulePayload{}, &InvalidError{fmt.Sprintf("the rule key is %d characters; the limit is %d", n, MaxRuleKeyRunes)}
	}
	if n := utf8.RuneCountInString(value); n > MaxRuleValueRunes {
		return RulePayload{}, &InvalidError{fmt.Sprintf("the rule is %d characters; the limit is %d, make it shorter", n, MaxRuleValueRunes)}
	}
	// The rules are in every prompt and in the backups, so a secret has no place there either.
	if kind, ok := ruleSecret(key, value); ok {
		metrics.MemorySecretRejected.WithLabelValues("rule", kind).Inc()
		return RulePayload{}, &InvalidError{fmt.Sprintf("the rule holds a %s value; passwords, PINs, card numbers and IBANs are never saved in rules. Do not retry with the value: tell the user it was not saved and why (you may propose the rule without the value)", kind)}
	}
	return RulePayload{Key: key, Value: value}, nil
}

// ruleSecret tells whether a rule holds a secret, and of which kind. A value of one word is read
// together with the key too: "парола за пощата" and "Kotka12" are a secret only side by side.
func ruleSecret(key, value string) (kind string, ok bool) {
	texts := []string{key, value}
	if len(strings.Fields(value)) == 1 {
		texts = append(texts, key+" е "+value)
	}
	for _, text := range texts {
		if kind, ok := textutil.LooksSecret(text); ok {
			return kind, true
		}
	}
	return "", false
}

// NormalizeMemory trims and checks the arguments of create_memory. An importance
// of 0 means "not given".
func NormalizeMemory(content string, importance int) (MemoryPayload, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return MemoryPayload{}, &InvalidError{"a memory needs a non-empty content"}
	}
	if n := utf8.RuneCountInString(content); n > MaxMemoryRunes {
		return MemoryPayload{}, &InvalidError{fmt.Sprintf("the memory is %d characters; the limit is %d, keep one short fact", n, MaxMemoryRunes)}
	}
	// P123: a secret never goes into a memory. The model is told not to retry with the value and
	// to tell the user; the fact without the value ("has a card at bank X") may still be saved.
	if kind, ok := textutil.LooksSecret(content); ok {
		metrics.MemorySecretRejected.WithLabelValues("tool", kind).Inc()
		return MemoryPayload{}, &InvalidError{fmt.Sprintf("the memory holds a %s value; passwords, PINs, card numbers and IBANs are never saved in memories. Do not retry with the value: tell the user it was not saved and why (you may save the fact without the value)", kind)}
	}
	if importance == 0 {
		importance = DefaultImportance
	}
	if importance < MinImportance || importance > MaxImportance {
		return MemoryPayload{}, &InvalidError{fmt.Sprintf("importance must be between %d and %d", MinImportance, MaxImportance)}
	}
	return MemoryPayload{Content: content, Importance: importance}, nil
}

// WritePayload is the stored form of a write_file proposal. OldRunes and KeptPercent are set
// for a replacement of a file that has text: how long that text is now, and what share of its
// lines the new text keeps. They are what lets the user, who confirms, see what a "replace"
// costs: in the chat of 2026-11-21 a request to "keep adding to the file" was answered with
// three replacements, and the third kept a third of the file.
type WritePayload struct {
	Mode        string `json:"mode"`
	Name        string `json:"name"`
	Content     string `json:"content"`
	OldRunes    int    `json:"old_runes,omitempty"`
	KeptPercent int    `json:"kept_percent,omitempty"`
	// Source is the address of a page the server saved whole (ProposePage): the text is the
	// page's, not the model's, and may be as large as a saved page.
	Source string `json:"source,omitempty"`
}

// LossyKeptPercent is the share of the lines of a file that a replacement keeps, under which
// it is shown as a loss: the user is warned, and so is the model.
const LossyKeptPercent = 50

// KeptPercent is the share, in whole percent, of the non-empty lines of old that are lines of
// next as well (compared with the white space at the ends cut off). 100 for a text with no
// line at all.
func KeptPercent(old, next string) int {
	lines := func(text string) []string {
		var out []string
		for _, line := range strings.Split(text, "\n") {
			if line = strings.TrimSpace(line); line != "" {
				out = append(out, line)
			}
		}
		return out
	}
	oldLines := lines(old)
	if len(oldLines) == 0 {
		return 100
	}
	inNext := map[string]bool{}
	for _, line := range lines(next) {
		inNext[line] = true
	}
	kept := 0
	for _, line := range oldLines {
		if inNext[line] {
			kept++
		}
	}
	return kept * 100 / len(oldLines)
}

// ApplyError: an approved proposal cannot be applied as it stands (the file it wanted to
// make is there now, the file it wanted to change is gone, there is no room). The
// proposal stays open; the reason is for the user, in Bulgarian.
type ApplyError struct{ Reason string }

func (e *ApplyError) Error() string { return e.Reason }

// previewRunes is how much of the text of a file a proposal shows.
const previewRunes = 160

// Proposal is a proposal as the API and the bots show it.
type Proposal struct {
	ID        int64  `json:"id"`
	Kind      string `json:"kind"`
	Status    string `json:"status"`
	SessionID string `json:"session_id"`
	// Summary is a one line description in Bulgarian, ready to show.
	Summary string `json:"summary"`
	// Key and Value are set for a rule, Content and Importance for a memory.
	Key        string `json:"key,omitempty"`
	Value      string `json:"value,omitempty"`
	Content    string `json:"content,omitempty"`
	Importance int    `json:"importance,omitempty"`
	// FileName and FileMode are set for a file write; the text is in Content.
	FileName string `json:"file_name,omitempty"`
	FileMode string `json:"file_mode,omitempty"`
	// Source is the address of a page saved whole (ProposePage); Content is then only its start.
	Source string `json:"source,omitempty"`
	// OldRunes and KeptPercent are those of the payload of a replacement (WritePayload); not
	// part of the contract, the summary says them to the user and the tool to the model.
	OldRunes    int `json:"-"`
	KeptPercent int `json:"-"`
	// ExternalSources lists where untrusted text came from in the turn that made
	// the proposal; empty means only the conversation.
	ExternalSources []string  `json:"external_sources"`
	CreatedAt       time.Time `json:"created_at"`
}

// toProposal turns a row into a proposal with a text the person can read.
func toProposal(row db.PendingAction) (Proposal, error) {
	p := Proposal{
		ID:              row.ID,
		Kind:            row.Kind,
		Status:          row.Status,
		SessionID:       row.SessionID,
		ExternalSources: row.ExternalSources,
		CreatedAt:       row.CreatedAt,
	}
	if p.ExternalSources == nil {
		p.ExternalSources = []string{}
	}

	switch row.Kind {
	case KindSaveRule:
		var payload RulePayload
		if err := json.Unmarshal(row.Payload, &payload); err != nil {
			return Proposal{}, fmt.Errorf("proposal %d has an unreadable payload: %w", row.ID, err)
		}
		p.Key, p.Value = payload.Key, payload.Value
		p.Summary = fmt.Sprintf("Правило „%s“: %s", payload.Key, payload.Value)
	case KindSaveStyleNote:
		var payload RulePayload
		if err := json.Unmarshal(row.Payload, &payload); err != nil {
			return Proposal{}, fmt.Errorf("proposal %d has an unreadable payload: %w", row.ID, err)
		}
		p.Key, p.Value = payload.Key, payload.Value
		p.Summary = "Как говорим: " + payload.Value
	case KindCreateMemory:
		var payload MemoryPayload
		if err := json.Unmarshal(row.Payload, &payload); err != nil {
			return Proposal{}, fmt.Errorf("proposal %d has an unreadable payload: %w", row.ID, err)
		}
		p.Content, p.Importance = payload.Content, payload.Importance
		p.Summary = "Спомен: " + payload.Content
	case KindWriteFile:
		var payload WritePayload
		if err := json.Unmarshal(row.Payload, &payload); err != nil {
			return Proposal{}, fmt.Errorf("proposal %d has an unreadable payload: %w", row.ID, err)
		}
		p.FileName, p.FileMode, p.Content = payload.Name, payload.Mode, payload.Content
		if payload.Source != "" {
			// A saved page may be megabytes: the client is shown its start; the whole text stays
			// here and is what an approval writes.
			p.Source, p.Content = payload.Source, pagePreview(payload.Content)
		}
		p.OldRunes, p.KeptPercent = payload.OldRunes, payload.KeptPercent
		p.Summary = writeSummary(payload)
	default:
		return Proposal{}, fmt.Errorf("proposal %d has an unknown kind %q", row.ID, row.Kind)
	}
	return p, nil
}

// writeSummary is the one line a file write is shown as: what is done to which file, and
// the beginning of the text, so that the user can decide.
func writeSummary(p WritePayload) string {
	what := "Нов файл"
	// size is what the line says of the text: its length, or for a replacement of a file that
	// has text, what it costs (see WritePayload).
	size := fmt.Sprintf(" (%d знака)", utf8.RuneCountInString(p.Content))
	switch p.Mode {
	case WriteReplace:
		what = "Замяна на файла"
		if p.OldRunes > 0 {
			figures := fmt.Sprintf("сега %d знака, новият е %d", p.OldRunes, utf8.RuneCountInString(p.Content))
			if p.KeptPercent < LossyKeptPercent {
				size = fmt.Sprintf(" — ВНИМАНИЕ: губи се по-голямата част от сегашния текст (%s, запазва само %d %% от редовете му)", figures, p.KeptPercent)
			} else {
				size = fmt.Sprintf(" (%s, запазва %d %% от редовете му)", figures, p.KeptPercent)
			}
		}
	case WriteAppend:
		what = "Добавяне към файла"
	}
	if p.Source != "" {
		what = "Нов файл с цялата страница"
		size = fmt.Sprintf(" (%d знака, %.0f KB, от %s)", utf8.RuneCountInString(p.Content), float64(len(p.Content))/1024, sourceHost(p.Source))
	}
	text := textutil.Cut(strings.Join(strings.Fields(p.Content), " "), previewRunes, "…")
	return fmt.Sprintf("%s „%s“%s: %s", what, p.Name, size, text)
}

// Service stores and decides proposals.
type Service struct {
	db        *db.Database
	retrieval *retrieval.RetrievalService
	now       func() time.Time
	// files is where an approved file write goes; nil means files are not enabled.
	files *userfiles.Store
}

// NewService creates a Service.
func NewService(database *db.Database, r *retrieval.RetrievalService) *Service {
	return &Service{db: database, retrieval: r, now: time.Now}
}

// WithFiles lets the service make proposals to write files and apply them.
func (s *Service) WithFiles(store *userfiles.Store) *Service {
	s.files = store
	return s
}

// ProposeWrite leaves a write_file proposal: mode is WriteCreate, WriteReplace or
// WriteAppend. It fails now, while the model can still tell the user, when the name or
// the text cannot be used, when a new file's name is taken (userfiles.ErrExists) or when
// the file to change is not there (userfiles.ErrNotFound).
func (s *Service) ProposeWrite(ctx context.Context, userID uuid.UUID, sessionID, mode, name, content string, external []string) (Proposal, error) {
	if s.files == nil {
		return Proposal{}, &InvalidError{"files are not enabled"}
	}
	if mode != WriteCreate && mode != WriteReplace && mode != WriteAppend {
		return Proposal{}, &InvalidError{"unknown way of writing a file"}
	}
	if err := userfiles.ValidateName(name); err != nil {
		return Proposal{}, asInvalid(err)
	}
	if err := s.files.CheckContent(content); err != nil {
		return Proposal{}, asInvalid(err)
	}
	_, statErr := s.files.Stat(userID, name)
	switch {
	case statErr != nil && !errors.Is(statErr, userfiles.ErrNotFound):
		return Proposal{}, statErr
	case mode == WriteCreate && statErr == nil:
		return Proposal{}, userfiles.ErrExists
	case mode != WriteCreate && statErr != nil:
		return Proposal{}, userfiles.ErrNotFound
	}
	payload := WritePayload{Mode: mode, Name: name, Content: content}
	if mode == WriteReplace {
		// Read, not trusted to be there: the text it replaces is only for the figures.
		old, _, err := s.files.Text(userID, name)
		if err != nil && !errors.Is(err, userfiles.ErrNotFound) {
			slog.WarnContext(ctx, "the file a write replaces could not be read; its figures are left out", "err", err)
		}
		if err == nil && old != "" {
			payload.OldRunes = utf8.RuneCountInString(old)
			payload.KeptPercent = KeptPercent(old, content)
		}
	}
	p, err := s.propose(ctx, userID, sessionID, KindWriteFile, payload, external)
	if err != nil {
		return p, err
	}
	// The older open writes of this file in the conversation are left behind (2026-11-28: each
	// "продължи" of a plan proposed the same file again, four waited, and an older one approved
	// after the newer would have put the older text back).
	dropped, err := s.db.Queries.RejectOlderFileWrites(ctx, db.RejectOlderFileWritesParams{
		UserID: userID, SessionID: sessionID, Name: name, KeepID: p.ID, Mode: mode, Content: content,
	})
	if err != nil {
		slog.WarnContext(ctx, "the older writes of a file could not be dropped; they still wait", "err", err)
	} else if dropped > 0 {
		metrics.Proposals.WithLabelValues(KindWriteFile, "superseded").Add(float64(dropped))
		slog.InfoContext(ctx, "older writes of the same file were dropped", "proposal_id", p.ID, "dropped", dropped)
	}
	return p, nil
}

// pagePreviewRunes is how much of a saved page the client is shown before the approval.
const pagePreviewRunes = 4000

// pagePreview is the start of a saved page, with what is left of it said.
func pagePreview(text string) string {
	runes := []rune(text)
	if len(runes) <= pagePreviewRunes {
		return text
	}
	return string(runes[:pagePreviewRunes]) + fmt.Sprintf("\n\n[… още %d знака от страницата — ще бъдат записани всичките]", len(runes)-pagePreviewRunes)
}

// sourceHost is the site of a saved page, for the summary.
func sourceHost(source string) string {
	if u, err := url.Parse(source); err == nil && u.Hostname() != "" {
		return u.Hostname()
	}
	return source
}

// ProposePage leaves the proposal of a new file with the whole text of a page that the server
// took from the web (the tool save_page): the text is the page's, so it is checked as a saved
// page (userfiles.CheckPage), and source is the address it came from. The name must be free.
func (s *Service) ProposePage(ctx context.Context, userID uuid.UUID, sessionID, name, content, source string, external []string) (Proposal, error) {
	if s.files == nil {
		return Proposal{}, &InvalidError{"files are not enabled"}
	}
	if source == "" {
		return Proposal{}, &InvalidError{"a saved page needs the address it came from"}
	}
	if err := userfiles.ValidateName(name); err != nil {
		return Proposal{}, asInvalid(err)
	}
	if err := s.files.CheckPage(content); err != nil {
		return Proposal{}, asInvalid(err)
	}
	switch _, err := s.files.Stat(userID, name); {
	case err == nil:
		return Proposal{}, userfiles.ErrExists
	case !errors.Is(err, userfiles.ErrNotFound):
		return Proposal{}, err
	}
	return s.propose(ctx, userID, sessionID, KindWriteFile, WritePayload{Mode: WriteCreate, Name: name, Content: content, Source: source}, external)
}

// asInvalid turns the refusal of the file store into the one of this package, so that the
// tools handle a bad file name like a bad rule.
func asInvalid(err error) error {
	var invalid *userfiles.InvalidError
	if errors.As(err, &invalid) {
		return &InvalidError{Reason: invalid.Reason}
	}
	return err
}

// ProposeRule leaves a save_global_rule proposal. external names the sources of
// untrusted text the turn read.
func (s *Service) ProposeRule(ctx context.Context, userID uuid.UUID, sessionID, key, value string, external []string) (Proposal, error) {
	return s.proposeRuleOf(ctx, userID, sessionID, KindSaveRule, RuleKindRule, key, value, external)
}

// ProposeStyleNote leaves a save_style_note proposal: an observation of how the user
// likes to be talked to. Like a rule it is in every prompt, so it waits for the
// user's confirmation; a wrong generalisation would bend every conversation.
func (s *Service) ProposeStyleNote(ctx context.Context, userID uuid.UUID, sessionID, key, value string, external []string) (Proposal, error) {
	return s.proposeRuleOf(ctx, userID, sessionID, KindSaveStyleNote, RuleKindStyle, key, value, external)
}

// proposeRuleOf leaves a proposal of a line of global_rules of the kind ruleKind (a rule or a
// note on how to talk): both are in every prompt, so both wait for the user.
func (s *Service) proposeRuleOf(ctx context.Context, userID uuid.UUID, sessionID, kind, ruleKind, key, value string, external []string) (Proposal, error) {
	payload, err := NormalizeRule(key, value)
	if err != nil {
		return Proposal{}, err
	}
	// Fail now, while the model can still tell the user, instead of at approval.
	if err := s.checkRuleRoom(ctx, userID, ruleKind, payload.Key); err != nil {
		return Proposal{}, err
	}
	return s.propose(ctx, userID, sessionID, kind, payload, external)
}

// ProposeMemory leaves a create_memory proposal.
func (s *Service) ProposeMemory(ctx context.Context, userID uuid.UUID, sessionID, content string, importance int, external []string) (Proposal, error) {
	payload, err := NormalizeMemory(content, importance)
	if err != nil {
		return Proposal{}, err
	}
	return s.propose(ctx, userID, sessionID, KindCreateMemory, payload, external)
}

// propose stores a proposal that waits for the person; the old ones nobody answered go first, and only
// MaxPending may wait.
func (s *Service) propose(ctx context.Context, userID uuid.UUID, sessionID, kind string, payload any, external []string) (Proposal, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return Proposal{}, fmt.Errorf("failed to encode the proposal: %w", err)
	}

	// Old unanswered proposals expire, so they do not fill the limit forever.
	if _, err := s.db.Queries.DeleteStalePendingActions(ctx, db.DeleteStalePendingActionsParams{
		UserID:    userID,
		CreatedAt: s.now().Add(-PendingTTL),
	}); err != nil {
		return Proposal{}, fmt.Errorf("failed to expire old proposals: %w", err)
	}

	open, err := s.db.Queries.CountPendingActions(ctx, userID)
	if err != nil {
		return Proposal{}, fmt.Errorf("failed to count open proposals: %w", err)
	}
	if open >= MaxPending {
		return Proposal{}, ErrTooManyPending
	}

	if external == nil {
		external = []string{}
	}
	sum := sha256.Sum256(append([]byte(kind+"\x00"), raw...))
	row, err := s.db.Queries.CreatePendingAction(ctx, db.CreatePendingActionParams{
		UserID:          userID,
		SessionID:       sessionID,
		Kind:            kind,
		Payload:         raw,
		PayloadHash:     hex.EncodeToString(sum[:]),
		ExternalSources: external,
	})
	if err != nil {
		return Proposal{}, fmt.Errorf("failed to store the proposal: %w", err)
	}

	slog.Info("proposal created",
		"id", row.ID, "kind", kind, "user_id", userID, "session_id", sessionID, "external_sources", external)
	metrics.Proposals.WithLabelValues(kind, "created").Inc()
	return toProposal(row)
}

// Pending lists the open proposals of a user, oldest first.
func (s *Service) Pending(ctx context.Context, userID uuid.UUID) ([]Proposal, error) {
	rows, err := s.db.Queries.ListPendingActions(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("failed to list proposals: %w", err)
	}
	out := make([]Proposal, 0, len(rows))
	cutoff := s.now().Add(-PendingTTL)
	for _, row := range rows {
		if row.CreatedAt.Before(cutoff) {
			continue
		}
		p, err := toProposal(row)
		if err != nil {
			slog.Error("skipping an unreadable proposal", "err", err)
			continue
		}
		out = append(out, p)
	}
	return out, nil
}

// Reject closes a proposal without applying it.
func (s *Service) Reject(ctx context.Context, userID uuid.UUID, id int64) (Proposal, error) {
	row, err := s.claim(ctx, userID, id, StatusRejected)
	if err != nil {
		return Proposal{}, err
	}
	slog.Info("proposal rejected", "id", id, "kind", row.Kind, "user_id", userID)
	metrics.Proposals.WithLabelValues(row.Kind, "rejected").Inc()
	return toProposal(row)
}

// Approve applies a proposal: the rule or the note is saved, the memory is created. The
// proposal is claimed first, so two taps cannot apply it twice; if applying
// fails it is reopened and the user can try again.
func (s *Service) Approve(ctx context.Context, userID uuid.UUID, id int64) (Proposal, error) {
	row, err := s.claim(ctx, userID, id, StatusApproved)
	if err != nil {
		return Proposal{}, err
	}

	if err := s.apply(ctx, userID, row); err != nil {
		// The caller's context may be what failed, so the reopening must not use it.
		reopenCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if reopenErr := s.db.Queries.ReopenPendingAction(reopenCtx, db.ReopenPendingActionParams{
			ID: id, UserID: userID, Status: StatusApproved,
		}); reopenErr != nil {
			slog.Error("failed to reopen a proposal that could not be applied", "id", id, "err", reopenErr)
		}
		return Proposal{}, err
	}

	slog.Info("proposal approved", "id", id, "kind", row.Kind, "user_id", userID)
	metrics.Proposals.WithLabelValues(row.Kind, "approved").Inc()
	return toProposal(row)
}

// claim moves an open proposal to status, or says why it cannot.
func (s *Service) claim(ctx context.Context, userID uuid.UUID, id int64, status string) (db.PendingAction, error) {
	// The age only grows: a proposal past PendingTTL now is past it at the update too.
	open, err := s.db.Queries.GetPendingAction(ctx, db.GetPendingActionParams{ID: id, UserID: userID})
	if err == nil && open.Status == StatusPending && open.CreatedAt.Before(s.now().Add(-PendingTTL)) {
		return db.PendingAction{}, ErrExpired
	}
	row, err := s.db.Queries.DecidePendingAction(ctx, db.DecidePendingActionParams{ID: id, UserID: userID, Status: status})
	if err == nil {
		return row, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return db.PendingAction{}, fmt.Errorf("failed to decide the proposal: %w", err)
	}

	// Either it never existed for this user or someone decided it first.
	if _, getErr := s.db.Queries.GetPendingAction(ctx, db.GetPendingActionParams{ID: id, UserID: userID}); getErr != nil {
		if errors.Is(getErr, sql.ErrNoRows) {
			return db.PendingAction{}, ErrNotFound
		}
		return db.PendingAction{}, fmt.Errorf("failed to read the proposal: %w", getErr)
	}
	return db.PendingAction{}, ErrNotPending
}

// apply does what an approved proposal says: saves the rule or the memory, or writes the file.
func (s *Service) apply(ctx context.Context, userID uuid.UUID, row db.PendingAction) error {
	switch row.Kind {
	case KindSaveRule, KindSaveStyleNote:
		var payload RulePayload
		if err := json.Unmarshal(row.Payload, &payload); err != nil {
			return fmt.Errorf("proposal %d has an unreadable payload: %w", row.ID, err)
		}
		kind := RuleKindRule
		if row.Kind == KindSaveStyleNote {
			kind = RuleKindStyle
		}
		if _, secret := ruleSecret(payload.Key, payload.Value); secret {
			// A proposal made before 2026-12-31 (new ones are refused by NormalizeRule).
			return &ApplyError{Reason: "Правилата не пазят пароли, ПИН-ове, номера на карти и IBAN — това правило не е записано. Отхвърли предложението."}
		}
		if err := s.checkRuleRoom(ctx, userID, kind, payload.Key); err != nil {
			return err
		}
		if err := s.db.Queries.SaveGlobalRule(ctx, db.SaveGlobalRuleParams{
			UserID: userID, Kind: kind, Key: payload.Key, Value: payload.Value,
		}); err != nil {
			return fmt.Errorf("failed to save the %s: %w", kind, err)
		}
		return nil

	case KindCreateMemory:
		var payload MemoryPayload
		if err := json.Unmarshal(row.Payload, &payload); err != nil {
			return fmt.Errorf("proposal %d has an unreadable payload: %w", row.ID, err)
		}
		metadata, _ := json.Marshal(map[string]any{
			"source":           "approved_proposal",
			"proposal_id":      row.ID,
			"external_sources": row.ExternalSources,
		})
		_, err := s.retrieval.CreateMemory(ctx, userID, payload.Content, payload.Importance, "active",
			pqtype.NullRawMessage{RawMessage: metadata, Valid: true})
		if errors.Is(err, db.ErrMemorySecret) {
			// A proposal made before P123 (new ones are refused by NormalizeMemory).
			return &ApplyError{Reason: "Спомените не пазят пароли, ПИН-ове, номера на карти и IBAN — този спомен не е записан. Отхвърли предложението."}
		}
		if err != nil && !errors.Is(err, db.ErrMemoryExists) {
			return fmt.Errorf("failed to save the memory: %w", err)
		}
		return nil

	case KindWriteFile:
		var payload WritePayload
		if err := json.Unmarshal(row.Payload, &payload); err != nil {
			return fmt.Errorf("proposal %d has an unreadable payload: %w", row.ID, err)
		}
		return s.applyWrite(userID, payload)
	}
	return fmt.Errorf("proposal %d has an unknown kind %q", row.ID, row.Kind)
}

// applyWrite writes the file of an approved proposal. The state of the folder is checked
// again by the store: the file may have appeared or gone since the proposal was made.
func (s *Service) applyWrite(userID uuid.UUID, p WritePayload) error {
	if s.files == nil {
		return &ApplyError{Reason: "Файловете не са включени."}
	}
	var err error
	switch p.Mode {
	case WriteCreate:
		if p.Source != "" {
			_, err = s.files.CreatePage(userID, p.Name, p.Content)
		} else {
			_, err = s.files.Create(userID, p.Name, p.Content)
		}
	case WriteReplace:
		_, err = s.files.Replace(userID, p.Name, p.Content)
	case WriteAppend:
		_, err = s.files.Append(userID, p.Name, p.Content)
	default:
		return fmt.Errorf("unknown way of writing a file: %q", p.Mode)
	}

	var invalid *userfiles.InvalidError
	switch {
	case err == nil:
		return nil
	case errors.Is(err, userfiles.ErrExists):
		return &ApplyError{Reason: fmt.Sprintf("Файлът „%s“ вече съществува. Отхвърли предложението и поискай замяна.", p.Name)}
	case errors.Is(err, userfiles.ErrNotFound):
		return &ApplyError{Reason: fmt.Sprintf("Файлът „%s“ вече го няма. Отхвърли предложението.", p.Name)}
	case errors.Is(err, userfiles.ErrTooManyFiles):
		return &ApplyError{Reason: "Има твърде много файлове — първо изтрий някой."}
	case errors.Is(err, userfiles.ErrQuotaExceeded):
		return &ApplyError{Reason: "Няма място за още файлове — първо изтрий някой."}
	case errors.As(err, &invalid):
		return &ApplyError{Reason: "Не мога да запиша файла: " + invalid.Reason}
	}
	return fmt.Errorf("failed to write the file: %w", err)
}

// checkRuleRoom fails when saving key as a row of kind (RuleKindRule or
// RuleKindStyle) would exceed the limit of that kind (MaxActiveRules, MaxStyleNotes).
// Replacing an existing one always has room.
func (s *Service) checkRuleRoom(ctx context.Context, userID uuid.UUID, kind, key string) error {
	exists, err := s.db.Queries.GlobalRuleExists(ctx, db.GlobalRuleExistsParams{UserID: userID, Kind: kind, Key: key})
	if err != nil {
		return fmt.Errorf("failed to look up the %s: %w", kind, err)
	}
	if exists {
		return nil
	}
	count, err := s.db.Queries.CountGlobalRules(ctx, db.CountGlobalRulesParams{UserID: userID, Kind: kind})
	if err != nil {
		return fmt.Errorf("failed to count the %ss: %w", kind, err)
	}
	if kind == RuleKindStyle {
		if count >= MaxStyleNotes {
			return ErrTooManyStyleNotes
		}
		return nil
	}
	if count >= MaxActiveRules {
		return ErrTooManyRules
	}
	return nil
}
