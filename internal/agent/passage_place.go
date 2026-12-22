package agent

import "go-monolith/internal/ingest"

// Where in its book a passage stands, for the model (P181): the chapter and the page, and whether it is a
// foreword. Lili names the place when she quotes or is asked where a thing is written, and does not give
// the words of a translator's foreword as those of Marcus Aurelius (В3 of P179: 2 times of 3).
const (
	placeKey       = "where"
	frontMatterKey = "front_matter"
	placesNoteKey  = "about_where"
	placesNote     = "`where` is the chapter and the printed page of the passage. Name it when you quote, or when he asks where it is written; never make one up for a passage that has none."
	frontNote      = " A passage with `front_matter` is from the foreword or from a part about the book and its author: somebody else may have written it, so never quote it as the words of the author."
)

// withPlace adds the place of a passage to what the model reads of it.
func withPlace(result map[string]interface{}, p ingest.Place) map[string]interface{} {
	if where := p.String(); where != "" {
		result[placeKey] = where
	}
	if p.Kind == ingest.KindFront {
		result[frontMatterKey] = true
	}
	return result
}

// tellPlaces explains the places in the result of a tool, when there are any.
func tellPlaces(out map[string]interface{}, results []map[string]interface{}) {
	note := ""
	for _, r := range results {
		if r[frontMatterKey] == true {
			out[placesNoteKey] = placesNote + frontNote
			return
		}
		if r[placeKey] != nil {
			note = placesNote
		}
	}
	if note != "" {
		out[placesNoteKey] = note
	}
}
