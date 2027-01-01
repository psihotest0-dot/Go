package passport

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"time"

	"go-monolith/internal/buildinfo"
	"go-monolith/internal/db"
)

// VersionOf is the version of the running program: the commit go build stamped into it and the
// settings.
func VersionOf(settings []string) db.CodeVersion {
	build := buildinfo.Read()
	return withVersionID(db.CodeVersion{Settings: settings, Commit: build.Commit, Uncommitted: build.Uncommitted})
}

// withVersionID gives v the hash of the rest of it.
func withVersionID(v db.CodeVersion) db.CodeVersion {
	sum := sha256.Sum256([]byte(v.Commit + "\n" + strconv.FormatBool(v.Uncommitted) + "\n" + strings.Join(v.Settings, "\n")))
	v.ID = hex.EncodeToString(sum[:8])
	return v
}

// ShownStep is a step as the client gets it: with its names.
type ShownStep struct {
	StepState
	Title string `json:"title"`
	Part  string `json:"part"`
	// WhatTitle is the name of What.
	WhatTitle string `json:"what_title,omitempty"`
}

// shownFact is a fact of the turn with its name.
type shownFact struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// ShownTool is a call of a tool with its name.
type ShownTool struct {
	Tool
	Title string `json:"title"`
}

// ShownPart is a part of the path with its steps.
type ShownPart struct {
	ID    string      `json:"id"`
	Title string      `json:"title"`
	Steps []ShownStep `json:"steps"`
}

// Shown is what GET /messages/{id}/way returns.
type Shown struct {
	Version db.CodeVersion `json:"version"`
	At      time.Time      `json:"at"`
	Parts   []ShownPart    `json:"parts"`
	Record
	// Steps of the record are in Parts; the facts and the tools get their names.
	Steps []StepState `json:"steps,omitempty"`
	Facts []shownFact `json:"facts,omitempty"`
	Tools []ShownTool `json:"tools,omitempty"`
}

// Show puts the steps of a record in their parts, with the names of today. A step the code has no
// more keeps its id for a name; one that is newer than the record is not in it.
func Show(v db.CodeVersion, at time.Time, rec Record) Shown {
	known := map[StepID]Step{}
	for _, s := range Steps {
		known[s.ID] = s
	}
	out := Shown{Version: v, At: at, Record: rec}
	for _, f := range rec.Facts {
		out.Facts = append(out.Facts, shownFact{ID: f, Title: Title(f)})
	}
	for _, t := range rec.Tools {
		out.Tools = append(out.Tools, ShownTool{Tool: t, Title: Title(t.Name)})
	}
	place := map[string]int{}
	for _, s := range rec.Steps {
		step, ok := known[s.ID]
		if !ok {
			step = Step{ID: s.ID, Part: "gone", Title: string(s.ID)}
		}
		i, ok := place[step.Part]
		if !ok {
			i = len(out.Parts)
			place[step.Part] = i
			title := PartTitles[step.Part]
			if title == "" {
				title = "Стъпки, които вече ги няма"
			}
			out.Parts = append(out.Parts, ShownPart{ID: step.Part, Title: title})
		}
		out.Parts[i].Steps = append(out.Parts[i].Steps, ShownStep{StepState: s, Title: step.Title, Part: step.Part, WhatTitle: Title(s.What)})
	}
	return out
}
