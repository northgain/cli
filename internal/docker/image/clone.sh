#!/bin/bash
# Clones the agent's repo from its mirror into a folder, then brings it up to date from the remote, on the agent's branch.
# A clone is made beside the folder and moved there only once whole, so one cut short is never taken for one that is.
set -euo pipefail
export GIT_TERMINAL_PROMPT=0
mirror=$1 dir=$2 remote=$3 site=$4 branch=$5

# A clone ng gave up on still runs here, since stopping docker exec does not stop what it started, so a second waits for it.
exec 9>"$dir.lock"
flock 9

if [ -d "$dir/.git" ]; then
	echo "ng-clone: $dir is already cloned"
	exit 0
fi
if [ -e "$dir" ]; then
	echo "ng-clone: $dir is there and is not a clone, so the agent must be removed and started again" >&2
	exit 1
fi

partial=$dir.partial
rm -rf "$partial"
echo "ng-clone: copying $remote from its mirror"
# The mirror belongs to the Mac's user, which git refuses to read unless told it is safe.
# --no-local copies objects as git sends them, never the Mac's own files, which a newer git may have written.
git -c safe.directory="$mirror" clone --quiet --no-local --no-checkout "$mirror" "$partial"
cd "$partial"
git remote set-url origin "$remote"
git config "credential.$site.helper" /usr/local/lib/ng/git-credential
echo "ng-clone: fetching from $remote"
git fetch --quiet --prune origin
git remote set-head origin --auto >/dev/null
if git rev-parse --verify --quiet "refs/remotes/origin/$branch" >/dev/null; then
	# -B, since the clone already made a branch of the default branch's name, which may be the agent's.
	git checkout --quiet --track -B "$branch" "origin/$branch"
	echo "ng-clone: on $branch, as the remote has it"
else
	git checkout --quiet --no-track -B "$branch" origin/HEAD
	echo "ng-clone: on $branch, new from $(git rev-parse --abbrev-ref origin/HEAD)"
fi
cd /
mv "$partial" "$dir"
