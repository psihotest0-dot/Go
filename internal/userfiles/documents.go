package userfiles

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// The documents (P202, 2026-12-31): PDF, Word and the like, made by package paperwork at a request of the person, or put
// here by them. They have a folder of their own, for the file tools of the model take plain text only. The
// lists and the limits of the other files do not count them.
//
// Of a document attached to a conversation the database keeps the text (attachments/document.go). The document itself is
// kept here for a while, so that "махни страница 3" has something to work on.

const (
	// DocumentsDir holds the documents, in the folder of the user.
	DocumentsDir = "Документи"
	// originalsDir holds the attached documents, each under the number of its attachment.
	originalsDir = ".attached"
	// pasteDir holds the files of the clipboard whose own name is another one; they are replaced with every copy.
	pasteDir = ".clipboard"
	// maxOriginals and originalsAge bound them; the oldest go first.
	maxOriginals = 40
	originalsAge = 30 * 24 * time.Hour
	// maxStemRunes bounds the name of a document without its ending.
	maxStemRunes = 60
	// maxSameName is how many documents may have one name, told apart by a number.
	maxSameName = 200
)

// DocumentKinds are the kinds of document that can be worked on.
var DocumentKinds = []string{".pdf", ".docx", ".odt", ".rtf", ".jpg", ".jpeg", ".png", ".webp", ".heic", ".bmp", ".tif", ".tiff"}

// IsDocument tells whether a name is of such a kind.
func IsDocument(name string) bool {
	return slices.Contains(DocumentKinds, strings.ToLower(filepath.Ext(name)))
}

// Documents lists the documents of the person, the newest first.
func (s *Store) Documents(userID uuid.UUID) ([]Info, error) {
	user, err := s.existingRoot(userID)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer user.Close()
	return newestIn(user, DocumentsDir, IsDocument)
}

// newestIn lists the plain files of the folder dir of root that wanted takes, the newest first.
func newestIn(root *os.Root, dir string, wanted func(name string) bool) ([]Info, error) {
	entries, err := fs.ReadDir(root.FS(), dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("userfiles: failed to read the folder of the documents: %w", err)
	}
	var out []Info
	for _, e := range entries {
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() && wanted(e.Name()) {
			out = append(out, Info{Name: e.Name(), Size: info.Size(), Modified: info.ModTime()})
		}
	}
	slices.SortStableFunc(out, func(a, b Info) int { return b.Modified.Compare(a.Modified) })
	return out, nil
}

// DocumentsPath is the folder of the documents of the person on this computer.
func (s *Store) DocumentsPath(userID uuid.UUID) string {
	return filepath.Join(s.base.Name(), userID.String(), DocumentsDir)
}

// PathOfDocument is the path of a document that is there.
func (s *Store) PathOfDocument(userID uuid.UUID, name string) (string, error) {
	return s.pathOf(userID, DocumentsDir, name)
}

// PathOfFile is the path of a file of the assistant that is there.
func (s *Store) PathOfFile(userID uuid.UUID, name string) (string, error) {
	if err := ValidateName(name); err != nil {
		return "", err
	}
	return s.pathOf(userID, ".", name)
}

// PathOfOriginal is the path of the document attached as id, ErrNotFound when it is not kept any more.
func (s *Store) PathOfOriginal(userID, id uuid.UUID) (string, error) {
	user, err := s.existingRoot(userID)
	if err != nil {
		return "", err
	}
	defer user.Close()
	list, err := newestIn(user, originalsDir, func(name string) bool { return strings.HasPrefix(name, id.String()) })
	if err != nil {
		return "", err
	}
	if len(list) == 0 {
		return "", ErrNotFound
	}
	return filepath.Join(s.base.Name(), userID.String(), originalsDir, list[0].Name), nil
}

// pathOf is the path of the plain file name in the folder dir of the person: not one that leads out of it.
func (s *Store) pathOf(userID uuid.UUID, dir, name string) (string, error) {
	user, err := s.existingRoot(userID)
	if err != nil {
		return "", err
	}
	defer user.Close()
	if name != filepath.Base(name) {
		return "", ErrNotFound
	}
	info, err := user.Lstat(filepath.Join(dir, name))
	if errors.Is(err, fs.ErrNotExist) || err == nil && !info.Mode().IsRegular() {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("userfiles: failed to look at a document: %w", err)
	}
	return filepath.Join(s.base.Name(), userID.String(), dir, name), nil
}

// NewDocument is the name and the path for a new document called stem of the kind ending: a name that is taken gets a
// number. The folder is made when it is not there; the file is not.
func (s *Store) NewDocument(userID uuid.UUID, stem, ending string) (name, path string, err error) {
	unlock := s.lock(userID)
	defer unlock()
	user, err := s.userRoot(userID)
	if err != nil {
		return "", "", err
	}
	defer user.Close()
	if err := user.Mkdir(DocumentsDir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", "", fmt.Errorf("userfiles: failed to make the folder of the documents: %w", err)
	}
	if name, err = freeName(user, DocumentsDir, documentStem(stem), ending); err != nil {
		return "", "", err
	}
	return name, filepath.Join(s.base.Name(), userID.String(), DocumentsDir, name), nil
}

// freeName is stem with ending, and a number when the folder dir of root has such a file.
func freeName(root *os.Root, dir, stem, ending string) (string, error) {
	for n := 1; n <= maxSameName; n++ {
		name := stem + ending
		if n > 1 {
			name = fmt.Sprintf("%s %d%s", stem, n, ending)
		}
		if _, err := root.Lstat(filepath.Join(dir, name)); errors.Is(err, fs.ErrNotExist) {
			return name, nil
		}
	}
	return "", ErrTooManyFiles
}

// documentStem is a name a document can have, without its ending.
func documentStem(name string) string {
	name = strings.TrimSpace(ProgramFolder(name))
	if r := []rune(name); len(r) > maxStemRunes {
		name = strings.TrimSpace(string(r[:maxStemRunes]))
	}
	if utf8.RuneCountInString(name) == 0 || name == ProgramFolder("") {
		return "документ"
	}
	return name
}

// Named is a file at Path that the person knows as Name.
type Named struct{ Name, Path string }

// ForPasting are the paths of files for the clipboard, each under the name the person knows: what is pasted is called
// as its file, and an attached document is kept under a number. Only such a one is copied, in place of those of the
// time before.
func (s *Store) ForPasting(userID uuid.UUID, files []Named) ([]string, error) {
	unlock := s.lock(userID)
	defer unlock()
	user, err := s.userRoot(userID)
	if err != nil {
		return nil, err
	}
	defer user.Close()
	if err := user.Mkdir(pasteDir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, fmt.Errorf("userfiles: failed to make the folder of the clipboard: %w", err)
	}
	old, err := newestIn(user, pasteDir, func(string) bool { return true })
	if err != nil {
		return nil, err
	}
	for _, o := range old {
		_ = user.Remove(filepath.Join(pasteDir, o.Name)) // one that is being read now goes the next time
	}
	paths := make([]string, len(files))
	for i, f := range files {
		if paths[i] = f.Path; filepath.Base(f.Path) == f.Name {
			continue
		}
		data, err := os.ReadFile(f.Path)
		if err != nil {
			return nil, fmt.Errorf("userfiles: failed to read a file for the clipboard: %w", err)
		}
		ending := strings.ToLower(filepath.Ext(f.Path))
		name, err := freeName(user, pasteDir, documentStem(strings.TrimSuffix(f.Name, filepath.Ext(f.Name))), ending)
		if err != nil {
			return nil, err
		}
		if err := user.WriteFile(filepath.Join(pasteDir, name), data, 0o600); err != nil {
			return nil, fmt.Errorf("userfiles: failed to keep a file for the clipboard: %w", err)
		}
		paths[i] = filepath.Join(s.base.Name(), userID.String(), pasteDir, name)
	}
	return paths, nil
}

// KeepOriginal keeps the document attached as id, in place of an earlier one of that attachment; what is old is removed.
func (s *Store) KeepOriginal(userID, id uuid.UUID, name string, data []byte) error {
	if !IsDocument(name) {
		return nil
	}
	unlock := s.lock(userID)
	defer unlock()
	user, err := s.userRoot(userID)
	if err != nil {
		return err
	}
	defer user.Close()
	if err := user.Mkdir(originalsDir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("userfiles: failed to make the folder of the attached documents: %w", err)
	}
	if err := user.WriteFile(filepath.Join(originalsDir, id.String()+strings.ToLower(filepath.Ext(name))), data, 0o600); err != nil {
		return fmt.Errorf("userfiles: failed to keep an attached document: %w", err)
	}
	list, err := newestIn(user, originalsDir, IsDocument)
	if err != nil {
		return err
	}
	for i, old := range list {
		if i >= maxOriginals || time.Since(old.Modified) > originalsAge {
			if err := user.Remove(filepath.Join(originalsDir, old.Name)); err != nil {
				return fmt.Errorf("userfiles: failed to remove an old attached document: %w", err)
			}
		}
	}
	return nil
}

// DropOriginal removes the document attached as id, if it is kept.
func (s *Store) DropOriginal(userID, id uuid.UUID) error {
	path, err := s.PathOfOriginal(userID, id)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	unlock := s.lock(userID)
	defer unlock()
	user, err := s.existingRoot(userID)
	if err != nil {
		return err
	}
	defer user.Close()
	return user.Remove(filepath.Join(originalsDir, filepath.Base(path)))
}
