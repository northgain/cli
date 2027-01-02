package command

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestRun_ReturnsWhatTheProcessWrote(t *testing.T) {
	got, err := Runner{}.Run(t.Context(), "sh", "-c", "echo out; echo err >&2")

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if want := (Result{Stdout: "out\n", Stderr: "err\n"}); got != want {
		t.Errorf("result = %+v, want %+v", got, want)
	}
}

func TestRun_NonZeroExitIsAnExitErrorThatKeepsTheOutput(t *testing.T) {
	got, err := Runner{}.Run(t.Context(), "sh", "-c", "echo out; echo err >&2; exit 3")

	var exit *ExitError
	if !errors.As(err, &exit) {
		t.Fatalf("error = %v, want an *ExitError", err)
	}
	if exit.Code != 3 || exit.Name != "sh" {
		t.Errorf("exit = %+v, want sh with status 3", exit)
	}
	if want := (Result{Stdout: "out\n", Stderr: "err\n"}); got != want {
		t.Errorf("result = %+v, want %+v", got, want)
	}
}

func TestRun_KeepsOnlyTheFirstMebibyteOfAStream(t *testing.T) {
	got, err := Runner{}.Run(t.Context(), "sh", "-c", "yes | head -c 2000000")

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(got.Stdout) != MaxCapture {
		t.Errorf("kept %d bytes of stdout, want %d", len(got.Stdout), MaxCapture)
	}
}

func TestRunWithOptions_KeepAllKeepsEveryByteOfStdout(t *testing.T) {
	got, err := Runner{}.RunWithOptions(t.Context(), Options{KeepAll: true}, "sh", "-c", "head -c 3000000 /dev/zero")
	if err != nil {
		t.Fatalf("RunWithOptions: %v", err)
	}

	if len(got.Stdout) != 3000000 {
		t.Errorf("kept %d bytes of stdout, want 3000000", len(got.Stdout))
	}
}

func TestRun_MissingProgramIsErrNotFound(t *testing.T) {
	_, err := Runner{}.Run(t.Context(), "ng-test-no-such-program")

	if !errors.Is(err, ErrNotFound) {
		t.Errorf("error = %v, want ErrNotFound", err)
	}
}

func TestRun_ContextThatEndsStopsARunningProcess(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()

	_, err := Runner{}.Run(ctx, "sh", "-c", "exec sleep 60")

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error = %v, want context.DeadlineExceeded", err)
	}
}

func TestResult_Complaint(t *testing.T) {
	exit := &ExitError{Name: "tool", Code: 1}
	tests := []struct {
		name   string
		stderr string
		want   string
	}{
		{name: "one line of stderr", stderr: "cannot connect\n", want: "cannot connect"},
		{name: "the first of several lines", stderr: "\n  cannot connect  \nmore detail\n", want: "cannot connect"},
		{name: "the failure when stderr is empty", stderr: "", want: "tool exited with status 1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Result{Stderr: tt.stderr}.Complaint(exit)

			if got != tt.want {
				t.Errorf("complaint = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRunWithOptions_ProcessReadsTheInput(t *testing.T) {
	got, err := Runner{}.RunWithOptions(t.Context(), Options{Input: "first\nsecond\n"}, "sh", "-c", "read -r a; read -r b; echo \"$b $a\"")

	if err != nil {
		t.Fatalf("RunWithOptions: %v", err)
	}
	if got.Stdout != "second first\n" {
		t.Errorf("stdout = %q, want %q", got.Stdout, "second first\n")
	}
}

type secret string

func (s secret) Reveal() string { return string(s) }

func TestRunWithOptions_ChangesTheEnvironmentTheProcessInherits(t *testing.T) {
	t.Setenv("NG_TEST_KEPT", "kept")
	t.Setenv("NG_TEST_OVERRIDDEN", "old")
	t.Setenv("NG_TEST_REMOVED", "removed")
	opts := Options{
		Env:     map[string]string{"NG_TEST_SET": "set", "NG_TEST_OVERRIDDEN": "new"},
		Secrets: map[string]Secret{"NG_TEST_TOKEN": secret("s3cret")},
		Unset:   []string{"NG_TEST_REMOVED"},
	}

	got, err := Runner{}.RunWithOptions(t.Context(), opts, "env")

	if err != nil {
		t.Fatalf("RunWithOptions: %v", err)
	}
	var seen []string
	for line := range strings.Lines(got.Stdout) {
		if strings.HasPrefix(line, "NG_TEST_") {
			seen = append(seen, strings.TrimSpace(line))
		}
	}
	slices.Sort(seen)
	want := []string{"NG_TEST_KEPT=kept", "NG_TEST_OVERRIDDEN=new", "NG_TEST_SET=set", "NG_TEST_TOKEN=s3cret"}
	if !slices.Equal(seen, want) {
		t.Errorf("the process saw %q, want %q", seen, want)
	}
}

func TestRunWithOptions_RefusesAVariableItCannotSet(t *testing.T) {
	tests := []struct {
		name string
		opts Options
	}{
		{name: "a name with an equals sign", opts: Options{Secrets: map[string]Secret{"A=B": secret("s3cret")}}},
		{name: "an empty name", opts: Options{Unset: []string{""}}},
		{name: "a name set twice", opts: Options{
			Env:     map[string]string{"TOKEN": "plain"},
			Secrets: map[string]Secret{"TOKEN": secret("s3cret")},
		}},
		{name: "a name both unset and set", opts: Options{
			Secrets: map[string]Secret{"TOKEN": secret("s3cret")},
			Unset:   []string{"TOKEN"},
		}},
		{name: "a secret that is not there", opts: Options{Secrets: map[string]Secret{"TOKEN": nil}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Runner{}.RunWithOptions(t.Context(), tt.opts, "true")

			if err == nil {
				t.Fatal("RunWithOptions returned no error")
			}
			if strings.Contains(err.Error(), "s3cret") {
				t.Errorf("error %q shows the secret", err)
			}
		})
	}
}

func TestRunWithOptions_FailureNeverShowsASecret(t *testing.T) {
	opts := Options{Secrets: map[string]Secret{"NG_TEST_TOKEN": secret("s3cret")}}

	_, err := Runner{}.RunWithOptions(t.Context(), opts, "sh", "-c", "exit 3")

	var exit *ExitError
	if !errors.As(err, &exit) {
		t.Fatalf("error = %v, want an *ExitError", err)
	}
	if strings.Contains(err.Error(), "s3cret") {
		t.Errorf("error %q shows the secret", err)
	}
}

func TestRunWithOptions_PassesLinesOnWhileTheProcessRuns(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	var got []Line
	opts := Options{Output: func(line Line) {
		got = append(got, line)
		if len(got) == 4 {
			cancel()
		}
	}}

	result, err := Runner{}.RunWithOptions(ctx, opts, "sh", "-c", "echo one; echo two; echo oops >&2; printf 'three\\r\\n'; exec sleep 60")

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled from the process still running when the lines arrived", err)
	}
	var stdout []string
	for _, line := range got {
		if line.Stream == Stdout {
			stdout = append(stdout, line.Text)
		}
	}
	if want := []string{"one", "two", "three"}; !slices.Equal(stdout, want) {
		t.Errorf("stdout lines = %q, want %q", stdout, want)
	}
	if !slices.Contains(got, Line{Stream: Stderr, Text: "oops"}) {
		t.Errorf("lines = %+v, want the stderr line oops", got)
	}
	if result.Stdout != "one\ntwo\nthree\r\n" {
		t.Errorf("stdout = %q, want it kept as well", result.Stdout)
	}
}

func TestRunWithOptions_HoldInputKeepsStandardInputOpenUntilTheProcessEnds(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()

	_, err := Runner{}.RunWithOptions(ctx, Options{HoldInput: true}, "cat")

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("cat ended with %v, want it still reading when it was given up on", err)
	}
	if _, err := (Runner{}).RunWithOptions(t.Context(), Options{HoldInput: true}, "true"); err != nil {
		t.Errorf("true ended with %v, want no error", err)
	}
}

func TestRunWithOptions_PassesOnALastLineWithNoLineEnd(t *testing.T) {
	var got []Line
	opts := Options{Output: func(line Line) { got = append(got, line) }}

	_, err := Runner{}.RunWithOptions(t.Context(), opts, "printf", "last")

	if err != nil {
		t.Fatalf("RunWithOptions: %v", err)
	}
	if want := []Line{{Stream: Stdout, Text: "last"}}; !slices.Equal(got, want) {
		t.Errorf("lines = %+v, want %+v", got, want)
	}
}

func TestRunWithOptions_PassesOnALongLineInPieces(t *testing.T) {
	tests := []struct {
		name   string
		script string
		most   int
		want   []int
	}{
		{name: "one byte over the limit", script: "head -c 65537 /dev/zero | tr '\\0' x; echo", want: []int{maxLine, 1}},
		{name: "exactly the limit", script: "head -c 65536 /dev/zero | tr '\\0' x; echo", want: []int{maxLine}},
		{name: "a line end long after the limit", script: "head -c 100000 /dev/zero | tr '\\0' x; echo", want: []int{maxLine, 100000 - maxLine}},
		{name: "a character across the limit", script: "head -c 65535 /dev/zero | tr '\\0' x; printf '\\303\\251\\n'", want: []int{maxLine - 1, 2}},
		{name: "within a limit of the caller's", script: "head -c 100000 /dev/zero | tr '\\0' x; echo", most: 100000, want: []int{100000}},
		{name: "one byte over a limit of the caller's", script: "head -c 100001 /dev/zero | tr '\\0' x; echo", most: 100000, want: []int{100000, 1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []int
			opts := Options{MostLine: tt.most, Output: func(line Line) {
				if !utf8.ValidString(line.Text) {
					t.Errorf("line %q splits a character", line.Text)
				}
				got = append(got, len(line.Text))
			}}

			_, err := Runner{}.RunWithOptions(t.Context(), opts, "sh", "-c", tt.script)

			if err != nil {
				t.Fatalf("RunWithOptions: %v", err)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("line lengths = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestRunWithOptions_ContextThatEndsStopsAStreamingProcess(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	opts := Options{Output: func(Line) {}}

	_, err := Runner{}.RunWithOptions(ctx, opts, "sh", "-c", "while :; do echo busy; done")

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error = %v, want context.DeadlineExceeded", err)
	}
}

func TestResult_Explain(t *testing.T) {
	exit := &ExitError{Name: "tool", Code: 1}
	other := errors.New("could not start")
	tests := []struct {
		name string
		err  error
		want string
	}{
		{name: "a failed run gives the process's reason", err: exit, want: "cannot connect"},
		{name: "any other error is left as it is", err: other, want: "could not start"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Result{Stderr: "cannot connect\n"}.Explain(tt.err)

			if got.Error() != tt.want || !errors.Is(got, tt.err) {
				t.Errorf("Explain = %v, want %q wrapping %v", got, tt.want, tt.err)
			}
		})
	}
}

func TestRunWithOptions_StreamsInputAndOutputWithoutKeepingThem(t *testing.T) {
	var out bytes.Buffer
	opts := Options{Stdin: strings.NewReader("streamed\n"), Stdout: &out}

	got, err := Runner{}.RunWithOptions(t.Context(), opts, "cat")

	if err != nil {
		t.Fatalf("RunWithOptions: %v", err)
	}
	if out.String() != "streamed\n" || got.Stdout != "" {
		t.Errorf("streamed %q and kept %q, want %q streamed and nothing kept", out.String(), got.Stdout, "streamed\n")
	}
}

func TestFind(t *testing.T) {
	given, onPath := t.TempDir(), t.TempDir()
	for file, mode := range map[string]os.FileMode{
		filepath.Join(given, "both"): 0o700, filepath.Join(onPath, "both"): 0o700, filepath.Join(onPath, "one"): 0o700, filepath.Join(given, "one"): 0o600,
	} {
		if err := os.WriteFile(file, nil, mode); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", onPath)
	tests := []struct {
		name, program, want string
	}{
		{name: "the folders given come before PATH", program: "both", want: filepath.Join(given, "both")},
		{name: "a file that cannot run is passed over", program: "one", want: filepath.Join(onPath, "one")},
		{name: "nowhere", program: "none"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Find(tt.program, given)

			if got != tt.want || errors.Is(err, ErrNotFound) != (tt.want == "") {
				t.Errorf("Find() = %q, %v, want %q", got, err, tt.want)
			}
		})
	}
}
