package main

import (
	"encoding/base64"
	"slices"
	"strings"
	"testing"
)

func TestScanner_FindsSignals(t *testing.T) {
	full := strings.Repeat("x", mostSignal-len(signalStart))
	tests := []struct {
		name   string
		writes []string
		want   []string
	}{
		{name: "ended by a bell", writes: []string{"a\x1b]7501;state=done\x07b"}, want: []string{"state=done"}},
		{name: "ended by escape and backslash", writes: []string{"\x1b]7501;?\x1b\\"}, want: []string{"?"}},
		{name: "split at every byte", writes: strings.Split("\x1b]7501;state=idle\x1b\\", ""), want: []string{"state=idle"}},
		{name: "two in one write", writes: []string{"\x1b]7501;a\x07\x1b]7501;b\x07"}, want: []string{"a", "b"}},
		{name: "after an escape that began nothing", writes: []string{"\x1b\x1b]7501;a\x07"}, want: []string{"a"}},
		{name: "after one that another sequence cut off", writes: []string{"\x1b]7501;lost\x1b]7501;a\x07"}, want: []string{"a"}},
		{name: "after one that was cancelled", writes: []string{"\x1b]7501;lost\x18\x07\x1b]7501;a\x07"}, want: []string{"a"}},
		{name: "another sequence is none", writes: []string{"\x1b]750;a\x07\x1b[1m"}},
		{name: "as long as a signal may be", writes: []string{signalStart + full + "\x07"}, want: []string{full}},
		{name: "after one too long to take", writes: []string{signalStart + full + "x\x07\x1b]7501;a\x07"}, want: []string{"a"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var s scanner
			var got []string
			for _, write := range tt.writes {
				got = append(got, s.scan([]byte(write))...)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("scan found %q, want %q", got, tt.want)
			}
		})
	}
}

func TestParseReport(t *testing.T) {
	message := func(text string) string { return base64.StdEncoding.EncodeToString([]byte(text)) }
	longest := strings.Repeat("x", mostMessage)
	tests := []struct {
		name string
		body string
		want report
		ok   bool
	}{
		{name: "a state alone", body: "state=working", want: report{state: "working"}, ok: true},
		{name: "a question", body: "state=blocked:app=some-harness:kind=question:msg=" + message("Tea or coffee?"), want: report{state: "blocked", message: "Tea or coffee?"}, ok: true},
		{name: "a message without its padding", body: "state=error:msg=" + strings.TrimRight(message("no"), "="), want: report{state: "error", message: "no"}, ok: true},
		{name: "a field it does not know is passed over", body: "mood=good:state=idle:Loud", want: report{state: "idle"}, ok: true},
		{name: "the longest message", body: "state=blocked:msg=" + message(longest), want: report{state: "blocked", message: longest}, ok: true},
		{name: "a message too long", body: "state=blocked:msg=" + message(longest+"x")},
		{name: "a message with a control character", body: "state=blocked:msg=" + message("a\x1b[2J")},
		{name: "a message that is not text", body: "state=blocked:msg=" + message("\xff")},
		{name: "a message that is not base64", body: "state=blocked:msg=a"},
		{name: "one task of the harness", body: "state=blocked:id=ses_1"},
		{name: "a state it does not know", body: "state=sleepy"},
		{name: "no state", body: "app=some-harness"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := parseReport(tt.body)
			if got != tt.want || ok != tt.ok {
				t.Errorf("parseReport = %+v, %t, want %+v, %t", got, ok, tt.want, tt.ok)
			}
		})
	}
}
