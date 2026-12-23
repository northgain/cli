package main

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

// windowSize is the rows, columns, width and height of a terminal, as the kernel lays them out.
type windowSize [4]uint16

func control[T any](file *os.File, request uintptr, value *T) error {
	if _, _, failed := syscall.Syscall(syscall.SYS_IOCTL, file.Fd(), request, uintptr(unsafe.Pointer(value))); failed != 0 {
		return failed //nolint:wrapcheck // each caller says what it was doing
	}
	return nil
}

// openTerminal opens a pseudo-terminal: outer is the helper's end, and inner the one the harness draws on.
func openTerminal() (outer, inner *os.File, err error) {
	outer, err = os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, nil, fmt.Errorf("open a terminal: %w", err)
	}
	var locked int32
	var number uint32
	if err := control(outer, syscall.TIOCSPTLCK, &locked); err != nil {
		return nil, nil, fmt.Errorf("unlock the terminal: %w", err)
	}
	if err := control(outer, syscall.TIOCGPTN, &number); err != nil {
		return nil, nil, fmt.Errorf("name the terminal: %w", err)
	}
	inner, err = os.OpenFile(fmt.Sprintf("/dev/pts/%d", number), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, nil, fmt.Errorf("open the harness's terminal: %w", err)
	}
	return outer, inner, nil
}

func copySize(from, to *os.File) error {
	var size windowSize
	if err := control(from, syscall.TIOCGWINSZ, &size); err != nil {
		return fmt.Errorf("read the window's size: %w", err)
	}
	if err := control(to, syscall.TIOCSWINSZ, &size); err != nil {
		return fmt.Errorf("set the window's size: %w", err)
	}
	return nil
}

// passThrough makes terminal hand over each byte as it comes, since the harness's own terminal already does the rest.
func passThrough(terminal *os.File) error {
	var mode syscall.Termios
	if err := control(terminal, syscall.TCGETS, &mode); err != nil {
		return fmt.Errorf("read the terminal's mode: %w", err)
	}
	mode.Iflag &^= syscall.IGNBRK | syscall.BRKINT | syscall.PARMRK | syscall.ISTRIP | syscall.INLCR | syscall.IGNCR | syscall.ICRNL | syscall.IXON
	mode.Oflag &^= syscall.OPOST
	mode.Lflag &^= syscall.ECHO | syscall.ECHONL | syscall.ICANON | syscall.ISIG | syscall.IEXTEN
	mode.Cflag = mode.Cflag&^(syscall.CSIZE|syscall.PARENB) | syscall.CS8
	mode.Cc[syscall.VMIN], mode.Cc[syscall.VTIME] = 1, 0
	if err := control(terminal, syscall.TCSETS, &mode); err != nil {
		return fmt.Errorf("set the terminal's mode: %w", err)
	}
	return nil
}
