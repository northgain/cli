# Prints how many bytes of the newest saved conversation in the folder it leaves out, then the newest whole lines within the most bytes.
# Every program is named by its full path, because the agent can change what its PATH finds.
folder=$HOME/$1
most=$2
case $most in '' | *[!0-9]*) echo "the most bytes is not a number: $most" >&2; exit 2 ;; esac
export LC_ALL=C
newest=$(/usr/bin/ls -t "$folder" 2>/dev/null | /usr/bin/grep '\.jsonl$' | /usr/bin/head -n 1)
if [ -z "$newest" ]; then
	echo 0
	exit 0
fi
saved=$folder/$newest
size=$(/usr/bin/stat -c %s "$saved")
if [ "$size" -le "$most" ]; then
	echo 0
	exec /usr/bin/cat "$saved"
fi
/usr/bin/tail -c "$most" "$saved" | {
	# The first line is cut short, so it is left out with the rest.
	IFS= read -r cut
	echo $((size - most + ${#cut} + 1))
	exec /usr/bin/cat
}
