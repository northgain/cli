# Continuing with no saved conversation exits with an error, so only a saved one is continued.
# The folder is where Claude Code keeps the conversations of the agent's folder, under the home.
folder=$HOME/$1
shift
for saved in "$folder"/*.jsonl; do
	if [ -e "$saved" ]; then
		exec claude --continue "$@"
	fi
done
exec claude "$@"
