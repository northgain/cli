#!/bin/bash
# Clones the agent's repo from its mirror into a folder, then brings it up to date from the remote, on the agent's branch.
# A clone is made beside the folder and moved there only once whole, so one cut short is never taken for one that is.
set -euo pipefail
export GIT_TERMINAL_PROMPT=0
mirror=$1
dir=$2

if [ -d "$dir/.git" ]; then
	echo "ng-clone: $dir is already cloned"
	exit 0
fi
if [ -e "$dir" ]; then
	echo "ng-clone: $dir is there and is not a clone" >&2
	exit 1
fi
: "${NG_REMOTE:?names no repo to clone}" "${NG_BRANCH:?names no branch to work on}"

partial=$dir.partial
rm -rf "$partial"
echo "ng-clone: copying $NG_REMOTE from its mirror"
# The mirror belongs to the Mac's user, which git refuses to read unless told it is safe.
# --no-local copies objects as git sends them, never the Mac's own files, which a newer git may have written.
git -c safe.directory="$mirror" clone --quiet --no-local --no-checkout "$mirror" "$partial"
cd "$partial"
git remote set-url origin "$NG_REMOTE"
host=${NG_REMOTE#https://}
git config "credential.https://${host%%/*}.helper" /usr/local/lib/ng/git-credential
echo "ng-clone: fetching from $NG_REMOTE"
git fetch --quiet --prune origin
git remote set-head origin --auto >/dev/null
if git rev-parse --verify --quiet "refs/remotes/origin/$NG_BRANCH" >/dev/null; then
	git checkout --quiet --track -b "$NG_BRANCH" "origin/$NG_BRANCH"
	echo "ng-clone: on $NG_BRANCH, as the remote has it"
else
	git checkout --quiet --no-track -b "$NG_BRANCH" origin/HEAD
	echo "ng-clone: on $NG_BRANCH, new from $(git rev-parse --abbrev-ref origin/HEAD)"
fi
cd /
mv "$partial" "$dir"
