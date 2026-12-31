package main

import (
	"os"
	"path/filepath"
	"testing"

	source "github.com/northgain/cli"
	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/docker"
	"github.com/northgain/cli/internal/ng"
)

// The hub's image builds from nothing but the files ng carries, so a file the embed leaves out fails here, without Docker.
func TestHubImage_BuildsNgFromTheSourceItCarries(t *testing.T) {
	dir := t.TempDir()
	for name, file := range docker.HubImage(source.Files(), "(devel)").Files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(file.Text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Offline, from the modules this checkout already has, as the image's build stage fetches only what go.sum pins.
	opts := command.Options{Env: map[string]string{
		"CGO_ENABLED": "0", "GOOS": "linux", "GOARCH": ng.BaseImageArch, "GOTOOLCHAIN": "local", "GOPROXY": "off", "GOFLAGS": "-mod=readonly",
	}}
	built := filepath.Join(t.TempDir(), "ng")
	if result, err := (command.Runner{}).RunWithOptions(t.Context(), opts, "go", "-C", dir, "build", "-trimpath", "-o", built, "./cmd/ng"); err != nil {
		t.Fatalf("build ng from the hub image's files: %v", result.Explain(err))
	}
}
