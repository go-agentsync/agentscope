package ui

import "github.com/go-widgets/mvvm"

// The caption band is a strip under the status line that says what to look at
// and what it means for a diagnosis. The live screen never sets it (the band is
// then absent and takes no room); a capture does, to teach with the very screen
// it records. Its words are catalog keys (caption.<id>.t for the title,
// caption.<id>.b for the body), so a change of language rewrites it.

// CaptionState is the band's state.
type CaptionState struct {
	// Title is the one-line heading ("" hides the band); Body is its text, one item
	// that the widget wraps to its own width.
	Title *mvvm.Observable[string]
	Body  *mvvm.ObservableList[string]
	id    string // the catalog id last shown, "" for none
}

func newCaptionState() *CaptionState {
	return &CaptionState{Title: mvvm.NewObservable(""), Body: mvvm.NewObservableList[string]()}
}

// Set shows the caption whose catalog id is id; "" hides the band.
func (c *CaptionState) Set(id string) {
	c.id = id
	if id == "" {
		c.Title.Set("")
		setList(c.Body, nil)
		return
	}
	setList(c.Body, []string{T("caption." + id + ".b")})
	c.Title.Set(T("caption." + id + ".t"))
}

// EnCaptions and FrCaptions are the caption catalogs, for a test that wants to
// see every caption drawn. Callers must not modify them.
func EnCaptions() map[string]string { return enCaps }

// FrCaptions: see EnCaptions.
func FrCaptions() map[string]string { return frCaps }

// ID is the catalog id of the caption shown, "" for none.
func (c *CaptionState) ID() string { return c.id }

// relocalize says the caption again in the language now in force.
func (c *CaptionState) relocalize() { c.Set(c.id) }
