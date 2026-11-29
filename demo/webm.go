package demo

import (
	"github.com/go-widgets/svg/capture"
	"github.com/go-widgets/svg/capture/webm"
)

// WebM is one rendered scenario as a video.
type WebM struct {
	*Result
	Bytes   []byte
	Quality int
}

// RenderWebM plays the scenario exactly as Render does and encodes the frames it
// recorded, rasterised, as a VP8 WebM. quality 0 means webm.DefaultQuality.
func RenderWebM(name string, o Options, quality int) (*WebM, error) {
	if err := webm.CheckQuality(quality); err != nil {
		return nil, err
	}
	if quality == 0 {
		quality = webm.DefaultQuality
	}
	r, err := Render(name, o)
	if err != nil {
		return nil, err
	}
	// Render settled the window: the zero size is the default one.
	w, h, _ := capture.Size(o.W, o.H)
	b, err := webm.Encode(r.Result, w, h, quality)
	if err != nil {
		return nil, err
	}
	return &WebM{Result: r, Bytes: b, Quality: quality}, nil
}

// WriteWebM renders the scenario to out, refusing a path inside a git work tree.
func WriteWebM(name, out string, o Options, quality int) (*WebM, error) {
	if err := capture.RefuseGitTree(out); err != nil {
		return nil, err
	}
	w, err := RenderWebM(name, o, quality)
	if err != nil {
		return nil, err
	}
	if err := capture.WriteFile(out, w.Bytes); err != nil {
		return nil, err
	}
	return w, nil
}
