#!/bin/sh
# Writes the text of a release page to standard output, for the release
# workflow:
#   release-notes.sh <tag> <owner/repo> <image>
# The text is the pull command, a link to the handbook, and the section of
# CHANGELOG.md headed "## <tag> (...)", with its relative links pinned to the
# tag. It fails if CHANGELOG.md has no such section.
set -eu
tag=$1 repo=$2 image=$3

entry=$(awk -v tag="$tag" -v base="https://github.com/$repo" '
	index($0, "## " tag " (") == 1 { inside = 1; next }
	inside && /^## / { exit }
	!inside { next }
	{
		line = $0
		sub(/^### /, "## ", line)
		out = ""
		while (match(line, /\]\([^)]*\)/)) {
			link = substr(line, RSTART + 2, RLENGTH - 3)
			if (link !~ /^(https?:|mailto:|#)/) {
				kind = (link ~ /\/$/ || link ~ /\/#/) ? "tree" : "blob"
				link = base "/" kind "/" tag "/" link
			}
			out = out substr(line, 1, RSTART - 1) "](" link ")"
			line = substr(line, RSTART + RLENGTH)
		}
		print out line
	}
' CHANGELOG.md | sed -e '/./,$!d')

if [ -z "$entry" ]; then
	echo "CHANGELOG.md has no section headed \"## $tag (...)\"" >&2
	exit 1
fi

cat <<END
Container image for Linux (amd64 and arm64):

    podman pull $image:${tag#v}

The [operators handbook](https://github.com/$repo/blob/$tag/docs/handbook/README.md) says how to run gonn.

$entry
END
