package cli

import (
	"testing"
	"unicode/utf8"
)

func TestBannerFiles_AreRectanglesOfTheSameHeight(t *testing.T) {
	northGain, cli := lines(bannerNorthGain), lines(bannerCLI)

	if len(northGain) != len(cli) {
		t.Fatalf("banner_northgain.txt has %d lines and banner_cli.txt has %d, want the same", len(northGain), len(cli))
	}
	for name, file := range map[string][]string{"banner_northgain.txt": northGain, "banner_cli.txt": cli} {
		for i, line := range file {
			if got, want := utf8.RuneCountInString(line), utf8.RuneCountInString(file[0]); got != want {
				t.Errorf("%s line %d is %d columns wide, want %d", name, i+1, got, want)
			}
		}
	}
}
