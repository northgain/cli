# Prints how many bytes of the newest saved conversation it leaves out, then the newest whole records within the most bytes.
# The database is opened read-only, so reading writes nothing to it. Every program is named by its full path,
# because the agent can change what its PATH finds. With no sqlite3 in the image, sh exits 127.
query=$1
most=$2
case $most in '' | *[!0-9]*) echo "the most bytes is not a number: $most" >&2; exit 2 ;; esac
database=$HOME/.local/share/opencode/opencode.db
if [ ! -e "$database" ]; then
	echo 0
	exit 0
fi
exec /usr/bin/sqlite3 -readonly -batch -list -cmd ".parameter set @most $most" "file:$database?mode=ro" "$query"
