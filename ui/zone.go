package ui

import "time"

// SetZone puts the time axis of every time-series chart in loc: its day
// gridlines fall on loc's midnights and its labels show loc's wall clock. nil
// goes back to time.Local, which a live window wants. A capture sets it to the
// zone it draws in, so the charts do not depend on the machine's.
func (s *Scene) SetZone(loc *time.Location) {
	s.official.Location, s.cum.Location, s.weekPct.Location = loc, loc, loc
	s.gRec.Location = loc
}
