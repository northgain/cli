# Continuing with no saved conversation exits with an error, so only a saved one is continued.
# An agent's home holds one project, so any saved conversation is the agent's own.
for saved in "$HOME"/.claude/projects/*/*.jsonl; do
	if [ -e "$saved" ]; then
		exec claude --continue "$@"
	fi
done
exec claude "$@"
