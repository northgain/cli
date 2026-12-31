# Prints an archive of what the clone in the folder given after the most bytes a part may hold has that its remote's default branch does not:
# default, the remote's default branch; commits, on a branch and not on it; uncommitted; untracked, names each ended by a NUL;
# <part>.cut for a part cut at the most; and <part>.failed with what git said, for a part git could not read.
# Only commands that never write the index are run, and optional locks are off, so git writes nothing in the repo.
# Every program is named by its full path,
# because the agent can change what its PATH finds.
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
ref=$(git symbolic-ref -q refs/remotes/origin/HEAD)
printf %s "${ref#refs/remotes/origin/}" >"$out/default"
# HEAD as well as the branches, so commits on a detached HEAD, as in a rebase, are shown.
set -- --branches
if git rev-parse -q --verify HEAD >/dev/null; then
	set -- HEAD "$@"
fi
if [ -n "$ref" ]; then
	set -- "$@" --not "$ref"
fi
part commits git log -p --no-color --no-ext-diff --no-textconv "$@"
if git rev-parse -q --verify HEAD >/dev/null; then
	part uncommitted git diff-index -p --no-color --no-ext-diff --no-textconv HEAD
else
	part uncommitted git diff-files -p --no-color --no-ext-diff --no-textconv
fi
part untracked git ls-files --others --exclude-standard -z
/usr/bin/tar -C "$out" -cf - .
