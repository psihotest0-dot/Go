package program

// Stage is where the work on a big program is (2026-12-25): it is made part by part, and a part begins only
// after those before it work.
type Stage struct {
	// Parts are the things each part brings, as the person said yes to them.
	Parts [][]string `json:"parts"`
	// N is the part that is made now, from 0.
	N int `json:"n"`
	// Ready are the files of the parts that work, Checks how their checks ended, Done what they bring.
	Ready  []File   `json:"ready,omitempty"`
	Checks *Checks  `json:"checks,omitempty"`
	Done   []string `json:"done,omitempty"`
	// Left is what a part that did not work was to bring.
	Left []string `json:"left,omitempty"`
	// Broke are the checks of the earlier parts that do not pass any more.
	Broke []string `json:"broke,omitempty"`
}

// Split divides the things a program is to do into parts of about size, in their order; nil when they are
// no more than whole.
func Split(wants []string, whole, size int) [][]string {
	if len(wants) <= whole {
		return nil
	}
	n := (len(wants) + size - 1) / size
	out := make([][]string, 0, n)
	for i := range n {
		out = append(out, wants[i*len(wants)/n:(i+1)*len(wants)/n])
	}
	return out
}

// Before are the files that have to go on working: the program before a change, or the parts that are ready;
// nil for what is written from nothing.
func (p *Part) Before() []File {
	switch {
	case p.Order != nil && p.Order.Change != nil:
		return p.Order.Change.Was
	case p.Stage != nil:
		return p.Stage.Ready
	}
	return nil
}

// Begin puts the next part on top of those that work.
func (p *Part) Begin(n int) {
	p.Stage.N = n
	p.back()
	p.Checks, p.Best, p.Fixes, p.Same, p.More = nil, nil, 0, 0, 0
}

// End closes the part that was made: its files are the program from now on when it works, and are left when
// it does not. Of a first part that does not work the files stay, to be looked at.
func (p *Part) End(works bool) {
	s := p.Stage
	if works {
		s.Ready, s.Checks, s.Done = p.Files, p.Checks, append(s.Done, s.Parts[s.N]...)
		if p.Tried != nil {
			s.Broke = append(s.Broke, p.Tried.Broke...)
		}
		return
	}
	s.Left = append(s.Left, s.Parts[s.N]...)
	if len(s.Ready) > 0 {
		p.back()
		p.Checks = s.Checks
	}
}

func (p *Part) back() { p.Files, p.Cut, p.Tried = p.Stage.Ready, "", nil }
