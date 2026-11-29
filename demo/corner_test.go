package demo

import (
	"testing"
	"time"

	"github.com/go-agentsync/agentscope/ui"
	"github.com/go-widgets/painter"
	"github.com/go-widgets/svg/capture"
)

// cornerPx is the side of the top-left square the probe looks at.
const cornerPx = 14

// strayInCorner plays a scenario against a fresh Scene and, after every step,
// counts the pixels in the top-left cornerPx square that differ from the pixel at
// (0,0): the window's own background. Nothing legitimate is drawn there, so what
// differs is a glyph fragment a widget left off its own bounds (a child a box had
// no room for, drawn at a stale or negative position).
func strayInCorner(t *testing.T, name string) (perFrame []int) {
	t.Helper()
	sc, err := Lookup(name)
	if err != nil {
		t.Fatal(err)
	}
	w, h, err := capture.Size(0, 0)
	if err != nil {
		t.Fatal(err)
	}
	saved := time.Local
	time.Local = time.UTC
	defer func() { time.Local = saved }()
	scene := ui.NewScene(w, h)
	env := &Env{Scene: scene, VM: scene.VM()}
	for _, st := range sc.Steps() {
		st.Do(env)
		buf := make([]byte, w*h*4)
		scene.DrawTo(painter.NewPixelPainter(buf, w, h))
		n := 0
		for y := 0; y < cornerPx; y++ {
			for x := 0; x < cornerPx; x++ {
				o := (y*w + x) * 4
				if buf[o] != buf[0] || buf[o+1] != buf[1] || buf[o+2] != buf[2] {
					n++
				}
			}
		}
		perFrame = append(perFrame, n)
	}
	return perFrame
}

// TestDiagnoseCornerHoldsNoStrayGlyphs guards against children a box shed being
// painted anyway, at stale bounds, at the window's top left.
func TestDiagnoseCornerHoldsNoStrayGlyphs(t *testing.T) {
	for i, n := range strayInCorner(t, "diagnose") {
		if n != 0 {
			t.Errorf("frame %d: %d stray pixels in the top-left %dx%d corner", i, n, cornerPx, cornerPx)
		}
	}
}
