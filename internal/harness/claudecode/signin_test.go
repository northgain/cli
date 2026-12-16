package claudecode

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/ng"
)

// The screens below are what claude setup-token wrote on a pseudo-terminal, cut down to the parts ng reads.
const (
	welcome = "\x1b[38;2;215;119;87mWelcome\x1b[9Gto\x1b[12GClaude\x1b[19GCode\r\r\n" +
		"\x1b[2G\x1b[38;2;255;255;255m·\x1b[4G\x1b[39mOpening\x1b[12Gbrowser\x1b[20Gto\x1b[23Gsign\x1b[28Gin…\r\r\n"
	firstURL     = "https://claude.ai/oauth/authorize?IL0rJWv0m4VBMOZP0633F8wFqIGuy8yLH4T1XdOfV12s"
	secondURL    = "https://claude.ai/oauth/authorize?IMe9cqfmdnahvn2nY225ueJXuPH18emrLe8qqHdVo4Pc"
	cutShort     = "That doesn't look like the full code. Copy all of it, including the # in the middle."
	notAccepted  = "OAuth error: That code wasn't accepted. It may be incomplete, expired, already used, or from an earlier sign-in attempt. Sign in again to get a new code."
	token        = "sk-ant-oat01-AbC_dEf-123"
	endOfProgram = "\x00end"
)

func pastePrompt(url string) string {
	return "\r\x1b[1C\x1b[1ABrowser didn't open?\x1b[23GUse the URL\x1b[35Gbelow\x1b[41Gto\x1b[44Gsign\x1b[49Gin\x1b[52G\x1b[38;2;153;153;153m(c to copy)\x1b[39m\r\r\n\r\r\n" +
		"\x1b]8;id=18sddhu;" + url + "\a\x1b[38;2;153;153;153m" + url + "\x1b[39m\x1b]8;;\a\r\r\n\r\r\n" +
		"\x1b[2GPaste\x1b[8Gcode\x1b[13Ghere\x1b[18Gif\x1b[21Gprompted\r\r\n\x1b[2G\x1b[38;2;153;153;153m>\x1b[39m\r\r\n\x1b[3C\x1b[1A\x1b[?25h"
}

func refused(reason string) string {
	return "\x1b[?25l\x1b[3D\x1b[1B\x1b[2G\x1b[38;2;255;107;128m✘\x1b[4G" + strings.ReplaceAll(reason, " ", "\x1b[1C") + "\x1b[39m\r\r\n\x1b[3C\x1b[3A\x1b[?25h"
}

func rejected() string {
	return "\r\x1b[1C\x1b[1A\x1b[38;2;255;107;128m✘\x1b[4G" + notAccepted + "\x1b[39m\r\r\n\r\r\n" +
		"\x1b[2G\x1b[38;2;177;185;249mPress\x1b[8G\x1b[1mEnter\x1b[22m to\x1b[17Gretry\x1b[39m\r\r\n"
}

func signedIn() string {
	return "\x1b[2G\x1b[38;2;78;186;101m✓\x1b[39m Long-lived\x1b[14Gauthentication\x1b[29Gtoken\x1b[35Gcreated\r\r\n\r\r\n" +
		"\x1b[2GYour\x1b[7GOAuth\x1b[13Gtoken:\r\r\n\r\r\n\x1b[2G\x1b[38;2;255;193;7m" + token + "\x1b[39m\r\r\n"
}

// fakeProgram shows its first screens at once, and the screens reply gives for each line typed into it.
// It ends after a screen that is endOfProgram, or when its context ends.
type fakeProgram struct {
	ctx    context.Context
	screen chan string
	reply  func(typed string) []string
	exit   error

	mu    sync.Mutex
	typed []string
	ended bool
}

func (f *fakeProgram) show(screens ...string) {
	for _, s := range screens {
		f.screen <- s
	}
}

func (f *fakeProgram) Read(p []byte) (int, error) {
	f.mu.Lock()
	ended := f.ended
	f.mu.Unlock()
	if ended {
		return 0, io.EOF
	}
	select {
	case s := <-f.screen:
		if s == endOfProgram {
			f.mu.Lock()
			f.ended = true
			f.mu.Unlock()
			return 0, io.EOF
		}
		return copy(p, s), nil
	case <-f.ctx.Done():
		return 0, io.EOF
	}
}

func (f *fakeProgram) Write(p []byte) (int, error) {
	f.mu.Lock()
	f.typed = append(f.typed, string(p))
	f.mu.Unlock()
	if f.reply != nil {
		f.show(f.reply(string(p))...)
	}
	return len(p), nil
}

// Wait reports how the program ended, as command.Terminal does: by itself, or stopped by its context.
func (f *fakeProgram) Wait() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.ended {
		return fmt.Errorf("fake program: %w", f.ctx.Err())
	}
	return f.exit
}

func (f *fakeProgram) typedKeys() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.typed...)
}

// harness returns a Harness whose sign-in is program, started with the given first screens.
func harness(program *fakeProgram, first ...string) Harness {
	return Harness{
		settle: time.Millisecond,
		start: func(ctx context.Context) (terminal, error) {
			program.ctx = ctx
			program.screen = make(chan string, 16)
			program.show(first...)
			return program, nil
		},
	}
}

// fakeAsker answers each question with the next of its answers, and records what it was asked.
type fakeAsker struct {
	mu      sync.Mutex
	asked   []ng.CodeRequest
	answers []func(ctx context.Context) (ng.Secret, error)
}

func (f *fakeAsker) AskCode(ctx context.Context, req ng.CodeRequest) (ng.Secret, error) {
	f.mu.Lock()
	f.asked = append(f.asked, req)
	if len(f.answers) == 0 {
		f.mu.Unlock()
		<-ctx.Done()
		return ng.Secret{}, fmt.Errorf("fake asker: %w", ctx.Err())
	}
	next := f.answers[0]
	f.answers = f.answers[1:]
	f.mu.Unlock()
	return next(ctx)
}

func (f *fakeAsker) requests() []ng.CodeRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]ng.CodeRequest(nil), f.asked...)
}

func code(value string) func(context.Context) (ng.Secret, error) {
	return func(context.Context) (ng.Secret, error) { return ng.NewSecret(value), nil }
}

func signIn(t *testing.T, h Harness, ask ng.CodeAsker) (ng.Secret, error) {
	t.Helper()
	type result struct {
		secret ng.Secret
		err    error
	}
	done := make(chan result, 1)
	go func() {
		secret, err := h.SignIn(t.Context(), ask)
		done <- result{secret: secret, err: err}
	}()
	select {
	case got := <-done:
		return got.secret, got.err
	case <-time.After(10 * time.Second):
		t.Fatal("SignIn has not returned after 10 seconds")
		panic("unreachable")
	}
}

func assertRequests(t *testing.T, got []ng.CodeRequest, want ...ng.CodeRequest) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("asked %d times %+v, want %d times %+v", len(got), got, len(want), want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("question %d = %+v, want %+v", i+1, got[i], want[i])
		}
	}
}

func TestSignIn_PastedCodeIsTypedAndTheTokenReturned(t *testing.T) {
	program := &fakeProgram{reply: func(string) []string { return []string{signedIn(), endOfProgram} }}
	ask := &fakeAsker{answers: []func(context.Context) (ng.Secret, error){code("  abc#def \n")}}

	got, err := signIn(t, harness(program, welcome, pastePrompt(firstURL)), ask)

	if err != nil {
		t.Fatalf("SignIn: %v", err)
	}
	if got.Reveal() != token {
		t.Errorf("token = %q, want %q", got.Reveal(), token)
	}
	assertRequests(t, ask.requests(), ng.CodeRequest{URL: firstURL})
	if typed := program.typedKeys(); len(typed) != 1 || typed[0] != "abc#def\r" {
		t.Errorf("typed %q, want the code and Enter", typed)
	}
}

func TestSignIn_SignInInTheBrowserCallsOffTheQuestion(t *testing.T) {
	program := &fakeProgram{}
	var calledOff error
	ask := &fakeAsker{answers: []func(context.Context) (ng.Secret, error){func(ctx context.Context) (ng.Secret, error) {
		program.show(signedIn(), endOfProgram)
		<-ctx.Done()
		calledOff = ctx.Err()
		return ng.Secret{}, ctx.Err()
	}}}

	got, err := signIn(t, harness(program, welcome, pastePrompt(firstURL)), ask)

	if err != nil {
		t.Fatalf("SignIn: %v", err)
	}
	if got.Reveal() != token {
		t.Errorf("token = %q, want %q", got.Reveal(), token)
	}
	if !errors.Is(calledOff, context.Canceled) {
		t.Errorf("the question ended with %v, want it called off", calledOff)
	}
	if typed := program.typedKeys(); len(typed) != 0 {
		t.Errorf("typed %q, want nothing", typed)
	}
}

func TestSignIn_TokenBeforeThePromptNeedsNoQuestion(t *testing.T) {
	program := &fakeProgram{}
	ask := &fakeAsker{}

	got, err := signIn(t, harness(program, welcome, signedIn(), endOfProgram), ask)

	if err != nil {
		t.Fatalf("SignIn: %v", err)
	}
	if got.Reveal() != token {
		t.Errorf("token = %q, want %q", got.Reveal(), token)
	}
	assertRequests(t, ask.requests())
}

func TestSignIn_CodeRefusedAtOnceIsAskedForAgainWithTheReason(t *testing.T) {
	program := &fakeProgram{reply: func(typed string) []string {
		if typed == "short\r" {
			return []string{refused(cutShort)}
		}
		return []string{signedIn(), endOfProgram}
	}}
	ask := &fakeAsker{answers: []func(context.Context) (ng.Secret, error){code("short"), code("abc#def")}}

	got, err := signIn(t, harness(program, welcome, pastePrompt(firstURL)), ask)

	if err != nil {
		t.Fatalf("SignIn: %v", err)
	}
	if got.Reveal() != token {
		t.Errorf("token = %q, want %q", got.Reveal(), token)
	}
	assertRequests(t, ask.requests(), ng.CodeRequest{URL: firstURL}, ng.CodeRequest{URL: firstURL, Problem: cutShort})
}

func TestSignIn_CodeRejectedLaterRestartsTheSignInAndAsksAgain(t *testing.T) {
	program := &fakeProgram{reply: func(typed string) []string {
		switch typed {
		case "old#code\r":
			return []string{rejected()}
		case "\r":
			return []string{welcome, pastePrompt(secondURL)}
		default:
			return []string{signedIn(), endOfProgram}
		}
	}}
	ask := &fakeAsker{answers: []func(context.Context) (ng.Secret, error){code("old#code"), code("new#code")}}

	got, err := signIn(t, harness(program, welcome, pastePrompt(firstURL)), ask)

	if err != nil {
		t.Fatalf("SignIn: %v", err)
	}
	if got.Reveal() != token {
		t.Errorf("token = %q, want %q", got.Reveal(), token)
	}
	assertRequests(t, ask.requests(), ng.CodeRequest{URL: firstURL}, ng.CodeRequest{URL: secondURL, Problem: notAccepted})
	if typed := program.typedKeys(); strings.Join(typed, "|") != "old#code\r|\r|new#code\r" {
		t.Errorf("typed %q, want the first code, Enter, then the second code", typed)
	}
}

func TestSignIn_ReasonNeverRepeatsTheCode(t *testing.T) {
	program := &fakeProgram{reply: func(typed string) []string {
		if typed == "abc#def\r" {
			return []string{refused("abc#def is not a code")}
		}
		return []string{signedIn(), endOfProgram}
	}}
	ask := &fakeAsker{answers: []func(context.Context) (ng.Secret, error){code("abc#def"), code("ok#code")}}

	if _, err := signIn(t, harness(program, welcome, pastePrompt(firstURL)), ask); err != nil {
		t.Fatalf("SignIn: %v", err)
	}

	asked := ask.requests()
	if len(asked) != 2 || asked[1].Problem != "is not a code" {
		t.Errorf("asked %+v, want a second question whose reason leaves out the code", asked)
	}
}

func TestSignIn_CodeThatWouldBeKeyPressesIsNeverTyped(t *testing.T) {
	program := &fakeProgram{reply: func(string) []string { return []string{signedIn(), endOfProgram} }}
	ask := &fakeAsker{answers: []func(context.Context) (ng.Secret, error){code("abc\x1b[Adef"), code("abc#def")}}

	if _, err := signIn(t, harness(program, welcome, pastePrompt(firstURL)), ask); err != nil {
		t.Fatalf("SignIn: %v", err)
	}

	assertRequests(t, ask.requests(), ng.CodeRequest{URL: firstURL}, ng.CodeRequest{URL: firstURL, Problem: errNotACode.Error()})
	if typed := program.typedKeys(); len(typed) != 1 || typed[0] != "abc#def\r" {
		t.Errorf("typed %q, want only the second code", typed)
	}
}

func TestSignIn_UserWhoGivesUpStopsTheProgram(t *testing.T) {
	program := &fakeProgram{}
	ask := &fakeAsker{answers: []func(context.Context) (ng.Secret, error){func(context.Context) (ng.Secret, error) {
		return ng.Secret{}, context.Canceled
	}}}

	_, err := signIn(t, harness(program, welcome, pastePrompt(firstURL)), ask)

	if !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want context.Canceled", err)
	}
	if program.ctx.Err() == nil {
		t.Error("the program was left running")
	}
}

func TestSignIn_ProgramThatEndsWithoutATokenSaysWhy(t *testing.T) {
	tests := []struct {
		name    string
		screens []string
		exit    error
		want    string
	}{
		{
			name:    "its own reason",
			screens: []string{welcome, refused("Claude subscription required."), endOfProgram},
			exit:    &command.ExitError{Name: "claude", Code: 1},
			want:    "sign in: claude setup-token ended without a token: Claude subscription required.",
		},
		{
			name:    "its exit status when it gave no reason",
			screens: []string{welcome, endOfProgram},
			exit:    &command.ExitError{Name: "claude", Code: 1},
			want:    "sign in: claude setup-token ended without a token: claude exited with status 1",
		},
		{
			name:    "no more when it ended well",
			screens: []string{welcome, endOfProgram},
			want:    "sign in: claude setup-token ended without a token",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			program := &fakeProgram{exit: tt.exit}

			_, err := signIn(t, harness(program, tt.screens...), &fakeAsker{})

			if err == nil || err.Error() != tt.want {
				t.Errorf("error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestSignIn_ProgramThatCannotStartIsAnError(t *testing.T) {
	h := Harness{settle: time.Millisecond, start: func(context.Context) (terminal, error) {
		return nil, command.ErrNotFound
	}}

	_, err := h.SignIn(t.Context(), &fakeAsker{})

	if !errors.Is(err, command.ErrNotFound) {
		t.Errorf("error = %v, want command.ErrNotFound", err)
	}
}

func TestSignIn_PastedTokenShownByTheProgramIsNotTakenForTheToken(t *testing.T) {
	const pasted = "sk-ant-oat01-OldToken"
	program := &fakeProgram{reply: func(typed string) []string {
		if typed == pasted+"\r" {
			// The program draws what is typed at its prompt before it answers.
			return []string{"\x1b[3C" + pasted, refused(cutShort)}
		}
		return []string{signedIn(), endOfProgram}
	}}
	ask := &fakeAsker{answers: []func(context.Context) (ng.Secret, error){code(pasted), code("abc#def")}}

	got, err := signIn(t, harness(program, welcome, pastePrompt(firstURL)), ask)

	if err != nil {
		t.Fatalf("SignIn: %v", err)
	}
	if got.Reveal() != token {
		t.Errorf("token = %q, want %q, the one the program handed back", got.Reveal(), token)
	}
}

func TestSignIn_BrowserSignInThatFailsAtThePromptIsShownAndAskedAgain(t *testing.T) {
	program := &fakeProgram{reply: func(typed string) []string {
		if typed == "\r" {
			return []string{welcome, pastePrompt(secondURL)}
		}
		return []string{signedIn(), endOfProgram}
	}}
	var calledOff error
	ask := &fakeAsker{answers: []func(context.Context) (ng.Secret, error){
		func(ctx context.Context) (ng.Secret, error) {
			program.show(rejected())
			<-ctx.Done()
			calledOff = ctx.Err()
			return ng.Secret{}, fmt.Errorf("fake asker: %w", ctx.Err())
		},
		code("abc#def"),
	}}

	got, err := signIn(t, harness(program, welcome, pastePrompt(firstURL)), ask)

	if err != nil {
		t.Fatalf("SignIn: %v", err)
	}
	if got.Reveal() != token {
		t.Errorf("token = %q, want %q", got.Reveal(), token)
	}
	if !errors.Is(calledOff, context.Canceled) {
		t.Errorf("the first question ended with %v, want it called off", calledOff)
	}
	assertRequests(t, ask.requests(), ng.CodeRequest{URL: firstURL}, ng.CodeRequest{URL: secondURL, Problem: notAccepted})
	if typed := program.typedKeys(); strings.Join(typed, "|") != "\r|abc#def\r" {
		t.Errorf("typed %q, want Enter to retry, then the code", typed)
	}
}

func TestSignIn_RefusalDrawnWithANewPromptTakesItsURL(t *testing.T) {
	program := &fakeProgram{reply: func(typed string) []string {
		if typed == "short\r" {
			return []string{refused(cutShort) + "\r\r\n\r\r\n" + pastePrompt(secondURL)}
		}
		return []string{signedIn(), endOfProgram}
	}}
	ask := &fakeAsker{answers: []func(context.Context) (ng.Secret, error){code("short"), code("abc#def")}}

	if _, err := signIn(t, harness(program, welcome, pastePrompt(firstURL)), ask); err != nil {
		t.Fatalf("SignIn: %v", err)
	}

	assertRequests(t, ask.requests(), ng.CodeRequest{URL: firstURL}, ng.CodeRequest{URL: secondURL, Problem: cutShort})
}

func TestSignIn_TokenEndsWhereTheProgramMovesToTheNextRow(t *testing.T) {
	program := &fakeProgram{}
	screen := "\x1b[2G" + token + "\x1b[1B\x1b[2GStore\x1b[8Gthis"

	got, err := signIn(t, harness(program, welcome, screen, endOfProgram), &fakeAsker{})

	if err != nil {
		t.Fatalf("SignIn: %v", err)
	}
	if got.Reveal() != token {
		t.Errorf("token = %q, want %q", got.Reveal(), token)
	}
}
