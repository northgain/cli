# Continuing with no saved conversation exits with an error, so only a saved one is continued.
# Claude Code keeps a folder's conversations under the folder's path with all but its letters and digits as a -.
dir=$1
shift
for saved in "$HOME/.claude/projects/$(printf %s "$dir" | tr -c A-Za-z0-9 -)"/*.jsonl; do
	if [ -e "$saved" ]; then
		exec claude --continue "$@"
	fi
done
exec claude "$@"
