package demo

import (
	"time"

	"github.com/go-agentsync/agentscope/ui"
	"github.com/go-widgets/svg/capture"
)

// Options tune Render. The zero value renders capture.DefaultSize.
type Options struct {
	W, H int
	// Zone is the location the drawn times are written in. nil means UTC, never
	// the machine's zone: a capture is the same bytes everywhere.
	Zone *time.Location
}

// Result is one rendered scenario: the recording, and what the view-model said
// about the language when each frame was taken.
type Result struct {
	*capture.Result
	LangSel []int // the view-model's language setting when each frame was recorded
}

// Render plays the scenario against a fresh Scene and view-model and assembles
// the recorded frames into one animated SVG. It is deterministic: no clock, no
// file and no network is read.
func Render(name string, o Options) (*Result, error) {
	sc, err := Lookup(name)
	if err != nil {
		return nil, err
	}
	w, h, err := capture.Size(o.W, o.H)
	if err != nil {
		return nil, err
	}
	// The ui formats times with time.Local, which a live window wants;
	// capture.Run pins it to the zone for the length of the run, the
	// construction of the scene included. The charts take the zone as a field
	// of their own, so their axes do not hang on that pin.
	zone := o.Zone
	if zone == nil {
		zone = time.UTC
	}
	setup := func() (capture.Scene, *Env) {
		scene := ui.NewScene(w, h)
		scene.SetZone(zone)
		return scene, &Env{Scene: scene, VM: scene.VM()}
	}
	r, err := capture.Run(setup, captureSteps(sc.Steps()), capture.Options{W: w, H: h, Title: sc.Title, Zone: o.Zone},
		func(e *Env) int { return e.VM.Prefs.LangSel.Get() })
	if err != nil {
		return nil, err
	}
	return &Result{Result: r, LangSel: r.Observed}, nil
}

// Write renders the scenario and writes it to out, refusing a path inside a git
// work tree. The directory is created when missing.
func Write(name, out string, o Options) (*Result, error) {
	if err := capture.RefuseGitTree(out); err != nil {
		return nil, err
	}
	r, err := Render(name, o)
	if err != nil {
		return nil, err
	}
	if err := capture.WriteFile(out, r.SVG); err != nil {
		return nil, err
	}
	return r, nil
}
