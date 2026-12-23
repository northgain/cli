#!/bin/sh
# Once the harness's session ends the container stops, so a running container always means a running harness.
set -eu

# No harness runs yet, so what the last one was doing no longer holds. The sandbox matters more than an old status.
/usr/local/lib/ng/activity --forget || true
# The agent may write to its PATH and its home, so tmux and its config are named in full.
/usr/bin/tmux -f /etc/tmux.conf start-server
# Said only once the server is up, because ng-harness starts the harness only through it.
echo "ng-boot: the sandbox is sealed"
trap '/usr/bin/tmux kill-server; exit 0' TERM INT
# In the background, so a stop runs the trap at once rather than after the wait.
/usr/bin/tmux wait-for harness-ended &
wait $!
