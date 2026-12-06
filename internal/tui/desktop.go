package tui

import (
	"os/exec"
	"runtime"

	"github.com/atotto/clipboard"
)

// desktop is how mrboard reaches outside the terminal: the user's browser and
// the native clipboard. Every such side effect goes through it, so tests can
// swap it for a recorder and no test run opens a page or overwrites the
// clipboard of the machine running it.
var desktop desktopEffects = systemDesktop{}

type desktopEffects interface {
	OpenURL(url string) error
	WriteClipboard(text string) error
}

type systemDesktop struct{}

func (systemDesktop) OpenURL(url string) error {
	opener := "xdg-open"
	if runtime.GOOS == "darwin" {
		opener = "open"
	}
	return exec.Command(opener, url).Start()
}

func (systemDesktop) WriteClipboard(text string) error {
	return clipboard.WriteAll(text)
}
