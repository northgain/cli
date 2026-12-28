package agent

import (
	"bytes"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
)

func TestScreenshot_CopiesTheClipboardsPictureAndPastesItsPathInTheAgent(t *testing.T) {
	d := &agenttest.Docker{}
	shot := Screenshot{Clipboard: &agenttest.Clipboard{Picture: []byte("png")}, Drops: d, Now: droppedAt}

	got, err := shot.Run(t.Context(), ScreenshotInput{Agent: agenttest.Scratch()})
	if err != nil {
		t.Fatal(err)
	}

	if want := (ScreenshotResult{Text: dropFolder + "/screenshot.png"}); got != want {
		t.Errorf("Run() = %+v, want %+v", got, want)
	}
	want := []ng.AgentFile{{Path: "drops/20261228-101804.000000000/screenshot.png", Content: "png"}}
	if !slices.Equal(d.Files, want) {
		t.Errorf("files = %+v, want %+v", d.Files, want)
	}
}

func TestScreenshot_FindsNothingOnAClipboardWithNoPicture(t *testing.T) {
	d := &agenttest.Docker{}
	shot := Screenshot{Clipboard: &agenttest.Clipboard{}, Drops: d, Now: droppedAt}

	got, err := shot.Run(t.Context(), ScreenshotInput{Agent: agenttest.Scratch()})

	if err != nil || got != (ScreenshotResult{}) || len(d.Calls) > 0 {
		t.Errorf("Run() = %+v, %v with calls %q, want nothing found and nothing copied", got, err, d.Calls)
	}
}

func TestScreenshot_FailsWithoutCopyingWhatItCannotCopy(t *testing.T) {
	tests := []struct {
		name      string
		clipboard agenttest.Clipboard
		docker    agenttest.Docker
	}{
		{name: "the clipboard cannot be read", clipboard: agenttest.Clipboard{PictureErr: errors.New("osascript: not allowed")}},
		{name: "docker fails", clipboard: agenttest.Clipboard{Picture: []byte("png")}, docker: agenttest.Docker{WriteErr: errors.New("no such container")}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			shot := Screenshot{Clipboard: &tt.clipboard, Drops: &tt.docker, Now: droppedAt}

			got, err := shot.Run(t.Context(), ScreenshotInput{Agent: agenttest.Scratch()})

			if err == nil || got.Text != "" || tt.docker.Files != nil {
				t.Errorf("Run() = %+v, %v, want an error and nothing copied", got, err)
			}
		})
	}
}

func TestScreenshot_RefusesAPictureOverTheLargestSize(t *testing.T) {
	d := &agenttest.Docker{}
	shot := Screenshot{Clipboard: &agenttest.Clipboard{Picture: bytes.Repeat([]byte{1}, ng.MostDropped+1)}, Drops: d, Now: droppedAt}

	got, err := shot.Run(t.Context(), ScreenshotInput{Agent: agenttest.Scratch()})

	if err != nil || got.Refused == nil || got.Text != "" || len(d.Calls) > 0 {
		t.Errorf("Run() = %+v, %v with calls %q, want it refused and nothing copied", got, err, d.Calls)
	}
}

func TestScreenshot_EachRunIsANewFolder(t *testing.T) {
	d := &agenttest.Docker{}
	now := droppedAt()
	shot := Screenshot{Clipboard: &agenttest.Clipboard{Picture: []byte("png")}, Drops: d, Now: func() time.Time { now = now.Add(time.Millisecond); return now }}

	first, err := shot.Run(t.Context(), ScreenshotInput{Agent: agenttest.Scratch()})
	if err != nil {
		t.Fatal(err)
	}
	second, err := shot.Run(t.Context(), ScreenshotInput{Agent: agenttest.Scratch()})
	if err != nil {
		t.Fatal(err)
	}

	if first.Text == second.Text || len(d.Calls) != 2 {
		t.Errorf("two runs gave %q and %q with calls %q, want two folders, as each ctrl-v is a new drop", first.Text, second.Text, d.Calls)
	}
}
