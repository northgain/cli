package screen

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/cvt"
	"github.com/creack/pty"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/ng"
)

type drawnMsg struct{ on *liveSession }

// endedMsg says a session is over, and why when the user did not end it.
type endedMsg struct {
	on  *liveSession
	why string
}

const (
	// mostRepeats is wider than any window. An agent that asks for more would hold up the screen, which waits for the emulator to draw.
	mostRepeats = 1000
	longestLink = 256
	// mostWaiting is more than anyone pastes.
	mostWaiting = 16 << 20
)

var errNeverReads = errors.New("the agent reads nothing it is sent")

// liveSession is an agent's harness on a terminal ng keeps in memory.
// Only the model calls its methods, and none waits on the agent, except show, draw and close, which its own goroutines call.
type liveSession struct {
	agent ng.Agent
	shown *cvt.SafeEmulator
	leave context.CancelFunc
	// closing keeps a resize from reaching a terminal that is being closed.
	closing  sync.Mutex
	terminal *os.File
	// told is true while a drawnMsg is on its way, so a burst of output is one redraw.
	told     atomic.Bool
	hasDrawn bool
	// scrolled means the wheel may have left the session in its history, where tmux takes keys for itself.
	scrolled bool
}

// sessions opens live sessions for one screen.
type sessions struct {
	attach func(terminal *os.File) agent.Attach
	// background is waited for by the screen, and all a session starts ends soon after its leave or its context.
	background *sync.WaitGroup
	send       func(tea.Msg)
}

// open attaches to an agent in the background. It sends a drawnMsg as the agent draws, and one endedMsg.
func (o sessions) open(ctx context.Context, to ng.Agent, colors theme, size image.Point) (*liveSession, error) {
	outer, inner, err := openTerminal()
	if err != nil {
		return nil, fmt.Errorf("open a terminal for %s: %w", to.Target, err)
	}
	ctx, leave := context.WithCancel(ctx)
	s := &liveSession{agent: to, shown: newEmulator(colors, size), terminal: outer, leave: leave}
	s.resize(size)

	typed := &outbox{more: make(chan struct{}, 1)}
	drew, over := make(chan struct{}), make(chan struct{})
	var passing sync.WaitGroup
	var drawing, answering error
	passing.Go(func() {
		if drawing = s.show(outer, drew, o.send); drawing != nil {
			leave()
		}
	})
	// The emulator answers what the harness asks a terminal while it draws, and waits for someone to take the answer.
	passing.Go(func() {
		if _, answering = io.Copy(typed, s.shown); answering != nil {
			leave()
			_, _ = io.Copy(io.Discard, s.shown) //nolint:errcheck // it ends when the emulator is closed
		}
	})
	passing.Go(func() {
		// Docker makes the terminal pass keys on as they are. One typed before that would be echoed, and ctrl-c lost.
		select {
		case <-drew:
			typed.sendTo(outer, over)
		case <-over:
		}
	})
	o.background.Go(func() {
		defer leave()
		result, err := o.attach(inner).Run(ctx, agent.AttachInput{Target: to.Target})
		close(over)
		// With no process left on it, closing this end ends every read of the other. Linux can leave a write waiting, so that is ended first.
		_ = outer.SetWriteDeadline(time.Now()) //nolint:errcheck // the session is over
		_, _ = inner.Close(), s.shown.Close()  //nolint:errcheck // the session is over
		passing.Wait()
		s.close()
		if broke := errors.Join(drawing, answering); broke != nil {
			err = fmt.Errorf("ng left %s: %w", to.Target, broke)
		}
		o.send(endedMsg{on: s, why: whyEnded(result, err)})
	})
	return s, nil
}

// openTerminal returns both ends of a new terminal. A read or write of outer that waits can be ended, which pty.Open alone does not give.
func openTerminal() (outer, inner *os.File, err error) {
	blocking, inner, err := pty.Open()
	if err != nil {
		return nil, nil, err //nolint:wrapcheck // the caller says what it was opening
	}
	defer func() { _ = blocking.Close() }() //nolint:errcheck // outer is a copy of it
	// Go waits on a file it can interrupt only when the file does not block as it is wrapped.
	syscall.ForkLock.RLock()
	fd, err := syscall.Dup(int(blocking.Fd()))
	if err == nil {
		syscall.CloseOnExec(fd)
	}
	syscall.ForkLock.RUnlock()
	if err != nil {
		return nil, nil, errors.Join(fmt.Errorf("copy its file: %w", err), inner.Close())
	}
	if err := syscall.SetNonblock(fd, true); err != nil {
		return nil, nil, errors.Join(fmt.Errorf("keep it from blocking: %w", err), syscall.Close(fd), inner.Close())
	}
	return os.NewFile(uintptr(fd), blocking.Name()), inner, nil
}

// newEmulator returns an emulator that what an agent draws can neither hold up nor fill the memory of.
func newEmulator(colors theme, size image.Point) *cvt.SafeEmulator {
	e := cvt.NewSafeEmulator(size.X, size.Y)
	e.SetBackgroundColor(colors.background)
	e.SetForegroundColor(colors.text)
	e.RegisterCsiHandler('b', repeatsTooMuch)
	e.RegisterCsiHandler('X', repeatsTooMuch)
	// The link is written out again as it is, for each cell it is on.
	e.RegisterOscHandler(8, func(link []byte) bool {
		return len(link) > longestLink || !utf8.Valid(link) || bytes.ContainsFunc(link, unicode.IsControl)
	})
	// The wheel scrolls tmux's history, so what the emulator keeps of its own is never seen.
	e.SetScrollbackSize(1)
	return e
}

func whyEnded(result agent.AttachResult, err error) string {
	switch {
	case err != nil:
		// The bar is one line, and two errors joined are two.
		return strings.ReplaceAll(ng.Printable(err.Error()), "\n", "; ")
	case len(result.Diagnostics) == 0:
		return ""
	}
	return withFix(result.Diagnostics[0])
}

// repeatsTooMuch keeps a sequence from the emulator, which takes one it is told was handled as done.
// It is generic because the type of params is in a module ng does not import.
func repeatsTooMuch[P interface {
	Param(i, otherwise int) (n int, more, found bool)
}](params P) bool {
	n, _, _ := params.Param(0, 1)
	return n > mostRepeats
}

// show returns an error only when what the agent drew broke the emulator.
func (s *liveSession) show(from io.Reader, drew chan<- struct{}, send func(tea.Msg)) error {
	// Small, since the emulator can keep a whole read as one character.
	output := make([]byte, 4<<10)
	first := true
	for {
		n, err := from.Read(output)
		if n > 0 {
			if err := s.draw(output[:n]); err != nil {
				return err
			}
			if first {
				first = false
				close(drew)
			}
			if s.told.CompareAndSwap(false, true) {
				send(drawnMsg{on: s})
			}
		}
		if err != nil {
			return nil //nolint:nilerr // the terminal was closed, so the session is over
		}
	}
}

// draw turns a panic into an error, since an agent can draw what the emulator panics on, and ng must outlive that.
func (s *liveSession) draw(output []byte) (err error) {
	defer func() {
		if broke := recover(); broke != nil {
			err = fmt.Errorf("draw what the agent sent: %v", broke)
		}
	}()
	_, _ = s.shown.Write(output) //nolint:errcheck // it fails only once closed
	return nil
}

func (s *liveSession) drawn() {
	s.told.Store(false)
	s.hasDrawn = true
}

func (s *liveSession) resize(size image.Point) {
	s.shown.Resize(size.X, size.Y)
	s.closing.Lock()
	defer s.closing.Unlock()
	cells := pty.Winsize{Cols: uint16(size.X), Rows: uint16(size.Y)} //nolint:gosec // a window has far fewer cells
	_ = pty.Setsize(s.terminal, &cells)                              //nolint:errcheck // it fails only once the session is over
}

func (s *liveSession) close() {
	s.closing.Lock()
	defer s.closing.Unlock()
	_ = s.terminal.Close() //nolint:errcheck // the session is over
}

func (s *liveSession) key(press tea.KeyPressMsg) {
	s.backToLive()
	press.Code = offKeypad(press.Code)
	if text, sends := ownBytes(press); sends {
		s.shown.SendText(text)
		return
	}
	s.shown.SendKey(cvt.KeyPressEvent(plainer(press)))
}

func (s *liveSession) paste(text string) {
	s.backToLive()
	// Always marked as one, since tmux knows the marks and hands them on only to a harness that asked for them.
	// Docker would take two ctrl-] as its keys to detach. With nothing in their place, what is around them could join into the end mark.
	s.shown.SendText("\x1b[200~" + strings.ReplaceAll(text, ng.LeaveKeySent, " ") + "\x1b[201~")
}

func (s *liveSession) wheel(turn tea.MouseWheelMsg) {
	s.scrolled = true
	s.shown.SendMouse(cvt.MouseWheel(turn))
}

func (s *liveSession) backToLive() {
	if s.scrolled {
		s.shown.SendText(ng.BackToLive)
	}
	s.scrolled = false
}

func (s *liveSession) cursor() (at image.Point, shown bool) {
	return s.shown.CursorPosition(), s.hasDrawn && !s.shown.CursorHidden()
}

// outbox holds what is on its way to the agent, so an agent that reads nothing never holds up the screen.
type outbox struct {
	mu      sync.Mutex
	waiting []byte
	more    chan struct{}
}

func (o *outbox) Write(p []byte) (int, error) {
	o.mu.Lock()
	full := len(o.waiting)+len(p) > mostWaiting
	if !full {
		o.waiting = append(o.waiting, p...)
	}
	o.mu.Unlock()
	if full {
		return 0, errNeverReads
	}
	select {
	case o.more <- struct{}{}:
	default: // One look is already due, and it will find this too.
	}
	return len(p), nil
}

func (o *outbox) sendTo(terminal io.Writer, over <-chan struct{}) {
	for {
		select {
		case <-over:
			return
		case <-o.more:
		}
		o.mu.Lock()
		next := o.waiting
		o.waiting = nil
		o.mu.Unlock()
		if _, err := terminal.Write(next); err != nil {
			return
		}
	}
}
