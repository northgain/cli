# The sum is made of the lists before they are cut, so a change past a cut still shows.
work=$(/usr/bin/mktemp -d) || exit 1
trap '/usr/bin/rm -rf "$out" "$work"' EXIT
changed() { git status --porcelain=v1 -z --untracked-files=all --no-renames --ignore-submodules=none; }
# What is staged can change while a file's marks, size and time stay the same.
staged() { git diff-index --cached --raw -z HEAD 2>/dev/null || git ls-files -s -z 2>/dev/null; }
files() {
	staged >"$work/staged"
	changed || return 1
	git worktree list --porcelain | /usr/bin/sed -n 's/^worktree //p' | /usr/bin/tail -n +2 | while IFS= read -r tree; do
		if [ ! -d "$tree" ]; then
			echo "the worktree $tree is not there to read" >&2
			exit 1
		fi
		(dir=$tree && changed) >"$work/worktree" || exit 1
		(dir=$tree && staged) >>"$work/staged"
		prefix=$(printf %s "$tree/" | /usr/bin/sed 's/[&|\\]/\\&/g')
		/usr/bin/sed -z "s|^...|&$prefix|" "$work/worktree"
	done
}
# Git lists a repo inside the clone as one folder, so each file below a folder counts. A deleted file has none, which is no failure.
stats() (
	cd "$dir" && /usr/bin/cut -z -c4- "$work/files" | /usr/bin/find -files0-from - ! -type d -print0 2>/dev/null |
		/usr/bin/sort -z | /usr/bin/xargs -0 -r /usr/bin/stat --printf '%n %s %Y\0' -- 2>/dev/null
)
whole() {
	"$@" >"$work/$name"
	status=$?
	/usr/bin/cat "$work/$name"
	return $status
}
part files whole files
part stashes whole git stash list -z --no-color --no-show-signature --format='%h %s'
# A tag's commit may be the remote's own, and the stash is a part of its own.
part commits whole git log -z --no-color --no-show-signature --format='%h %s' --exclude='refs/tags/*' --exclude=refs/stash --all --not --remotes
stats >"$work/stats"
(cd "$work" && /usr/bin/sha256sum files stashes commits stats staged) >"$out/sum" || exit 1
print
