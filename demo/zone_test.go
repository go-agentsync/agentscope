package demo

import (
	"bytes"
	"testing"
	"time"
)

// A capture is the same bytes on every machine: the drawn times do not follow
// the machine's zone. The machine's zone is time.Local, swapped here for zones
// an hour or more apart.
func TestCaptureBytesDoNotDependOnTheMachineZone(t *testing.T) {
	saved := time.Local
	t.Cleanup(func() { time.Local = saved })
	var out [][]byte
	for _, z := range []*time.Location{time.UTC, time.FixedZone("CET", 3600), time.FixedZone("PST", -8*3600)} {
		time.Local = z
		r, err := Render("diagnose", Options{})
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, r.SVG)
	}
	for i := 1; i < len(out); i++ {
		if !bytes.Equal(out[0], out[i]) {
			t.Errorf("the capture under zone %d differs from UTC (%d vs %d bytes)", i, len(out[i]), len(out[0]))
		}
	}
}
