package cli

import (
	"context"
	"errors"
	"testing"
)

func TestLineReader(t *testing.T) {
	tests := []struct {
		name     string
		reads    []string
		wantLine string
		wantDone bool
		wantErr  error
	}{
		{name: "typed and ended with Enter", reads: []string{"hunter2\r"}, wantLine: "hunter2", wantDone: true},
		{name: "a mistake rubbed out", reads: []string{"hunter3\x7f2\r"}, wantLine: "hunter2", wantDone: true},
		{name: "an arrow key is ignored", reads: []string{"hunter\x1b[D2\r"}, wantLine: "hunter2", wantDone: true},
		{name: "an arrow key in application mode is ignored", reads: []string{"hunter\x1bOD2\r"}, wantLine: "hunter2", wantDone: true},
		{name: "pasted, then Enter", reads: []string{"\x1b[200~hunter2\x1b[201~\r"}, wantLine: "hunter2", wantDone: true},
		{name: "pasted with its line end", reads: []string{"\x1b[200~hunter2\r\x1b[201~"}, wantLine: "hunter2", wantDone: true},
		{name: "a paste whose markers are split across reads", reads: []string{"\x1b[20", "0~hunter", "2\x1b[2", "01~\r"}, wantLine: "hunter2", wantDone: true},
		{name: "not ended yet", reads: []string{"hunter2"}, wantLine: "hunter2"},
		{name: "a marked paste of several lines", reads: []string{"\x1b[200~hunter\r2\r\x1b[201~"}, wantErr: errMultiLine},
		{name: "an unmarked paste of several lines", reads: []string{"hunter\r2\r"}, wantErr: errMultiLine},
		{name: "Ctrl-C", reads: []string{"hunt\x03"}, wantErr: context.Canceled},
		{name: "Ctrl-D on an empty line", reads: []string{"\x04"}, wantErr: context.Canceled},
		{name: "Ctrl-D after a key is ignored", reads: []string{"h\x04unter2\r"}, wantLine: "hunter2", wantDone: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var l lineReader
			var done bool
			var err error

			for _, read := range tt.reads {
				if done, err = l.feed([]byte(read)); done || err != nil {
					break
				}
			}

			if done != tt.wantDone || !errors.Is(err, tt.wantErr) || (err == nil && string(l.typed) != tt.wantLine) {
				t.Errorf("feed = %t, %v with line %q, want %t, %v with line %q", done, err, l.typed, tt.wantDone, tt.wantErr, tt.wantLine)
			}
			if err != nil && len(l.typed) != 0 {
				t.Errorf("line = %q after an error, want it empty", l.typed)
			}
		})
	}
}
