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

	"go-monolith/internal/bookcard"
	"go-monolith/internal/db"
	"go-monolith/internal/ingest"
	"go-monolith/internal/textutil"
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

// NamedFile is a file of the library that a question names. The title and the author are of its card
// (internal/bookcard), "" while it has none.
type NamedFile struct {
	ID               uuid.UUID
	Name             string
	Title, TitleBG   string
	Author, AuthorBG string
	Language         string
	Category         string
}

// Book is the book as it is told to the model and to the person: its title and its author, or the name
// of the file while it has no card.
func (f NamedFile) Book() string {
	if f.Title == "" {
		return textutil.BookTitle(f.Name)
	}
	return bookcard.Card{Title: f.Title, TitleBG: f.TitleBG, Author: f.Author, AuthorBG: f.AuthorBG, Language: f.Language}.Name()
}

// BookNames are the names of the books by the names of their files. A search gives the name of the file
// of a passage: from "Bjagashtata_s_vyltsi_-_8877-b.pdf" the model told of „Биджаштатаs войци“, for
// „Бягащата с вълци“ (2026-12-22). nil gives the names of the files.
type BookNames map[string]string

// NamesOf are the names of the books that have a card.
func NamesOf(files []NamedFile) BookNames {
	names := make(BookNames, len(files))
	for _, f := range files {
		if f.Title != "" {
			names[f.Name] = f.Book()
		}
	}
	return names
}

// ForModel is the book as the model is told it: "Бягащата с вълци — Клариса Пинкола Естес", or the
// name of the file as it is.
func (n BookNames) ForModel(file string) string {
	if name := n[file]; name != "" {
		return name
	}
	return file
}

// ForPerson is the book as the person reads it: the same, or the name of the file without its extension
// and the marks of a site.
func (n BookNames) ForPerson(file string) string {
	if name := n[file]; name != "" {
		return textutil.Fit(name, maxBookNameRunes)
	}
	return textutil.BookTitle(file)
}

// maxBookNameRunes bounds the name of a book in a line for the person.
const maxBookNameRunes = 110

// BookNames reads the names of a person's books; without them (an error, which is logged) the names of
// the files are told.
func (s *RetrievalService) BookNames(ctx context.Context, userID uuid.UUID) BookNames {
	files, err := s.Library(ctx, userID)
	if err != nil {
		slog.WarnContext(ctx, "could not read the names of the books, the names of the files are told", "error", err)
		return nil
	}
	return NamesOf(files)
}

// Library is the finished files of a person, the newest first, each with what its card says.
func (s *RetrievalService) Library(ctx context.Context, userID uuid.UUID) ([]NamedFile, error) {
	rows, err := s.db.Queries.GetLibrary(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("failed to list the files: %w", err)
	}
	return FilesOf(rows), nil
}

// FilesOf are the rows of the library as named files.
func FilesOf(rows []db.GetLibraryRow) []NamedFile {
	files := make([]NamedFile, 0, len(rows))
	for _, r := range rows {
		files = append(files, NamedFile{
			ID: r.ID, Name: r.FileName, Title: r.Title, TitleBG: r.TitleBg, Author: r.Author, AuthorBG: r.AuthorBg,
			Language: r.Language, Category: r.Category,
		})
	}
	return files
}

// cutNamedText is the text that is searched for names: the message can be a pasted page.
func cutNamedText(text string) string {
	return textutil.Cut(strings.TrimSpace(text), maxNamedFileTextRunes, "")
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
		t = cutNamedText(t)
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

// FilesNamedIn returns the files of the user's library that the message and the query of a
// search are about (see BooksNamedIn).
func (s *RetrievalService) FilesNamedIn(ctx context.Context, userID uuid.UUID, message, query string) []NamedFile {
	meant, _ := s.BooksNamedIn(ctx, userID, message, query)
	return meant
}

// BooksNamedIn returns the books that the message and the query of a search are about, and all the
// books they mention. A book is named by its file (matchNamedFiles), else by its title or its author
// (booksIn). When the query names one of several by itself, that one is meant; none is when more than
// maxNamedFiles are named. A failure to read the list is not an error of the search: the caller
// searches the whole library as before.
func (s *RetrievalService) BooksNamedIn(ctx context.Context, userID uuid.UUID, message, query string) (meant, mentioned []NamedFile) {
	files, err := s.Library(ctx, userID)
	if err != nil {
		slog.WarnContext(ctx, "could not list the files to see whether the question names one", "error", err)
		return nil, nil
	}
	return BooksNamed(files, message, query)
}

// BooksNamed is BooksNamedIn for a caller that has the files already.
func BooksNamed(files []NamedFile, message, query string) (meant, mentioned []NamedFile) {
	meant, mentioned = booksIn(files, message, query)
	if named := matchNamedFiles(files, message, query); len(named) > 0 {
		meant = named
	} else if len(meant) > 1 {
		// "Сравни Сенека и Марк Аврелий", and the model searches for one of them, then for the other.
		if _, one := booksIn(meant, query); len(one) > 0 {
			meant = one
		}
	}
	return pickNamedFiles(meant, query), mentioned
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

// matchFilesLike returns the files whose name - or title, or author - holds every word of name (folded as foldName does),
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
		// The words of the card too: "Vinetu_I_-_1325-b.pdf" is „Винету“, and "Psyhology.epub" is by
		// Woodworth.
		words := strings.Fields(foldName(strings.Join([]string{f.Name, f.Title, f.TitleBG, f.Author, f.AuthorBG}, " ")))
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
	files, err := s.Library(ctx, userID)
	if err != nil {
		return nil, err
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
		return s.searchChunks(ctx, metrics.RetrievalSearchChunks, userID, query, nil, limit, DefaultPerFile, nil)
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
		res = append(res, SearchResult{ID: r.ID, Content: r.Content, SourceType: "chunk", Score: r.Score, FileName: r.FileName, Place: ingest.PlaceOf(r.Metadata)})
	}
	return res, nil
}
