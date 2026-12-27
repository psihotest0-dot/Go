package program

// Try is a program as it was when its checks ran, and how they ended.
type Try struct {
	Files  []File `json:"files"`
	Checks Checks `json:"checks"`
}

// betterThan: more of its checks passed, and there were no fewer of them. One with fewer checks may look better only
// because the next one looks at more.
func (c Checks) betterThan(next Checks) bool { return c.Passed > next.Passed && c.All >= next.All }

// KeepBest remembers the files whose checks have just run, unless those before them did better (2026-12-27): a mend can
// make a program worse, and what is kept of one that never became green is the best of its tries. Of a change and of a
// next part nothing is kept unless it works, so there is nothing to remember.
func (p *Part) KeepBest() {
	switch {
	case p.Checks == nil || len(p.Before()) > 0:
	case p.Checks.Green:
		p.Best = nil
	case p.Best == nil || !p.Best.Checks.betterThan(*p.Checks):
		p.Best = &Try{Files: p.Files, Checks: *p.Checks}
	}
}

// BackToBest puts back the best try in place of files that did worse or were never tried; false when the files are it.
func (p *Part) BackToBest() bool {
	best := p.Best
	p.Best = nil
	if best == nil || Render(best.Files) == Render(p.Files) {
		return false
	}
	p.Files, p.Checks, p.Cut = best.Files, &best.Checks, ""
	return true
}
