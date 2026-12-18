#!/bin/sh
# Runs as the agent, with no capabilities, and holds the container open for the harness ng starts in tmux session agent.
# Once that session ends the container stops, so a running container always means a running harness.
set -eu

tmux start-server
trap 'tmux kill-server; exit 0' TERM INT
# In the background, so a stop runs the trap at once rather than after the wait.
tmux wait-for harness-ended &
wait $!
