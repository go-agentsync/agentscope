package main

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestDefaultDirectoriesEndWhereTheViewsLook(t *testing.T) {
	if got := defaultToolsBin(); filepath.Base(got) != "bin" && filepath.Base(got) != "agentscope-no-home" {
		t.Errorf("%q", got)
	}
	if got := defaultClonesRoot(); filepath.Base(got) != "localhost" && filepath.Base(got) != "agentscope-no-home" {
		t.Errorf("%q", got)
	}
}

func TestUnderHomeIsBelowTheHomeOrAnAbsentDirectory(t *testing.T) {
	if got := underHome(func() (string, error) { return "/h", nil }, ".local", "bin"); got != filepath.Join("/h", ".local", "bin") {
		t.Errorf("%q", got)
	}
	if got := underHome(func() (string, error) { return "", errors.New("no home") }, "x"); filepath.Base(got) != "agentscope-no-home" {
		t.Errorf("%q", got)
	}
}
