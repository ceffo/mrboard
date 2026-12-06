package tui

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
)

// recordingDesktop stands in for the real browser and clipboard in every test
// of this package. Tests run sequentially, so plain slices suffice.
type recordingDesktop struct {
	opened []string
	copied []string
}

func (d *recordingDesktop) OpenURL(url string) error {
	d.opened = append(d.opened, url)
	return nil
}

func (d *recordingDesktop) WriteClipboard(text string) error {
	d.copied = append(d.copied, text)
	return nil
}

func TestMain(m *testing.M) {
	desktop = &recordingDesktop{}
	os.Exit(m.Run())
}

// fakeDesktop resets and returns the recorder installed by TestMain.
func fakeDesktop(t *testing.T) *recordingDesktop {
	t.Helper()
	d, ok := desktop.(*recordingDesktop)
	if !assert.True(t, ok, "tests must never reach the real browser or clipboard") {
		t.FailNow()
	}
	d.opened, d.copied = nil, nil
	return d
}

func TestDesktop_IsTheRecorderInTests(t *testing.T) {
	fakeDesktop(t)
}
