# Prints how many bytes of the newest saved conversation it leaves out, then the newest whole records within the most bytes.
# The database is opened read-only, so reading writes nothing to it. Every program is named by its full path,
# because the agent can change what its PATH finds. With no sqlite3 in the image, sh exits 127.
database=$HOME/$1
query=$2
most=$3
case $most in '' | *[!0-9]*) echo "the most bytes is not a number: $most" >&2; exit 2 ;; esac
if [ ! -e "$database" ]; then
	echo 0
	exit 0
fi
# The query goes on standard input: sqlite3 reads an argument that starts with "-", as its comments do, as an option.
printf '%s\n' "$query" | /usr/bin/sqlite3 -readonly -batch -list -cmd ".parameter set @most $most" "file:$database?mode=ro"
