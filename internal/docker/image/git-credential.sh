#!/bin/sh
# Answers git with the user's gh token, for the one site ng-clone named it for.
[ "$1" = get ] || exit 0
[ -n "${GH_TOKEN:-}" ] || exit 0
echo username=x-access-token
echo "password=$GH_TOKEN"
