package demo

import (
	"bytes"
	"testing"
	"time"
)

// A scenario may ask for another fixed zone, and then the labels move.
func TestCaptureZoneOptionMovesTheLabels(t *testing.T) {
	a, err := Render("diagnose", Options{})
	if err != nil {
		t.Fatal(err)
	}
	b, err := Render("diagnose", Options{Zone: time.FixedZone("X", 3600)})
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(a.SVG, b.SVG) {
		t.Error("an explicit zone changed nothing")
	}
}
