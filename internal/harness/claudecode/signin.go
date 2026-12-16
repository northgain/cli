package claudecode

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/northgain/cli/internal/ng"
)

const (
	// The program prints this under the URL whose page shows the code to paste.
	pasteMarker = "Paste code here"
	// The program marks a refusal with this, and waits for Enter before it starts its sign-in again.
	refusalMarker = "✘"
	retryMarker   = "Press Enter to retry"
	// No sign-in prints this much, so a program that does is stopped and not read without end.
	maxOutput = 1 << 20
)

var (
	tokenPattern = regexp.MustCompile(`sk-ant-oat[0-9]+-[A-Za-z0-9_-]+`)
	urlPattern   = regexp.MustCompile(`https://[!-~]+`)
	// A code is typed into the program as keys, so a control character in it would be a key press.
	codePattern = regexp.MustCompile(`^[!-~]+$`)
)

var errNotACode = errors.New("that is not a sign-in code: it holds a space or a character that is not plain ASCII")

// SignIn runs claude setup-token, which opens the browser itself.
// The sign-in ends when the browser hands the token back, or when the user pastes the code the fallback URL shows.
func (h Harness) SignIn(ctx context.Context, ask ng.CodeAsker) (ng.Secret, error) {
	running, stop := context.WithCancel(ctx)
	defer stop()
	tty, err := h.start(running)
	if err != nil {
		return ng.Secret{}, fmt.Errorf("sign in: %w", err)
	}

	output := make(chan []byte)
	read := make(chan struct{})
	go func() {
		defer close(read)
		defer close(output)
		buffer := make([]byte, 4096)
		for {
			n, err := tty.Read(buffer)
			if n > 0 {
				select {
				case output <- append([]byte(nil), buffer[:n]...):
				case <-running.Done():
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()

	s := &session{tty: tty, ask: ask, settle: h.settle}
	token, err := s.run(running, output)
	// Stopping the program is what ends the read, so the reader is waited for only after it.
	stop()
	<-read
	ended := tty.Wait()
	switch {
	case err != nil:
		return ng.Secret{}, fmt.Errorf("sign in: %w", err)
	case token != "":
		return ng.NewSecret(token), nil
	case s.problem != "":
		return ng.Secret{}, fmt.Errorf("sign in: %s setup-token ended without a token: %s", program, s.problem)
	case ended != nil:
		return ng.Secret{}, fmt.Errorf("sign in: %s setup-token ended without a token: %w", program, ended)
	default:
		return ng.Secret{}, fmt.Errorf("sign in: %s setup-token ended without a token", program)
	}
}

// session reads the screens of one sign-in and answers them.
type session struct {
	tty    terminal
	ask    ng.CodeAsker
	settle time.Duration
	raw    []byte
	// seen is how much of the plain text has been acted on.
	seen    int
	url     string
	problem string
	// typed is the last code sent, which is kept out of every problem shown.
	typed string
}

type answer struct {
	code ng.Secret
	err  error
}

// run returns the token, or no token and no error when the program ended without one.
func (s *session) run(ctx context.Context, output <-chan []byte) (string, error) {
	quiet := time.NewTimer(s.settle)
	defer quiet.Stop()
	var (
		answers    chan answer
		stopAsking context.CancelFunc = func() {}
	)
	// A question still open is called off and waited for, so it never outlives the sign-in.
	defer func() {
		stopAsking()
		if answers != nil {
			<-answers
		}
	}()
	startAsking := func() {
		var asking context.Context
		asking, stopAsking = context.WithCancel(ctx)
		answers = make(chan answer, 1)
		request := ng.CodeRequest{URL: s.url, Problem: s.problem}
		go func() {
			code, err := s.ask.AskCode(asking, request)
			answers <- answer{code: code, err: err}
		}()
	}

	for {
		select {
		case chunk, open := <-output:
			if !open {
				// The program can print why it gave up and end before its screen goes quiet.
				text := plain(s.raw)
				s.look(text)
				return tokenPattern.FindString(text), nil
			}
			if s.raw = append(s.raw, chunk...); len(s.raw) > maxOutput {
				return "", fmt.Errorf("%s setup-token printed more than %d bytes without a token", program, maxOutput)
			}
			quiet.Reset(s.settle)
		case <-quiet.C:
			text := plain(s.raw)
			if token := tokenPattern.FindString(text); token != "" {
				return token, nil
			}
			if answers != nil {
				continue
			}
			switch s.look(text) {
			case pressEnter:
				if _, err := s.tty.Write([]byte("\r")); err != nil {
					return "", err //nolint:wrapcheck // SignIn says what was being done
				}
			case askForCode:
				startAsking()
			}
		case got := <-answers:
			answers = nil
			stopAsking()
			if got.err != nil {
				return "", got.err
			}
			code := strings.TrimSpace(got.code.Reveal())
			if !codePattern.MatchString(code) {
				s.problem = errNotACode.Error()
				startAsking()
				continue
			}
			s.typed, s.problem = code, ""
			s.seen = len(plain(s.raw))
			if _, err := s.tty.Write([]byte(code + "\r")); err != nil {
				return "", err //nolint:wrapcheck // SignIn says what was being done
			}
		case <-ctx.Done():
			return "", ctx.Err() //nolint:wrapcheck // SignIn says what was being done
		}
	}
}

type move int

const (
	wait move = iota
	askForCode
	pressEnter
)

// look reads what the program has shown since the last move, and says the next one.
func (s *session) look(text string) move {
	fresh := text[s.seen:]
	if at := strings.LastIndex(fresh, refusalMarker); at >= 0 {
		s.seen = len(text)
		reason, _, retry := strings.Cut(fresh[at+len(refusalMarker):], retryMarker)
		s.problem = oneLine(reason)
		if s.typed != "" {
			s.problem = oneLine(strings.ReplaceAll(s.problem, s.typed, ""))
		}
		switch {
		case retry:
			return pressEnter
		// A code the program refused at once leaves it waiting at the same prompt.
		case s.typed != "":
			return askForCode
		default:
			return wait
		}
	}
	if at := strings.LastIndex(fresh, pasteMarker); at >= 0 {
		s.seen = len(text)
		if urls := urlPattern.FindAllString(fresh[:at], -1); len(urls) > 0 {
			s.url = urls[len(urls)-1]
		}
		return askForCode
	}
	return wait
}
