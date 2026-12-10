package bills

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// The owner's requests of 2026-12-01, 17:31-17:34, in their shape (the names are made up: the bills
// are private), with the typo of the name.
func TestReadEditRequest(t *testing.T) {
	for m, want := range map[string]EditRequest{
		"върни напомнянето за Alpenblik":                       {Turn: EditOn, Name: "Alpenblik", Restore: true, ByVerb: true},
		"Nordwind Kranken Versicherung - без напомняне":        {Turn: EditOff, Name: "Nordwind Kranken Versicherung"},
		"Alpenblik със напомняне":                              {Turn: EditOn, Name: "Alpenblik"},
		"сметка Nordwind Kranken Versicherung - без напомняне": {Turn: EditOff, Name: "Nordwind Kranken Versicherung"},
		"махни напомнянето за Nordwind Kranken Versicherung":   {Turn: EditOff, Name: "Nordwind Kranken Versicherung", ByVerb: true},
		"изключи напомнянията за наема":                        {Turn: EditOff, Name: "наема", ByVerb: true},
		"включи пак напомнянето за сметката на Alpenblick":     {Turn: EditOn, Name: "Alpenblick", ByVerb: true},
		"наем: с напомняне":                                    {Turn: EditOn, Name: "наем"},
		"Лили, възстанови напомнянето за зъболекаря":           {Turn: EditOn, Name: "зъболекаря", Restore: true, ByVerb: true},
	} {
		got, ok := ReadEditRequest(m)
		assert.True(t, ok, m)
		assert.Equal(t, want, got, m)
	}
	for _, m := range []string{
		"махни напомнянето за 3 март", // a date: the reminders read it (P138)
		"запиши сметката - Beispiel Versicherung AG -31,40 евро  на месец,автоматично ,без напомняне", // a new standing bill
		"без напомняне",                          // an answer to a proposal (correction.go)
		"да, без напомняне",                      // so is this
		"автоматично, без напомняне",             // and this
		"какви сметки със напомняне имам",        // a question (question.go)
		"напомни ми утре да платя без напомняне", // nonsense, but no name of a bill
		"махни напомнянето",                      // no name
		"кога е сметката за ток с напомняне?",    // a question
	} {
		_, ok := ReadEditRequest(m)
		assert.False(t, ok, m)
	}
}
