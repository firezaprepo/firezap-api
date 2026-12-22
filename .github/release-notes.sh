#!/bin/sh
# Prints the release notes of a version: its section of CHANGELOG.md plus the Docker image line.
# Fails when the version in the code differs from the tag or the changelog has no section for it,
# so a release can never go out with the wrong number or empty notes.
#
# Usage: .github/release-notes.sh 0.7.0 [owner/repo]
set -eu

version="${1:?usage: release-notes.sh X.Y.Z [owner/repo]}"
repo="${2:-firezaprepo/firezap-api}"
root="$(cd "$(dirname "$0")/.." && pwd)"

code=$(sed -n 's/^const Version = "\(.*\)"$/\1/p' "$root/internal/httpapi/server.go")
if [ "$code" != "$version" ]; then
	echo "release-notes: tag is $version but internal/httpapi/server.go says $code" >&2
	exit 1
fi

notes=$(awk -v v="$version" '
	index($0, "## [" v "]") == 1 { on = 1; next }
	on && (index($0, "## [") == 1 || index($0, "[") == 1) { exit }
	on { print }
' "$root/CHANGELOG.md")

if ! printf '%s' "$notes" | grep -q '[^[:space:]]'; then
	echo "release-notes: CHANGELOG.md has no section for $version" >&2
	exit 1
fi

printf '%s\n\n**Docker image:** `ghcr.io/%s:%s`\n' "$notes" "$repo" "$version"
