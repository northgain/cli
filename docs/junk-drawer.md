# Junk drawer

Things we may get to, and that may never be a problem.
An entry here is not a ticket, so it carries no `v1` or `v2`.
When one turns out to bite, it becomes a ticket and leaves this file.

## Git can hang on an SSH prompt

Found 2026-12-17 by the code review of #74.
`internal/git` sets `GIT_TERMINAL_PROMPT=0`, which stops only git's own HTTPS password prompt.
Over an SSH remote, ssh asks on the terminal itself: a key passphrase when the key is not in the agent, or whether to trust a host it has never seen.
With no one to answer, git waits until it is cancelled.
The usual fix is `ssh -o BatchMode=yes` for background runs only, so a prompt becomes a failure.
It overrides the user's own `core.sshCommand` or `GIT_SSH_COMMAND`, so it needs care.
