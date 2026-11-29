package main

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestDefaultToolsBinEndsInLocalBin(t *testing.T) {
	if got := defaultToolsBin(); filepath.Base(got) != "bin" && filepath.Base(got) != "agentscope-no-home" {
		t.Errorf("%q", got)
	}
}

func TestHomeBinIsUnderTheHomeOrAnAbsentDirectory(t *testing.T) {
	if got := homeBin(func() (string, error) { return "/h", nil }); got != filepath.Join("/h", ".local", "bin") {
		t.Errorf("%q", got)
	}
	if got := homeBin(func() (string, error) { return "", errors.New("no home") }); filepath.Base(got) != "agentscope-no-home" {
		t.Errorf("%q", got)
	}
}
