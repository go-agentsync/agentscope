package demo

import (
	"github.com/go-widgets/svg/capture"
)

// HTML is one rendered scenario as a self-contained player page: the same SVG,
// inlined, with play/pause, a seek bar and the keyboard controls.
type HTML struct {
	*Result
	Bytes []byte
}

// RenderHTML renders the scenario and wraps its SVG in the player page of
// go-widgets/svg. The page chrome is in the language the capture was recorded
// in (read from the view-model), so diagnose is English and diagnose-fr French.
func RenderHTML(name string, o Options) (*HTML, error) {
	r, err := Render(name, o)
	if err != nil {
		return nil, err
	}
	lang := "en"
	if n := len(r.LangSel); n > 0 && r.LangSel[n-1] == langFR {
		lang = "fr"
	}
	sc, _ := Lookup(name) // Render found it
	page, err := capture.HTML(r.Result, sc.Title, lang)
	if err != nil {
		return nil, err
	}
	return &HTML{Result: r, Bytes: page}, nil
}

// WriteHTML renders the scenario to out, refusing a path inside a git work tree.
func WriteHTML(name, out string, o Options) (*HTML, error) {
	if err := capture.RefuseGitTree(out); err != nil {
		return nil, err
	}
	h, err := RenderHTML(name, o)
	if err != nil {
		return nil, err
	}
	if err := capture.WriteFile(out, h.Bytes); err != nil {
		return nil, err
	}
	return h, nil
}
