package clipboard

import (
	"errors"
	"slices"
	"testing"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/command/commandtest"
)

func TestReadPicture_ReadsThePNGOnTheClipboard(t *testing.T) {
	runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stdout: "«data PNGf89504E47ff00»\n"}, nil)}

	got, found, err := New(runner).ReadPicture(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if want := []byte{0x89, 'P', 'N', 'G', 0xff, 0}; !found || !slices.Equal(got, want) {
		t.Errorf("ReadPicture() = %x, %t, want %x", got, found, want)
	}
	call := runner.Last()
	if want := []string{"/usr/bin/osascript", "-e", "try\n\treturn the clipboard as «class PNGf»\non error number -1700\n\treturn \"\"\nend try"}; !slices.Equal(call.Command(), want) {
		t.Errorf("ran %q, want %q", call.Command(), want)
	}
	if !call.Options.KeepAll {
		t.Error("the picture was not kept whole")
	}
}

func TestReadPicture_FindsNoneOnAClipboardWithoutOne(t *testing.T) {
	runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stdout: "\n"}, nil)}

	got, found, err := New(runner).ReadPicture(t.Context())

	if err != nil || found || got != nil {
		t.Errorf("ReadPicture() = %x, %t, %v, want none", got, found, err)
	}
}

func TestReadPicture_FailsOnWhatItCannotRead(t *testing.T) {
	tests := []struct {
		name   string
		result command.Result
		err    error
	}{
		{name: "osascript fails", result: command.Result{Stderr: "execution error: Not authorized (-1743)"}, err: &command.ExitError{Name: "/usr/bin/osascript", Code: 1}},
		{name: "something other than a picture", result: command.Result{Stdout: "words\n"}},
		{name: "a picture that is not hex", result: command.Result{Stdout: "«data PNGfzz»\n"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &commandtest.Runner{Reply: commandtest.Always(tt.result, tt.err)}

			if _, _, err := New(runner).ReadPicture(t.Context()); err == nil {
				t.Error("ReadPicture() gave no error")
			}
		})
	}
}

func TestSetText_HandsTheTextToPbcopyInUTF8(t *testing.T) {
	runner := &commandtest.Runner{}

	if err := New(runner).SetText(t.Context(), "Résumé ✓"); err != nil {
		t.Fatal(err)
	}

	call := runner.Last()
	if !slices.Equal(call.Command(), []string{"/usr/bin/pbcopy"}) || call.Options.Input != "Résumé ✓" || call.Options.Env["LANG"] != "en_US.UTF-8" {
		t.Errorf("ran %q with %+v, want pbcopy given the text in UTF-8", call.Command(), call.Options)
	}
}

func TestSetText_SaysWhyPbcopyFailed(t *testing.T) {
	runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stderr: "pbcopy: no pasteboard"}, &command.ExitError{Name: "/usr/bin/pbcopy", Code: 1})}

	err := New(runner).SetText(t.Context(), "words")

	var exit *command.ExitError
	if err == nil || !errors.As(err, &exit) {
		t.Errorf("SetText() = %v, want pbcopy's failure", err)
	}
}
