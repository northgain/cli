#!/bin/sh
# Once the harness's session ends the container stops, so a running container always means a running harness.
set -eu

# The agent may write to the first folder on its PATH, so the tmux that tells the container to stop is named in full.
/usr/bin/tmux start-server
# Said only once the server is up, because ng-harness starts the harness only through it.
echo "ng-boot: the sandbox is sealed"
trap '/usr/bin/tmux kill-server; exit 0' TERM INT
# In the background, so a stop runs the trap at once rather than after the wait.
/usr/bin/tmux wait-for harness-ended &
wait $!
