# Runs after clone.sh. Prints an archive of what the clone holds that nothing else does, each part a list whose entries end with a NUL:
# files, as git status marks them, in the clone and its linked worktrees; stats, the size and time of each; stashes; and commits, on no remote.
changed() { git status --porcelain=v1 -z --untracked-files=all --no-renames --ignore-submodules=none; }
files() {
	changed || return 1
	git worktree list --porcelain | /usr/bin/sed -n 's/^worktree //p' | /usr/bin/tail -n +2 | while IFS= read -r tree; do
		if [ ! -d "$tree" ]; then
			echo "the worktree $tree is not there to read" >&2
			exit 1
		fi
		(dir=$tree && changed) >"$out/worktree" || exit 1
		prefix=$(printf %s "$tree/" | /usr/bin/sed 's/[&|\\]/\\&/g')
		/usr/bin/sed -z "s|^...|&$prefix|" "$out/worktree"
	done
}
# A file that was deleted has no size or time, and is no failure.
stats() {
	cd "$dir" && /usr/bin/cut -z -c4- "$out/files" | /usr/bin/xargs -0 -r /usr/bin/stat --printf '%s %Y\0' -- 2>/dev/null
	return 0
}
part files files
/usr/bin/rm -f "$out/worktree"
part stats stats
part stashes git stash list -z --no-color --no-show-signature --format='%h %s'
# Every ref but the stash, which is a part of its own, and a tag, whose commit may be the remote's own.
part commits git log -z --no-color --no-show-signature --format='%h %s' --exclude='refs/tags/*' --exclude=refs/stash --all --not --remotes
print
