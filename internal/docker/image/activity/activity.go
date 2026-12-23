package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

// state is an ng.AgentState, and ng.ParseActivity takes no others.
type state string

const (
	stateWorking state = "working"
	stateBlocked state = "blocked"
	stateWaiting state = "waiting"
	stateDone    state = "done"
)

// blocker is an ng.BlockedOn.
type blocker string

const (
	onQuestion blocker = "question"
	onError    blocker = "error"
)

// activity is an ng.Activity, which this program cannot import.
type activity struct {
	State     state   `json:"state"`
	BlockedOn blocker `json:"blocked_on,omitempty"`
	Message   string  `json:"message,omitempty"`
}

// after is what the agent is doing once its harness sent r.
func (a activity) after(r report) activity {
	switch r.state {
	case reportWorking:
		return activity{State: stateWorking}
	case reportBlocked:
		return activity{State: stateBlocked, BlockedOn: onQuestion, Message: r.message}
	case reportError:
		return activity{State: stateBlocked, BlockedOn: onError, Message: r.message}
	case reportDone:
		return activity{State: stateDone}
	case reportIdle:
		return a.idle()
	case reportClear:
		// A harness clears its status as it quits, and work it finished stays done.
		if a.State != stateDone {
			return activity{}
		}
	}
	return a
}

// idle is done after work, since not every harness says done.
// After an error it is waiting: someone saw to the error, as by clearing the conversation.
func (a activity) idle() activity {
	if a.State == stateWorking || a.State == stateDone || a.BlockedOn == onQuestion {
		return activity{State: stateDone}
	}
	return activity{State: stateWaiting}
}

// mostSaved is more than any activity takes, however JSON escapes its message.
const mostSaved = 16 << 10

// file holds the agent's activity, and outlives a stop.
type file string

// last is what the file says of a harness that starts now: only work that was done stays done.
func (f file) last() activity {
	var last activity
	data, err := f.read()
	if err != nil || json.Unmarshal(data, &last) != nil || last.State != stateDone {
		return activity{}
	}
	return activity{State: stateDone}
}

// read takes only a regular file, and only the start of it: the agent can write here, and a pipe or a huge file would keep its container from starting.
func (f file) read() ([]byte, error) {
	opened, err := os.OpenFile(string(f), os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, fmt.Errorf("read the status: %w", err)
	}
	defer func() { _ = opened.Close() }() //nolint:errcheck // it was only read
	info, err := opened.Stat()
	if err != nil {
		return nil, fmt.Errorf("read the status: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("read the status: it is no regular file")
	}
	data, err := io.ReadAll(io.LimitReader(opened, mostSaved))
	if err != nil {
		return nil, fmt.Errorf("read the status: %w", err)
	}
	return data, nil
}

// forget drops what no longer holds once the harness has ended.
func (f file) forget() error {
	return f.save(f.last())
}

// save replaces the file whole, so ng never reads half of one, and removes it when there is nothing to say.
// When it cannot, as on a full disk, it removes the file too, so ng never shows a status that has passed.
func (f file) save(a activity) error {
	if a == (activity{}) {
		return f.remove()
	}
	if err := f.replace(a); err != nil {
		return errors.Join(err, f.remove())
	}
	return nil
}

func (f file) replace(a activity) error {
	data, err := json.Marshal(a)
	if err != nil {
		return fmt.Errorf("write the status: %w", err)
	}
	// A name of its own each time, so nothing the agent left there is opened.
	temporary, err := os.CreateTemp(filepath.Dir(string(f)), "new-")
	if err != nil {
		return fmt.Errorf("write the status: %w", err)
	}
	_, err = temporary.Write(data)
	if err = errors.Join(err, temporary.Close()); err == nil {
		err = os.Rename(temporary.Name(), string(f))
	}
	if err != nil {
		return fmt.Errorf("write the status: %w", errors.Join(err, os.Remove(temporary.Name())))
	}
	return nil
}

func (f file) remove() error {
	if err := os.Remove(string(f)); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove the status: %w", err)
	}
	return nil
}
