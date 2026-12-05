package retrieval

import (
	"context"
	"fmt"
	"log/slog"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	pgvector "github.com/pgvector/pgvector-go"

	"go-monolith/internal/db"
	"go-monolith/metrics"
)

const (
	// minNamedFileRunes is the shortest title (the file name without its extension, in
	// letters and digits) that can be taken for a file named in a question: shorter ones
	// ("go", "c", "ai") are ordinary words.
	minNamedFileRunes = 4

	// maxNamedFileTextRunes bounds the text that is searched for file names: the user's
	// message can be a pasted page.
	maxNamedFileTextRunes = 1000
)

// fileWord is the word that says a file is meant: "във файла CLBSV2", "the document
// Python Cookbook". Without one the title of a file is only words (a question about "advanced
// algorithmic trading" is not about the file "Advanced Algorithmic.pdf"), unless it holds a digit.
var fileWord = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:файл\p{L}*|документ\p{L}*|книг\p{L}*|pdf|epub|docx|file|files|document|documents|book|books)(?:[^\p{L}]|$)`)

// NamedFile is a file of the library that a question names.
type NamedFile struct {
	ID   uuid.UUID
	Name string
}

// foldName lowercases s and reduces it to its letters and digits, one space between
// the words, so that "CLBS-V2_final.pdf" and "clbs v2 final pdf" compare equal.
func foldName(s string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}), " ")
}

// fileTitle is the name of a file without its extension (".pdf", ".epub": two to five
// letters or digits after the last dot).
func fileTitle(name string) string {
	ext := path.Ext(name)
	if n := len(ext) - 1; n >= 2 && n <= 5 && !strings.ContainsAny(ext, " _-/\\") {
		return strings.TrimSuffix(name, ext)
	}
	return name
}

// distinctiveTitle tells whether a title (folded) names a file even when the question
// does not say "file": only when it holds a digit ("clbsv2", "psyhology2"), which an
// ordinary phrase seldom does. Every other title needs a file word.
func distinctiveTitle(title string) bool {
	return strings.IndexFunc(title, unicode.IsDigit) >= 0
}

// maxNamedFiles: a message that names more files than this is a list of them, not a question
// about them; the whole library is searched.
const maxNamedFiles = 4

// matchNamedFiles returns the files that texts (the user's message, the search query) name:
// the whole file name with its extension ("CLBSV2.pdf"), or its title as separate words when the
// text says "file"/"book" (or the title holds a digit). A title that is part of another file's
// name is not one ("Docker Cookbook" in "Docker Cookbook Second Edition"); files come newest first,
// so of two copies with the same name the newer one is taken. Two different files are both
// returned: "„Стоицизъм - бележки“ и „Епикурейство - бележки“" (P111, 2026-12-05) means both,
// and the longer of the two names had won alone, so every search of the turn stayed in the
// notes on Epicureanism and the answers said the notes on Stoicism held nothing.
func matchNamedFiles(files []NamedFile, texts ...string) []NamedFile {
	var hay []string
	saysFile := false
	for _, t := range texts {
		t = truncateRunes(strings.TrimSpace(t), maxNamedFileTextRunes)
		if t == "" {
			continue
		}
		hay = append(hay, " "+foldName(t)+" ")
		saysFile = saysFile || fileWord.MatchString(t)
	}
	if len(hay) == 0 {
		return nil
	}

	fulls := make([]string, len(files))
	for i, f := range files {
		fulls[i] = " " + foldName(f.Name) + " "
	}
	// partOfAnotherName: the title is also words of another file's name ("modern c" in
	// "Modern C++ Programming Cookbook ..."), so a question that holds it may mean that
	// other file; then only the whole name with its extension names the file.
	partOfAnotherName := func(i int, title string) bool {
		for j, other := range fulls {
			if j != i && other != fulls[i] && strings.Contains(other, " "+title+" ") {
				return true
			}
		}
		return false
	}

	type match struct {
		file  NamedFile
		title string
	}
	var matches []match
	for i, f := range files {
		full, title := foldName(f.Name), foldName(fileTitle(f.Name))
		if utf8.RuneCountInString(title) < minNamedFileRunes {
			continue
		}
		matched := ""
		for _, h := range hay {
			switch {
			case strings.Contains(h, " "+full+" "):
				matched = full
			case strings.Contains(h, " "+title+" ") && (saysFile || distinctiveTitle(title)) && !partOfAnotherName(i, title):
				matched = title
			}
			if matched != "" {
				break
			}
		}
		if matched != "" {
			matches = append(matches, match{f, title})
		}
	}

	// A title inside another name was never a match (partOfAnotherName); of two copies of one
	// name the newer is kept.
	var out []NamedFile
	seen := map[string]bool{}
	for _, m := range matches {
		if !seen[m.title] {
			seen[m.title] = true
			out = append(out, m.file)
		}
	}
	return out
}

// namedIn returns the files of named whose title text holds by itself, as words: the query of
// the model that picks one of the files the message named (its whole name holds the title too).
func namedIn(named []NamedFile, text string) []NamedFile {
	hay := " " + foldName(text) + " "
	var out []NamedFile
	for _, f := range named {
		if strings.Contains(hay, " "+foldName(fileTitle(f.Name))+" ") {
			out = append(out, f)
		}
	}
	return out
}

func truncateRunes(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max])
}

// FilesNamedIn returns the files of the user's library that the message and the query of a
// search name (see matchNamedFiles): when the query names one of them by itself, that one; none
// when more than maxNamedFiles are named. A failure to read the list is not an error of the
// search: the caller searches the whole library as before.
func (s *RetrievalService) FilesNamedIn(ctx context.Context, userID uuid.UUID, message, query string) []NamedFile {
	rows, err := s.db.Queries.GetIngestedFiles(ctx, userID)
	if err != nil {
		slog.WarnContext(ctx, "could not list the files to see whether the question names one", "error", err)
		return nil
	}
	files := make([]NamedFile, 0, len(rows))
	for _, r := range rows {
		if r.Status == "completed" {
			files = append(files, NamedFile{ID: r.ID, Name: r.FileName})
		}
	}
	return pickNamedFiles(matchNamedFiles(files, message, query), query)
}

// pickNamedFiles narrows the files named to the one the query names by itself, if it names
// exactly one ("Стоицизъм - бележки страсти" after a message that named two files), and gives
// none for more than maxNamedFiles.
func pickNamedFiles(named []NamedFile, query string) []NamedFile {
	if len(named) > 1 {
		if one := namedIn(named, query); len(one) == 1 {
			return one
		}
	}
	if len(named) > maxNamedFiles {
		return nil
	}
	return named
}

// minWordPrefixRunes: a word of a name looked for this long or longer also matches a longer word
// of a file name that begins with it ("дисципл" finds "Дисциплината"); a shorter one must be a whole
// word ("c" is not the start of every word with a "c").
const minWordPrefixRunes = 3

// matchFilesLike returns the files whose name holds every word of name (folded as foldName does),
// each as a whole word or, from minWordPrefixRunes letters on, as the start of a word, in the order
// of files (the newest first). A file whose whole name or title is name wins alone: "Дао дъ дзин"
// is that book, not every book with those words in a longer title.
func matchFilesLike(files []NamedFile, name string) []NamedFile {
	want := strings.Fields(foldName(name))
	if len(want) == 0 {
		return nil
	}
	folded := strings.Join(want, " ")
	for _, f := range files {
		if foldName(f.Name) == folded || foldName(fileTitle(f.Name)) == folded {
			return []NamedFile{f}
		}
	}
	var out []NamedFile
	for _, f := range files {
		words := strings.Fields(foldName(f.Name))
		if containsEveryWord(words, want) {
			out = append(out, f)
		}
	}
	return out
}

// MatchFilesLike is matchFilesLike for a caller that has the files already.
func MatchFilesLike(files []NamedFile, name string) []NamedFile { return matchFilesLike(files, name) }

// containsEveryWord tells whether every word of want is one of words, or the start of one of them
// when it is minWordPrefixRunes letters or longer.
func containsEveryWord(words, want []string) bool {
	for _, w := range want {
		prefix := utf8.RuneCountInString(w) >= minWordPrefixRunes
		found := false
		for _, have := range words {
			if have == w || (prefix && strings.HasPrefix(have, w)) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// FilesNamedLike returns the completed files of the user's library that name means (see
// matchFilesLike): for "закачи книгата <name>", where the person writes as much of the name as
// they remember.
func (s *RetrievalService) FilesNamedLike(ctx context.Context, userID uuid.UUID, name string) ([]NamedFile, error) {
	rows, err := s.db.Queries.GetIngestedFiles(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("failed to list the files: %w", err)
	}
	files := make([]NamedFile, 0, len(rows))
	for _, r := range rows {
		if r.Status == "completed" {
			files = append(files, NamedFile{ID: r.ID, Name: r.FileName})
		}
	}
	return matchFilesLike(files, name), nil
}

// SearchFileChunks is SearchRawChunks inside one file: for a question that names the
// file ("what does CLBSV2.pdf say"). Everything that the search of the whole library
// does to keep one book from filling the answer is off here (see SearchFileChunks in
// files.sql), so the answer is the passages of that file, nothing else. Without the
// embedder it has no vector to rank by and searches the whole library as before: each
// result then carries the name of its own file, and a caller that labels the passages
// with the name of this one keeps only those first (the analysis, P62).
func (s *RetrievalService) SearchFileChunks(ctx context.Context, userID, fileID uuid.UUID, query string, limit int) ([]SearchResult, error) {
	start := time.Now()
	defer func() {
		metrics.StageLatency.WithLabelValues("search_file_chunks").Observe(time.Since(start).Seconds())
	}()

	queryVec, err := s.embedQuery(ctx, query)
	if err != nil {
		return nil, err
	}
	if queryVec == nil {
		return s.searchChunks(ctx, metrics.RetrievalSearchChunks, userID, query, nil, limit, nil)
	}

	var rows []db.SearchFileChunksRow
	err = s.db.WithSearchSettings(ctx, func(q *db.Queries) (err error) {
		rows, err = q.SearchFileChunks(ctx, db.SearchFileChunksParams{
			UserID:     userID,
			FileID:     fileID,
			MatchCount: int32(limit),
			Embedding:  pgvector.NewVector(queryVec),
			TsQuery:    lexicalQuery(query, nil),
		})
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("failed to search the file: %w", err)
	}
	res := make([]SearchResult, 0, len(rows))
	for _, r := range rows {
		res = append(res, SearchResult{ID: r.ID, Content: r.Content, SourceType: "chunk", Score: r.Score, FileName: r.FileName})
	}
	return res, nil
}
