#!/bin/bash
# SPDX-License-Identifier: GPL-2.0-only
# Fails if the commit contains a binary file. Those belong in a release.
set -euo pipefail
cd "$(dirname "$0")/.."
empty=$(git hash-object -t tree /dev/null)
# For a binary file Git gives no number of lines. A .gitattributes file could
# hide one, so that is refused too.
found=$(git diff --no-renames --numstat --no-textconv \
	"$empty" HEAD | awk -F '\t' '$1 == "-" {print $3}')
if [ -n "$found" ] || git ls-files | grep -E '(^|/)\.gitattributes$'; then
	printf 'binary files, or .gitattributes, in Git:\n%s\n' "$found" >&2
	exit 1
fi
echo "no binary files in Git"
