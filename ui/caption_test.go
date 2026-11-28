package ui

import (
	"strings"
	"testing"
)

func TestCaptionCatalogsHaveEveryKeyInBothLanguages(t *testing.T) {
	if len(enCaps) == 0 || len(enCaps) != len(frCaps) {
		t.Fatalf("en %d keys, fr %d", len(enCaps), len(frCaps))
	}
	for k, v := range enCaps {
		if frCaps[k] == "" || v == "" {
			t.Errorf("%s: missing in a language", k)
		}
		if strings.Contains(v, "%") || strings.Contains(frCaps[k], "%") {
			t.Errorf("%s: a %%-verb in a caption", k)
		}
		if strings.HasSuffix(k, ".t") && enCaps[strings.TrimSuffix(k, ".t")+".b"] == "" {
			t.Errorf("%s has no body", k)
		}
	}
	if len(EnCaptions()) != len(FrCaptions()) {
		t.Error("accessors disagree")
	}
}

func TestCaptionSetShowsTitleAndBodyAndHidesOnEmpty(t *testing.T) {
	vm := NewViewModel()
	if vm.Caption.Title.Get() != "" || vm.Caption.ID() != "" {
		t.Fatal("a fresh view-model has no caption")
	}
	vm.Caption.Set("dial")
	if vm.Caption.Title.Get() != enCaps["caption.dial.t"] || vm.Caption.Body.Len() != 1 || vm.Caption.ID() != "dial" {
		t.Fatalf("caption: %q %d", vm.Caption.Title.Get(), vm.Caption.Body.Len())
	}
	vm.Prefs.LangSel.Set(2) // French
	if vm.Caption.Title.Get() != frCaps["caption.dial.t"] {
		t.Errorf("not relocalized: %q", vm.Caption.Title.Get())
	}
	vm.Caption.Set("")
	if vm.Caption.Title.Get() != "" || vm.Caption.Body.Len() != 0 {
		t.Error("an empty id must hide the band")
	}
}

func TestCaptionBandTakesRoomOnlyWhenSet(t *testing.T) {
	s := newScene(t)
	vm := s.VM()
	off := string(pixels(s))
	vm.Caption.Set("live")
	on := string(pixels(s))
	vm.Caption.Set("")
	if off == on || string(pixels(s)) != off {
		t.Error("the caption band must appear with a caption and vanish without it")
	}
}
