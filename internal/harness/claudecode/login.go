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
	// The program marks a refusal with this, and waits for Enter before it starts its login again.
	refusalMarker = "✘"
	retryMarker   = "Press Enter to retry"
	// No login prints this much, so a program that does is stopped and not read without end.
	maxOutput = 1 << 20
)

var (
	urlPattern = regexp.MustCompile(`https://[!-~]+`)
	// A code is typed into the program as keys, so a control character in it would be a key press.
	codePattern = regexp.MustCompile(`^[!-~]+$`)
)

var errNotACode = errors.New("that is not a login code: it holds a space or a character that is not plain ASCII")

// Login runs claude setup-token, which opens the browser itself.
// The login ends when the browser hands the token back, or when the user pastes the code the fallback URL shows.
func (h Harness) Login(ctx context.Context, provider string, ask ng.CodeAsker) (ng.Secret, error) {
	if err := checkProvider(provider); err != nil {
		return ng.Secret{}, fmt.Errorf("log in: %w", err)
	}
	running, stop := context.WithCancel(ctx)
	defer stop()
	tty, err := h.start(running)
	if err != nil {
		return ng.Secret{}, fmt.Errorf("log in: %w", err)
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
		return ng.Secret{}, fmt.Errorf("log in: %w", err)
	case token != "":
		return ng.NewSecret(token), nil
	case s.problem != "":
		return ng.Secret{}, fmt.Errorf("log in: %s setup-token ended without a token: %s", program, s.problem)
	case ended != nil:
		return ng.Secret{}, fmt.Errorf("log in: %s setup-token ended without a token: %w", program, ended)
	default:
		return ng.Secret{}, fmt.Errorf("log in: %s setup-token ended without a token", program)
	}
}

type session struct {
	tty     terminal
	ask     ng.CodeAsker
	settle  time.Duration
	raw     []byte
	seen    int
	url     string
	problem string
	// typed is every code sent, which is kept out of every problem shown and never taken for the token.
	typed []string
	// answers is open while a question is being asked.
	answers    chan answer
	stopAsking context.CancelFunc
}

type answer struct {
	code ng.Secret
	err  error
}

// run returns the token, or no token and no error when the program ended without one.
func (s *session) run(ctx context.Context, output <-chan []byte) (string, error) {
	quiet := time.NewTimer(s.settle)
	defer quiet.Stop()
	defer s.callOff()
	for {
		select {
		case chunk, open := <-output:
			if !open {
				// The program can print why it gave up and end before its screen goes quiet.
				text := plain(s.raw)
				s.look(text)
				return s.token(text), nil
			}
			if s.raw = append(s.raw, chunk...); len(s.raw) > maxOutput {
				return "", fmt.Errorf("%s setup-token printed more than %d bytes without a token", program, maxOutput)
			}
			quiet.Reset(s.settle)
		case <-quiet.C:
			text := plain(s.raw)
			if token := s.token(text); token != "" {
				return token, nil
			}
			next := s.look(text)
			// The browser login can fail, or start again, while the person is at the prompt, which is then out of date.
			if s.answers != nil {
				if next == wait {
					continue
				}
				s.callOff()
			}
			switch next {
			case pressEnter:
				if _, err := s.tty.Write([]byte("\r")); err != nil {
					return "", err //nolint:wrapcheck // Login says what was being done
				}
			case askForCode:
				s.startAsking(ctx)
			}
		case got := <-s.answers:
			s.answers = nil
			s.stopAsking()
			if got.err != nil {
				return "", got.err
			}
			code := strings.TrimSpace(got.code.Reveal())
			if !codePattern.MatchString(code) {
				s.problem = errNotACode.Error()
				s.startAsking(ctx)
				continue
			}
			s.typed, s.problem = append(s.typed, code), ""
			s.seen = len(plain(s.raw))
			if _, err := s.tty.Write([]byte(code + "\r")); err != nil {
				return "", err //nolint:wrapcheck // Login says what was being done
			}
		case <-ctx.Done():
			return "", ctx.Err() //nolint:wrapcheck // Login says what was being done
		}
	}
}

func (s *session) startAsking(ctx context.Context) {
	var asking context.Context
	asking, s.stopAsking = context.WithCancel(ctx)
	answers := make(chan answer, 1)
	s.answers = answers
	request := ng.CodeRequest{URL: s.url, Problem: s.problem}
	go func() {
		code, err := s.ask.AskCode(asking, request)
		answers <- answer{code: code, err: err}
	}()
}

// callOff ends a question still open and waits for it, so it never outlives the login.
func (s *session) callOff() {
	if s.answers != nil {
		s.stopAsking()
		<-s.answers
		s.answers = nil
	}
}

// token finds the token in text. The program draws what is typed, so a pasted token-shaped code is not taken for one.
func (s *session) token(text string) string {
	return tokenPattern.FindString(s.withoutTyped(text))
}

func (s *session) withoutTyped(text string) string {
	for _, code := range s.typed {
		text = strings.ReplaceAll(text, code, "")
	}
	return text
}

type move int

const (
	wait move = iota
	askForCode
	pressEnter
)

func (s *session) look(text string) move {
	fresh := text[s.seen:]
	if at := strings.LastIndex(fresh, refusalMarker); at >= 0 {
		s.seen = len(text)
		reason, _, retry := strings.Cut(fresh[at+len(refusalMarker):], retryMarker)
		// A new prompt drawn in the same screen as the refusal can come with a new URL.
		if prompt := strings.Index(reason, pasteMarker); prompt >= 0 {
			if urls := urlPattern.FindAllString(reason[:prompt], -1); len(urls) > 0 {
				s.url = urls[len(urls)-1]
			}
			reason, _, _ = strings.Cut(reason, "\n\n")
		}
		s.problem = oneLine(s.withoutTyped(reason))
		switch {
		case retry:
			return pressEnter
		// A code the program refused at once leaves it waiting at the same prompt.
		case len(s.typed) > 0:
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
