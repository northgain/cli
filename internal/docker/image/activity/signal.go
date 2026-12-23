package main

import (
	"encoding/base64"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	signalStart = "\x1b]7501;"
	// question is what a harness sends to ask whether its terminal takes the signal, and answer is how a terminal says it does.
	question = "?"
	answer   = signalStart + question + "\x1b\\"

	mostSignal  = 4096
	mostMessage = 2048

	bell       = 0x07
	cancel     = 0x18
	substitute = 0x1a
	escape     = 0x1b
)

// reported is a state in the words of the signal, which are not the ones ng reads.
type reported string

const (
	reportIdle    reported = "idle"
	reportWorking reported = "working"
	reportBlocked reported = "blocked"
	reportDone    reported = "done"
	reportError   reported = "error"
	reportClear   reported = "clear"
)

var pair = regexp.MustCompile(`^([a-z]{1,16})=([A-Za-z0-9_.,+/=-]*)$`)

// scanner finds status signals in what a harness writes, however the writes split them.
type scanner struct {
	matched int
	body    []byte
	// inside means the signal's start has passed and its end has not.
	inside bool
	// escaped means the last byte inside may start the signal's end.
	escaped bool
}

// scan returns the body of each signal that ends in output, and drops one longer than a terminal takes.
func (s *scanner) scan(output []byte) []string {
	var found []string
	for _, b := range output {
		if !s.inside {
			s.match(b)
			continue
		}
		switch {
		case b == bell, s.escaped && b == '\\':
			if len(signalStart)+len(s.body) <= mostSignal {
				found = append(found, string(s.body))
			}
			s.leave()
		case s.escaped:
			s.leave()
			s.match(escape)
			s.match(b)
		case b == escape:
			s.escaped = true
		case b == cancel, b == substitute:
			s.leave()
		case len(s.body) < mostSignal:
			s.body = append(s.body, b)
		}
	}
	return found
}

func (s *scanner) match(b byte) {
	switch b {
	case signalStart[s.matched]:
		s.matched++
	case escape:
		s.matched = 1
	default:
		s.matched = 0
	}
	if s.matched == len(signalStart) {
		s.matched, s.inside = 0, true
	}
}

func (s *scanner) leave() {
	s.body, s.inside, s.escaped = s.body[:0], false, false
}

// report is what a harness says of the whole program.
type report struct {
	state   reported
	message string
}

// parseReport reads a signal's body, and reports false for one that is malformed or about a single task of the harness.
func parseReport(body string) (report, bool) {
	var read report
	for field := range strings.SplitSeq(body, ":") {
		if strings.HasPrefix(field, "id=") {
			return report{}, false
		}
		parts := pair.FindStringSubmatch(field)
		if parts == nil {
			continue
		}
		switch parts[1] {
		case "state":
			read.state = reported(parts[2])
		case "msg":
			message, ok := decodeMessage(parts[2])
			if !ok {
				return report{}, false
			}
			read.message = message
		}
	}
	switch read.state {
	case reportIdle, reportWorking, reportBlocked, reportDone, reportError, reportClear:
		return read, true
	}
	return report{}, false
}

func decodeMessage(encoded string) (string, bool) {
	decoded, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(encoded, "="))
	if err != nil || len(decoded) > mostMessage || !utf8.Valid(decoded) {
		return "", false
	}
	message := string(decoded)
	return message, !strings.ContainsFunc(message, unicode.IsControl)
}
