package screen

import (
	"context"
	"fmt"
	"image"
	"io"
	"os"
	"sync"
	"sync/atomic"

	tea "charm.land/bubbletea/v2"
	"charm.land/cvt"
	"github.com/creack/pty"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/ng"
)

// drawnMsg says the agent drew on its session.
type drawnMsg struct{ on *liveSession }

// endedMsg says a session is over, and why when the user did not end it.
type endedMsg struct {
	on  *liveSession
	why string
}

// liveSession is an agent's harness on a terminal ng keeps in memory. Its methods are called only by the model, and none waits on the agent.
type liveSession struct {
	agent    ng.Agent
	shown    *cvt.SafeEmulator
	terminal *os.File
	leave    context.CancelFunc
	// told is true while a drawnMsg is on its way, so a burst of output is one redraw.
	told atomic.Bool
	// open is false until the agent has drawn.
	open bool
	// scrolled means the wheel may have left the session in its history, where tmux takes keys for itself.
	scrolled bool
}

// openSession attaches to an agent in the background. It sends a drawnMsg as the agent draws, and one endedMsg.
// All it starts ends soon after leave or ctx, and is waited for by background.
func openSession(
	ctx context.Context, background *sync.WaitGroup, attach func(*os.File) agent.Attach, to ng.Agent, width, height int, send func(tea.Msg),
) (*liveSession, error) {
	outer, inner, err := pty.Open()
	if err != nil {
		return nil, fmt.Errorf("open a terminal for %s: %w", to.Target, err)
	}
	ctx, leave := context.WithCancel(ctx)
	colors := newTheme()
	s := &liveSession{agent: to, shown: cvt.NewSafeEmulator(width, height), terminal: outer, leave: leave}
	s.shown.SetBackgroundColor(colors.background)
	s.shown.SetForegroundColor(colors.text)
	s.resize(width, height)

	typed := &outbox{more: make(chan struct{}, 1)}
	drew, over := make(chan struct{}), make(chan struct{})
	var passing sync.WaitGroup
	passing.Go(func() { s.show(outer, drew, send) })
	// The emulator answers what the harness asks a terminal while it draws, and waits for someone to take the answer.
	passing.Go(func() { _, _ = io.Copy(typed, s.shown) }) //nolint:errcheck // it ends when the emulator is closed
	passing.Go(func() {
		// Docker makes the terminal pass keys on as they are. One typed before that would be echoed, and ctrl-c lost.
		select {
		case <-drew:
			typed.sendTo(outer, over)
		case <-over:
		}
	})
	background.Go(func() {
		defer leave()
		result, err := attach(inner).Run(ctx, agent.AttachInput{Target: to.Target})
		close(over)
		// With no process left on it, closing this end ends every read and write of the other.
		_, _ = inner.Close(), s.shown.Close() //nolint:errcheck // the session is over
		passing.Wait()
		_ = outer.Close() //nolint:errcheck // the session is over
		send(endedMsg{on: s, why: whyEnded(result, err)})
	})
	return s, nil
}

func whyEnded(result agent.AttachResult, err error) string {
	switch {
	case err != nil:
		return ng.Printable(err.Error())
	case len(result.Diagnostics) == 0:
		return ""
	}
	why := result.Diagnostics[0]
	if why.Fix == "" {
		return wording(why)
	}
	return why.Summary + ". Fix: " + why.Fix
}

// show puts what the agent draws on the emulator, and closes drew at the first of it.
func (s *liveSession) show(from io.Reader, drew chan<- struct{}, send func(tea.Msg)) {
	output := make([]byte, 64<<10)
	first := true
	for {
		n, err := from.Read(output)
		if n > 0 {
			_, _ = s.shown.Write(output[:n]) //nolint:errcheck // it fails only once closed
			if first {
				first = false
				close(drew)
			}
			if s.told.CompareAndSwap(false, true) {
				send(drawnMsg{on: s})
			}
		}
		if err != nil {
			return
		}
	}
}

func (s *liveSession) drawn() {
	s.told.Store(false)
	s.open = true
}

func (s *liveSession) resize(width, height int) {
	s.shown.Resize(width, height)
	size := pty.Winsize{Cols: uint16(width), Rows: uint16(height)} //nolint:gosec // a window has far fewer cells
	_ = pty.Setsize(s.terminal, &size)                             //nolint:errcheck // it fails only once the session is over
}

func (s *liveSession) key(press tea.KeyPressMsg) {
	s.backToLive()
	if press.Code == tea.KeyEnter && press.Mod == tea.ModShift {
		// The emulator sends a plain Enter for this, which submits. A harness reads Escape then Enter as a new line.
		s.shown.SendText("\x1b\r")
		return
	}
	s.shown.SendKey(cvt.KeyPressEvent(press))
}

func (s *liveSession) paste(text string) {
	s.backToLive()
	s.shown.Paste(text)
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
	return s.shown.CursorPosition(), s.open && !s.shown.CursorHidden()
}

// outbox holds what is on its way to the agent, so an agent that reads nothing never holds up the screen.
type outbox struct {
	mu      sync.Mutex
	waiting []byte
	more    chan struct{}
}

func (o *outbox) Write(p []byte) (int, error) {
	o.mu.Lock()
	o.waiting = append(o.waiting, p...)
	o.mu.Unlock()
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
