package docker

import (
	"errors"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/command/commandtest"
)

func TestList_FailsOnALineItCannotRead(t *testing.T) {
	runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stdout: "Repository Tag\n"}, nil)}

	_, err := list[imageEntry](t.Context(), runner, "image", "ls")

	if err == nil {
		t.Fatal("list succeeded on a line that is not JSON")
	}
}

func TestList_SaysWhyDockerFailed(t *testing.T) {
	runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stderr: "Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?\n"}, &command.ExitError{Name: "docker", Code: 1})}

	_, err := list[imageEntry](t.Context(), runner, "image", "ls")

	if err == nil || !strings.Contains(err.Error(), "Cannot connect to the Docker daemon") {
		t.Errorf("list error = %v, want docker's own words", err)
	}
	var exit *command.ExitError
	if !errors.As(err, &exit) {
		t.Errorf("list error %v does not hold the *command.ExitError", err)
	}
}
