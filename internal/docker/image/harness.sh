#!/bin/sh
# Starts the harness in tmux session agent, only through boot's server: one this exec started would hold its capabilities and run before the firewall.
set -eu
exec /usr/bin/tmux -N new-session -d -s agent -- "$@"
