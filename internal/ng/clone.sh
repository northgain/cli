# Every read of a clone starts with this. A read must change nothing, so it runs only commands that never write the index, with optional locks off.
# Every program is named by its full path, because the agent can change what its PATH finds.
most=$1
dir=$2
case $most in '' | *[!0-9]*) echo "the most bytes is not a number: $most" >&2; exit 2 ;; esac
out=$(/usr/bin/mktemp -d) || exit 1
trap '/usr/bin/rm -rf "$out"' EXIT
export GIT_OPTIONAL_LOCKS=0 LC_ALL=C
git() { /usr/bin/git -c core.fsmonitor=false -C "$dir" "$@"; }
part() {
	name=$1
	shift
	{ "$@" 2>"$out/$name.err" || echo failed >"$out/$name.status"; } | /usr/bin/head -c $((most + 1)) >"$out/$name"
	if [ "$(/usr/bin/stat -c %s "$out/$name")" -gt "$most" ]; then
		# git is cut off as head stops reading, which is no failure of its own.
		/usr/bin/truncate -s "$most" "$out/$name"
		: >"$out/$name.cut"
	elif [ -e "$out/$name.status" ]; then
		/usr/bin/head -c 4096 "$out/$name.err" >"$out/$name.failed"
	fi
	/usr/bin/rm -f "$out/$name.err" "$out/$name.status"
}
print() { /usr/bin/tar -C "$out" -cf - .; }
