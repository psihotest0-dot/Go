// Package buildinfo says which code the running program was built from: what "go build" stamps
// into it from git.
package buildinfo

import (
	"runtime/debug"
	"time"
)

// Info is the commit of the running program. It is empty in a test binary and in a build outside
// a git folder.
type Info struct {
	Commit      string    // the full hash
	CommittedAt time.Time // when the commit was made, not when the program was built
	Uncommitted bool      // there were changes in the folder that are in no commit
}

// Read returns the commit stamped into the running program.
func Read() Info {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return Info{}
	}
	return fromSettings(info.Settings)
}

func fromSettings(settings []debug.BuildSetting) Info {
	var out Info
	for _, s := range settings {
		switch s.Key {
		case "vcs.revision":
			out.Commit = s.Value
		case "vcs.time":
			// A time that cannot be read is left out: the commit alone names the code.
			out.CommittedAt, _ = time.Parse(time.RFC3339, s.Value)
		case "vcs.modified":
			out.Uncommitted = s.Value == "true"
		}
	}
	return out
}
