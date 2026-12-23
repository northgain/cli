#!/bin/sh
# Starts the harness in tmux session agent, through the program that saves what it is doing, and only through boot's server: one this exec started would hold its capabilities and run before the firewall.
set -eu
exec /usr/bin/tmux -N new-session -d -s agent -- /usr/local/lib/ng/activity "$@"
