//go:build !linux

package main

import (
	"errors"
	"os"
)

// The program runs only in ng-base; these let its tests run on a Mac.

func openTerminal() (outer, inner *os.File, err error) { return nil, nil, errors.ErrUnsupported }

func copySize(_, _ *os.File) error { return errors.ErrUnsupported }

func passThrough(_ *os.File) error { return errors.ErrUnsupported }
