package agent

import (
	"strings"

	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/asks"
)

// userURLKeys lists the keys (see asks.URLKey) of the addresses in the messages the person
// wrote. What the assistant wrote, and what tools returned, is not here: a tool that
// fetches addresses fetches only the ones the person gave, so that an address can never be
// the way out for something the model read.
func userURLKeys(messages []openai.ChatCompletionMessage) map[string]string {
	keys := map[string]string{}
	for _, m := range messages {
		if m.Role != openai.ChatMessageRoleUser {
			continue
		}
		for _, u := range asks.URLs(m.Content) {
			if k := asks.URLKey(u); k != "" {
				if _, known := keys[k]; !known {
					keys[k] = u
				}
			}
		}
	}
	return keys
}

const (
	// maxLinkTypos is how many characters a link of the model may differ from the person's.
	maxLinkTypos = 4
	// minCorrectableKeyRunes: a short address differs from another by a few characters
	// without being a copy of it ("a.org/x", "a.org/y").
	minCorrectableKeyRunes = 24
)

// nearestLink returns the link the person wrote that the key is a slightly wrong copy of:
// on the same host, at most maxLinkTypos characters away (and no more than a tenth of the
// address), and strictly nearer than every other link of the person.
func nearestLink(key string, written map[string]string) (string, bool) {
	host := hostOfKey(key)
	best, second := maxLinkTypos+1, maxLinkTypos+1
	var found string
	for other, link := range written {
		if hostOfKey(other) != host || len([]rune(other)) < minCorrectableKeyRunes {
			continue
		}
		d := editDistance(key, other)
		switch {
		case d < best:
			best, second, found = d, best, link
		case d < second:
			second = d
		}
	}
	if best > maxLinkTypos || best*10 > len([]rune(key)) || second == best {
		return "", false
	}
	return found, true
}

// hostOfKey is the host in a key made by asks.URLKey.
func hostOfKey(key string) string {
	host, _, _ := strings.Cut(key, "/")
	host, _, _ = strings.Cut(host, "?")
	return host
}

// editDistance is the number of single-character changes (insert, delete, replace) that
// turn a into b.
func editDistance(a, b string) int {
	x, y := []rune(a), []rune(b)
	prev := make([]int, len(y)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(x); i++ {
		cur := make([]int, len(y)+1)
		cur[0] = i
		for j := 1; j <= len(y); j++ {
			cost := 1
			if x[i-1] == y[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(y)]
}
