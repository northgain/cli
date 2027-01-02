package screen

import (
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
	// mostRead is small, since the emulator can keep a whole read as one character.
	mostRead = 4 << 10
	// restOfCharacter is how long the end of a read waits for what may belong to its last character.
	restOfCharacter = 2 * time.Millisecond
	// mostUntold is how long output that never pauses goes without a redraw, about one frame.
	mostUntold = 8 * time.Millisecond
	// mostSending is how long what was typed has to go out once the user leaves, and lastSent how long Docker has to pass on the end of it.
	mostSending = 100 * time.Millisecond
	lastSent    = 50 * time.Millisecond
	// mostWaiting is more than anyone pastes.
	mostWaiting = 16 << 20
)

var errNeverReads = errors.New("the agent reads nothing it is sent")

// liveSession is an agent's harness on a terminal ng keeps in memory.
// Only the model calls its methods, and none waits on the agent, except show, draw and close, which its own goroutines call.
type liveSession struct {
	agent ng.Agent
	shown *cvt.SafeEmulator
	// leave ends the session once what was typed is sent, or has had its time.
	leave func()
	// closing keeps a resize from reaching a terminal that is being closed.
	closing  sync.Mutex
	terminal *os.File
	// told is true while a drawnMsg is on its way, so a burst of output is one redraw.
	told     atomic.Bool
	hasDrawn bool
	// scrolled means the wheel may have left the session in its history, where tmux takes keys for itself.
	scrolled bool
	// copying is the copy into the agent running now, and held is what the user typed since, to send after it in order.
	copying copyKind
	held    []tea.Msg
	// lostPaste means the user left before a copy ended, so what they pasted never reached the agent.
	lostPaste bool
	// lostTyping is set as the attach ends, so a screen that quit before its endedMsg can still say it.
	lostTyping atomic.Bool
}

// sessions opens live sessions for one screen.
type sessions struct {
	attach func(terminal *os.File) agent.Attach
	// background is waited for by the screen, and all a session starts ends soon after its leave or its context, once what was typed has had its time to go out.
	background *sync.WaitGroup
	send       func(tea.Msg)
}

// open attaches to an agent in the background. It sends a drawnMsg as the agent draws, and one endedMsg.
func (o sessions) open(ctx context.Context, to ng.Agent, size image.Point) (*liveSession, error) {
	outer, inner, err := openTerminal()
	if err != nil {
		return nil, fmt.Errorf("open a terminal for %s: %w", to.Target, err)
	}
	quitting := ctx.Done()
	// Not ended with ng at once, since what was typed last may still be on its way.
	ctx, end := context.WithCancel(context.WithoutCancel(ctx))
	typed := &outbox{more: make(chan struct{}, 1)}
	leaving := make(chan struct{})
	s := &liveSession{agent: to, shown: newEmulator(size), terminal: outer, leave: sync.OnceFunc(func() { close(leaving) })}
	s.resize(size)

	drew, over := make(chan struct{}), make(chan struct{})
	var passing sync.WaitGroup
	var drawing, answering error
	passing.Go(func() {
		if drawing = s.show(outer, drew, o.send); drawing != nil {
			end()
		}
	})
	// The emulator answers what the harness asks a terminal while it draws, and waits for someone to take the answer.
	passing.Go(func() {
		if _, answering = io.Copy(typed, s.shown); answering != nil {
			end()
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
	var unsent bool
	passing.Go(func() {
		select {
		case <-leaving:
		case <-quitting:
		case <-over:
			return
		}
		unsent = !typed.emptied(over)
		end()
	})
	o.background.Go(func() {
		defer end()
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
		s.lostTyping.Store(unsent)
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
func newEmulator(size image.Point) *cvt.SafeEmulator {
	e := cvt.NewSafeEmulator(size.X, size.Y)
	e.RegisterCsiHandler('b', repeatsTooMuch)
	e.RegisterCsiHandler('X', repeatsTooMuch)
	// A link would be written to the user's terminal as the agent sent it. The agent's tmux passes none on, so none is missed.
	e.RegisterOscHandler(8, func([]byte) bool { return true })
	// The screen draws no image, and the emulator would decode and keep hundreds of MB of them while it holds its lock.
	e.RegisterApcHandler(func(data []byte) bool { return len(data) > 0 && data[0] == 'G' })
	e.RegisterDcsHandler('q', handled)
	// The wheel scrolls tmux's history, so what the emulator keeps of its own is never seen.
	e.SetScrollbackSize(1)
	return e
}

func whyEnded(result agent.AttachResult, err error) string {
	switch {
	case err != nil:
		return oneLine(err.Error())
	case len(result.Diagnostics) == 0:
		return ""
	}
	return withFix(result.Diagnostics[0])
}

// handled keeps a sequence from the emulator whatever it holds.
// It is generic for the same reason as repeatsTooMuch.
func handled[P any](P, []byte) bool { return true }

// repeatsTooMuch keeps a sequence from the emulator, which takes one it is told was handled as done.
// It is generic because the type of params is in a module ng does not import.
func repeatsTooMuch[P interface {
	Param(i, otherwise int) (n int, more, found bool)
}](params P) bool {
	n, _, _ := params.Param(0, 1)
	return n > mostRepeats
}

// show returns an error only when what the agent drew broke the emulator.
func (s *liveSession) show(from *os.File, drew chan<- struct{}, send func(tea.Msg)) error {
	output := make([]byte, mostRead)
	held, first := 0, true
	// until is when what is held back is drawn as it is.
	var until time.Time
	// untold is when output was first drawn that the screen was not told of.
	var untold time.Time
	for {
		_ = from.SetReadDeadline(until) //nolint:errcheck // it fails only once closed, as the read then does
		n, err := from.Read(output[held:])
		if errors.Is(err, os.ErrDeadlineExceeded) {
			if n = readWaiting(from, output[held:]); n > 0 {
				err = nil
			}
		}
		n += held
		held = 0
		if err == nil {
			held = lastCharacter(output[:n])
		}
		drawn := n > held
		if drawn {
			if err := s.draw(output[:n-held]); err != nil {
				return err
			}
			if first {
				first = false
				close(drew)
			}
			if untold.IsZero() {
				untold = time.Now()
			}
			// Told with a character held back, the screen would show the text without its end for one frame.
			if held == 0 || time.Since(untold) >= mostUntold {
				untold = time.Time{}
				if s.told.CompareAndSwap(false, true) {
					send(drawnMsg{on: s})
				}
			}
			copy(output, output[n-held:n])
		}
		// Only now, since drawing can take longer than the wait. More of the same character does not start it again.
		switch {
		case held == 0:
			until = time.Time{}
		case drawn || until.IsZero():
			until = time.Now().Add(restOfCharacter)
		}
		if err != nil && !errors.Is(err, os.ErrDeadlineExceeded) {
			return nil //nolint:nilerr // the terminal was closed, so the session is over
		}
	}
}

// readWaiting reads what has already arrived, and never waits.
// Read gives up once its deadline is past, even when a busy Mac kept it from looking before then.
func readWaiting(from *os.File, into []byte) int {
	_ = from.SetReadDeadline(time.Time{}) //nolint:errcheck // it fails only once closed, as the read then does
	raw, err := from.SyscallConn()
	if err != nil {
		return 0
	}
	n := 0
	// It reports itself done whatever it read, so Read does not wait for more.
	_ = raw.Read(func(fd uintptr) bool { //nolint:errcheck // the next Read says why it failed
		n, _ = syscall.Read(int(fd), into) //nolint:errcheck // nothing has arrived, or the next Read says why it failed
		return true
	})
	return max(n, 0)
}

// lastCharacter is how many bytes at the end of output the next read may add to: the emulator ends a character with each write.
// It is 0 for a run too long to be held back.
func lastCharacter(output []byte) int {
	start := len(output)
	for start > 0 && output[start-1] >= utf8.RuneSelf {
		start--
	}
	held := len(output) - max(start-1, 0)
	if held > mostRead/2 {
		return 0
	}
	return held
}

// draw turns a panic into an error, since what an agent draws is not trusted, and ng must outlive what the emulator makes of it.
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
	s.shown.SendText(ng.AsPaste(strings.ReplaceAll(text, ng.LeaveKeySent, " ")))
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
	sending bool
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
		o.waiting, o.sending = nil, true
		o.mu.Unlock()
		if _, err := terminal.Write(next); err != nil {
			return
		}
		o.mu.Lock()
		o.sending = false
		o.mu.Unlock()
	}
}

// emptied waits a moment for all that was typed to be sent, and says whether it was.
func (o *outbox) emptied(over <-chan struct{}) bool {
	look := time.NewTicker(time.Millisecond)
	defer look.Stop()
	late := time.After(mostSending)
	for o.unsent() {
		select {
		case <-look.C:
		case <-late:
			return false
		case <-over:
			return false
		}
	}
	select {
	case <-time.After(lastSent):
	case <-over:
	}
	return true
}

func (o *outbox) unsent() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.sending || len(o.waiting) > 0
}

// text leaves out the blanks at the end of each line, as a terminal copies.
func (s *liveSession) text(of selection) string {
	first, last := of.ends()
	lines := make([]string, 0, last.Y-first.Y+1)
	for y := first.Y; y <= last.Y; y++ {
		var line strings.Builder
		for x := range s.shown.Width() {
			cell := s.shown.CellAt(x, y)
			// A cell of no width is the rest of a wide character.
			if !of.covers(image.Pt(x, y)) || cell == nil || cell.Width == 0 {
				continue
			}
			line.WriteString(readable(cell.Content, cell.Width))
		}
		lines = append(lines, strings.TrimRight(line.String(), " "))
	}
	return strings.Join(lines, "\n")
}
