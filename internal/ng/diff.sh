# Prints an archive with a folder for each repo folder given after the most bytes each part may hold, named for its place in the list:
# default, the remote's default branch; commits, on a branch and not on it; uncommitted; untracked, names each ended by a NUL;
# <part>.cut for a part cut at the most; and <part>.failed with what git said, for a part git could not read.
# Only commands that never write the index are run, and optional locks are off, so git writes nothing in the repo.
# Every program is named by its full path,
# because the agent can change what its PATH finds.
most=$1
shift
case $most in '' | *[!0-9]*) echo "the most bytes is not a number: $most" >&2; exit 2 ;; esac
out=$(/usr/bin/mktemp -d) || exit 1
trap '/usr/bin/rm -rf "$out"' EXIT
export GIT_OPTIONAL_LOCKS=0 LC_ALL=C
git() { /usr/bin/git -c core.fsmonitor=false -C "$dir" "$@"; }
part() {
	name=$1
	shift
	{ "$@" 2>"$here/$name.err" || echo failed >"$here/$name.status"; } | /usr/bin/head -c $((most + 1)) >"$here/$name"
	if [ "$(/usr/bin/stat -c %s "$here/$name")" -gt "$most" ]; then
		# git is cut off as head stops reading, which is no failure of its own.
		/usr/bin/truncate -s "$most" "$here/$name"
		: >"$here/$name.cut"
	elif [ -e "$here/$name.status" ]; then
		/usr/bin/head -c 4096 "$here/$name.err" >"$here/$name.failed"
	fi
	/usr/bin/rm -f "$here/$name.err" "$here/$name.status"
}
i=0
for dir; do
	here=$out/$i
	/usr/bin/mkdir "$here"
	ref=$(git symbolic-ref -q refs/remotes/origin/HEAD)
	printf %s "${ref#refs/remotes/origin/}" >"$here/default"
	if [ -n "$ref" ]; then
		part commits git log -p --no-color --no-ext-diff --no-textconv --branches --not "$ref"
	else
		part commits git log -p --no-color --no-ext-diff --no-textconv --branches
	fi
	if git rev-parse -q --verify HEAD >/dev/null; then
		part uncommitted git diff-index -p --no-color --no-ext-diff --no-textconv HEAD
	else
		part uncommitted git diff-files -p --no-color --no-ext-diff --no-textconv
	fi
	part untracked git ls-files --others --exclude-standard -z
	i=$((i + 1))
done
/usr/bin/tar -C "$out" -cf - .
