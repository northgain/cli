# Runs after clone.sh. Prints an archive of what the clone has that its remote's default branch does not:
# default, the remote's default branch; commits, on a branch and not on it; uncommitted; and untracked, names each ended by a NUL.
ref=$(git symbolic-ref -q refs/remotes/origin/HEAD)
printf %s "${ref#refs/remotes/origin/}" >"$out/default"
head=$(git rev-parse -q --verify HEAD)
# HEAD as well as the branches, so commits on a detached HEAD, as in a rebase, are shown.
set -- --branches
if [ -n "$head" ]; then
	set -- HEAD "$@"
fi
if [ -n "$ref" ]; then
	set -- "$@" --not "$ref"
fi
part commits git log -p --no-color --no-ext-diff --no-textconv "$@"
if [ -n "$head" ]; then
	part uncommitted git diff-index -p --no-color --no-ext-diff --no-textconv HEAD
else
	part uncommitted git diff-files -p --no-color --no-ext-diff --no-textconv
fi
part untracked git ls-files --others --exclude-standard -z
print
