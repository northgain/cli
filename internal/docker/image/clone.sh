#!/bin/bash
# Clones one of the agent's repos from its mirror into a folder, then brings it up to date from the remote, on the remote's default branch.
# It makes no branch of its own: the agent names its branch by the repo's rules.
# A clone is made beside the folder and moved there only once whole, so one cut short is never taken for one that is.
set -euo pipefail
export GIT_TERMINAL_PROMPT=0
mirror=$1 dir=$2 remote=$3 site=$4

# With several repos the agent sees their parent folder, so the lock and the partial clone are hidden.
parent=$(dirname "$dir") name=$(basename "$dir")
mkdir -p "$parent"

# A clone ng gave up on still runs here, since stopping docker exec does not stop what it started, so a second waits for it.
exec 9>"$parent/.$name.lock"
flock 9

if [ -d "$dir/.git" ]; then
	echo "ng-clone: $dir is already cloned"
	exit 0
fi
if [ -e "$dir" ]; then
	echo "ng-clone: $dir is there and is not a clone, so the agent must be removed and started again" >&2
	exit 1
fi

partial=$parent/.$name.partial
rm -rf "$partial"
echo "ng-clone: copying $remote from its mirror"
# --no-local copies objects as git sends them, never the Mac's own files, which a newer git may have written.
git clone --quiet --no-local --no-checkout "$mirror" "$partial"
cd "$partial"
git remote set-url origin "$remote"
git config "credential.$site.helper" /usr/local/lib/ng/git-credential
echo "ng-clone: fetching from $remote"
git fetch --quiet --prune origin
if [ -z "$(git for-each-ref --count=1 refs/remotes/origin)" ]; then
	keep=''
	said="on $(git symbolic-ref --short HEAD), with no commit, as the remote has none"
else
	git remote set-head origin --auto >/dev/null
	default=$(git symbolic-ref refs/remotes/origin/HEAD)
	default=${default#refs/remotes/origin/}
	# -B, since the clone already made a branch of the mirror's default branch, which is usually this one.
	git checkout --quiet --track -B "$default" "origin/$default"
	keep=refs/heads/$default
	said="on $default, the default branch, as the remote has it"
fi
# The mirror may hold branches and commits the remote has since dropped, and the agent starts with the remote's alone.
git for-each-ref --format='%(refname)' refs/heads | while read -r ref; do
	[ "$ref" = "$keep" ] || git update-ref -d "$ref"
done
echo "ng-clone: $said"
cd /
mv "$partial" "$dir"
