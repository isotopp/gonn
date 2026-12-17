#!/bin/sh
# Says whether a tag can become a release, for the release workflow:
#   release-tag.sh <tag> <main>
# It must be vMAJOR.MINOR.PATCH without leading zeros, and name a commit of
# the branch <main>, such as origin/main.
set -eu
tag=$1 main=$2

number='(0|[1-9][0-9]*)'
if ! printf '%s' "$tag" | grep -Eqx "v$number\.$number\.$number"; then
	echo "$tag is not a version of the form vMAJOR.MINOR.PATCH" >&2
	exit 1
fi
if ! git merge-base --is-ancestor "refs/tags/$tag" "$main"; then
	echo "$tag is not on $main" >&2
	exit 1
fi
