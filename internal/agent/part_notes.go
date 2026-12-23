package agent

import (
	"crypto/sha256"
	"sync"
)

// maxPartNotes is how many notes are kept, about twenty books read in parts.
const maxPartNotes = 256

// partNotes keeps the notes of the local model on the parts of long files while the server runs, by what
// was read. Reading a novel takes a minute or two, and after "обобщи ми я" comes "а каква е главната идея?".
type partNotes struct {
	mu    sync.Mutex
	notes map[[sha256.Size]byte]string
	order [][sha256.Size]byte
}

func partNotesKey(prompt, text string) [sha256.Size]byte {
	return sha256.Sum256([]byte(prompt + "\x00" + text))
}

func (c *partNotes) get(prompt, text string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	notes, ok := c.notes[partNotesKey(prompt, text)]
	return notes, ok
}

// keep adds the notes on a text; the oldest give way when there are too many.
func (c *partNotes) keep(prompt, text, notes string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	key := partNotesKey(prompt, text)
	if c.notes == nil {
		c.notes = map[[sha256.Size]byte]string{}
	}
	if _, ok := c.notes[key]; !ok {
		c.order = append(c.order, key)
	}
	c.notes[key] = notes
	if len(c.order) > maxPartNotes {
		delete(c.notes, c.order[0])
		c.order = c.order[1:]
	}
}
