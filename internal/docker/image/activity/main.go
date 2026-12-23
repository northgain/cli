// Command activity runs a harness on a terminal of its own, passes every byte both ways, and saves the status the harness signals.
// It is compiled inside ng-base, from the standard library alone.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"
)

const (
	// activityFile is ng.ActivityFile, which this program cannot import.
	activityFile = file("/var/lib/ng-activity/activity")
	// forget is given in place of a harness to drop what the last one was doing.
	forget = "--forget"
	// lastOutput is how long a harness that quit has for its last words, since a process it left behind may hold its terminal open.
	lastOutput = 200 * time.Millisecond
	// answering is how long the answer to a harness's question may hold up its output, in case it reads no input.
	answering = 200 * time.Millisecond
	chunk     = 64 << 10
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "ng-activity: name the command to run")
		os.Exit(2)
	}
	if os.Args[1] == forget {
		if err := activityFile.forget(); err != nil {
			fmt.Fprintln(os.Stderr, "ng-activity:", err)
			os.Exit(1)
		}
		return
	}
	code, err := run(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "ng-activity:", err)
		os.Exit(1)
	}
	os.Exit(code)
}

func run(command []string) (int, error) {
	outer, inner, err := openTerminal()
	if err != nil {
		return 0, err
	}
	resized := make(chan os.Signal, 1)
	signal.Notify(resized, syscall.SIGWINCH)
	if err := copySize(os.Stdin, outer); err != nil {
		return 0, err
	}
	if err := passThrough(os.Stdin); err != nil {
		return 0, err
	}

	harness := exec.Command(command[0], command[1:]...) //nolint:noctx // the harness ends with its terminal, which tmux closes
	harness.Stdin, harness.Stdout, harness.Stderr = inner, inner, inner
	harness.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := harness.Start(); err != nil {
		return 0, fmt.Errorf("start the harness: %w", err)
	}
	if err := inner.Close(); err != nil {
		return 0, fmt.Errorf("leave the harness its terminal: %w", err)
	}
	go func() {
		for range resized {
			_ = copySize(os.Stdin, outer) //nolint:errcheck // the harness keeps the size it had
		}
	}()
	go func() {
		_, _ = io.Copy(outer, os.Stdin) //nolint:errcheck // it ends with the terminal, and so does the harness
	}()
	shown := make(chan struct{})
	go func() {
		defer close(shown)
		watch(outer, os.Stdout, activityFile)
	}()

	err = harness.Wait()
	select {
	case <-shown:
	case <-time.After(lastOutput):
	}
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		return 0, fmt.Errorf("run the harness: %w", err)
	}
	return harness.ProcessState.ExitCode(), nil
}

// watch shows what the harness writes, and saves each change of what it is doing, until its terminal closes.
func watch(terminal io.ReadWriter, screen io.Writer, saved file) {
	last := saved.last()
	asked := make(chan chan struct{}, 1)
	defer close(asked)
	go func() {
		for answered := range asked {
			_, _ = io.WriteString(terminal, answer) //nolint:errcheck // a harness told nothing sends no status, and still runs
			close(answered)
		}
	}()
	var signals scanner
	output := make([]byte, chunk)
	for {
		n, err := terminal.Read(output)
		for _, body := range signals.scan(output[:n]) {
			if body == question {
				// Answered before the rest is shown: a harness asks something every terminal answers right after,
				// and takes that answer coming first to mean this one never will.
				answered := make(chan struct{})
				select {
				case asked <- answered:
					select {
					case <-answered:
					case <-time.After(answering):
					}
				default:
				}
				continue
			}
			sent, ok := parseReport(body)
			if !ok {
				continue
			}
			if now := last.after(sent); now != last {
				last = now
				_ = saved.save(now) //nolint:errcheck // the harness matters more than its status, and the next change tries again
			}
		}
		if _, failed := screen.Write(output[:n]); failed != nil || err != nil {
			return
		}
	}
}
