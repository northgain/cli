package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"unicode/utf8"
)

var errMultiLine = errors.New("the paste held more than one line")

const (
	pasteMarkersOn  = "\x1b[?2004h"
	pasteMarkersOff = "\x1b[?2004l"
	keyEscape       = 0x1b
	keyCtrlC        = 0x03
	keyCtrlD        = 0x04
	keyCtrlH        = 0x08
	keyDelete       = 0x7f
	pasteStart      = "\x1b[200~"
	pasteEnd        = "\x1b[201~"
)

// readSecret reads one line from the terminal in without showing it.
// The terminal marks a paste while it reads, so a paste of several lines is refused whole and none of it is left for the shell.
func readSecret(ctx context.Context, in *os.File, out io.Writer, label string) (string, error) {
	var line string
	asked := false
	err := withRawTerminal(in, func() error {
		asked = true
		if _, err := io.WriteString(out, label+pasteMarkersOn); err != nil {
			return err //nolint:wrapcheck // askSecret says what was being asked
		}
		var err error
		line, err = readKeys(ctx, in)
		if _, offErr := io.WriteString(out, pasteMarkersOff); offErr != nil && err == nil {
			err = offErr
		}
		return err
	})
	if asked {
		_, _ = io.WriteString(out, "\n") //nolint:errcheck // the cursor is left on the prompt's line, which the caller cannot act on
	}
	if err != nil {
		return "", err
	}
	return line, nil
}

type keyRead struct {
	data []byte
	err  error
}

// readKeys reads only when it needs more, so nothing typed after the line ends is taken from the next reader.
func readKeys(ctx context.Context, in io.Reader) (string, error) {
	want := make(chan struct{}, 1)
	got := make(chan keyRead)
	stop := make(chan struct{})
	defer close(stop)
	// A read from a terminal cannot be interrupted, so after a cancel this goroutine ends with ng.
	go func() {
		// A terminal hands over a paste in one write, so a read this size takes it whole and an unmarked paste is caught.
		buffer := make([]byte, 4096)
		for {
			select {
			case <-want:
			case <-stop:
				return
			}
			n, err := in.Read(buffer)
			select {
			case got <- keyRead{data: bytes.Clone(buffer[:n]), err: err}:
			case <-stop:
				return
			}
		}
	}()

	var line lineReader
	for {
		want <- struct{}{}
		select {
		case k := <-got:
			if done, err := line.feed(k.data); done || err != nil {
				return string(line.typed), err
			}
			if k.err != nil {
				return "", fmt.Errorf("read the terminal: %w", k.err)
			}
		case <-ctx.Done():
			return "", ctx.Err() //nolint:wrapcheck // askSecret says what was being asked
		}
	}
}

// lineReader turns the bytes a raw terminal sends into the one line a secret is.
type lineReader struct {
	typed   []byte
	pasted  []byte
	pasting bool
	pending []byte
}

// feed takes the next bytes, and reports true once the line has ended.
// Ctrl-C, and Ctrl-D on an empty line, return context.Canceled.
func (l *lineReader) feed(data []byte) (bool, error) {
	l.pending = append(l.pending, data...)
	for len(l.pending) > 0 {
		if l.pasting {
			end := bytes.Index(l.pending, []byte(pasteEnd))
			if end < 0 {
				// The end marker may be split across two reads, so its first bytes wait for the rest.
				keep := min(len(l.pending), len(pasteEnd)-1)
				l.pasted = append(l.pasted, l.pending[:len(l.pending)-keep]...)
				l.pending = l.pending[len(l.pending)-keep:]
				return false, nil
			}
			l.pasted = append(l.pasted, l.pending[:end]...)
			l.pending = l.pending[end+len(pasteEnd):]
			l.pasting = false
			if done, err := l.endPaste(); done || err != nil {
				return done, err
			}
			continue
		}
		if l.pending[0] == keyEscape {
			n, complete := escapeLength(l.pending)
			if !complete {
				return false, nil
			}
			l.pasting = bytes.HasPrefix(l.pending, []byte(pasteStart))
			l.pending = l.pending[n:]
			continue
		}
		key := l.pending[0]
		l.pending = l.pending[1:]
		switch {
		case key == '\r' || key == '\n':
			// Keys that arrive with the line end were pasted with it, by a terminal that does not mark a paste.
			if len(bytes.TrimLeft(l.pending, "\r\n")) > 0 {
				return l.refuse()
			}
			return true, nil
		case key == keyCtrlC, key == keyCtrlD && len(l.typed) == 0:
			l.typed = nil
			return false, context.Canceled
		case key == keyDelete || key == keyCtrlH:
			_, size := utf8.DecodeLastRune(l.typed)
			l.typed = l.typed[:len(l.typed)-size]
		case key >= ' ':
			l.typed = append(l.typed, key)
		}
	}
	return false, nil
}

// endPaste adds a paste of one line to the line. A paste that ends in a line end ends the line, as Enter would.
func (l *lineReader) endPaste() (bool, error) {
	one := bytes.TrimRight(l.pasted, "\r\n")
	ended := len(one) < len(l.pasted)
	l.pasted = nil
	if bytes.ContainsAny(one, "\r\n") {
		return l.refuse()
	}
	l.typed = append(l.typed, one...)
	return ended, nil
}

func (l *lineReader) refuse() (bool, error) {
	l.typed, l.pending = nil, nil
	return false, errMultiLine
}

// escapeLength returns the length of the escape sequence data starts with, and false when more bytes are needed to tell.
func escapeLength(data []byte) (int, bool) {
	if len(data) < 2 {
		return 0, false
	}
	switch data[1] {
	case 'O':
		// An arrow or function key in a terminal's application mode is one more byte.
		if len(data) < 3 {
			return 0, false
		}
		return 3, true
	case '[':
	default:
		return 1, true
	}
	for i := 2; i < len(data); i++ {
		if data[i] >= 0x40 && data[i] <= 0x7e {
			return i + 1, true
		}
	}
	return 0, false
}
