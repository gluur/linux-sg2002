#!/bin/bash
# SPDX-License-Identifier: BSD-3-Clause
# Rules for versions and release notes.
#
# Usage: scripts/version.sh check TAG       the tag is v plus a semantic version
#        scripts/version.sh prerelease TAG  prints true or false
#        scripts/version.sh on-main TAG     the tagged commit is on origin/main
#        scripts/version.sh notes TAG       prints the entry of CHANGELOG.md
#        scripts/version.sh selftest
set -euo pipefail
top=$(cd "$(dirname "$0")/.." && pwd)
die() { echo "$*" >&2; exit 1; }

# https://semver.org, without "+build": two tags that differ only there would
# have the same precedence.
n='(0|[1-9][0-9]*)'
i='(0|[1-9][0-9]*|[0-9]*[A-Za-z-][0-9A-Za-z-]*)'
valid() { [[ $1 =~ ^v$n\.$n\.$n(-$i(\.$i)*)?$ ]]; }

# Every v0 version and every version with a suffix.
pre() { case $1 in v0.* | *-*) echo true ;; *) echo false ;; esac; }

notes() {
	awk -v t="$1" '/^## / {p = ($2 == t); next} p' "$top/CHANGELOG.md" |
		sed '/./,$!d' | grep . >/dev/null || return 1
	awk -v t="$1" '/^## / {p = ($2 == t); next} p' "$top/CHANGELOG.md" |
		sed '/./,$!d'
}

[ $# -ge 1 ] || { sed -n '3,9p' "$0" | sed 's/^# \{0,1\}//'; exit 2; }
if [ "$1" = selftest ]; then
	for t in v0.1.0 v1.0.0 v10.20.30 v1.0.0-rc.1 v1.0.0-0a.b-c v1.0.0--; do
		valid "$t" || die "should be valid: $t"
	done
	for t in 0.1.0 v1 v1.2 v01.2.3 v1.2.3.4 v1.2.3- v1.2.3-01 v1.2.3-a..b \
		v1.2.3+b 'v1.2.3 ' $'v1.2.3\nx' 'v1.2.3-$(id)' v1.2.x; do
		! valid "$t" || die "should not be valid: $t"
	done
	[ "$(pre v0.1.0) $(pre v1.0.0-rc.1) $(pre v1.0.0)" = "true true false" ] ||
		die "pre-release rule"
	! notes v999.0.0 || die "notes of a missing version"
	echo "version.sh: selftest passed"
	exit
fi
[ $# = 2 ] || die "a tag is needed"
valid "$2" || die "not v plus a semantic version: $2"
case $1 in
check) ;;
prerelease) pre "$2" ;;
on-main)
	c=$(git -C "$top" rev-parse --verify "refs/tags/$2^{commit}")
	git -C "$top" merge-base --is-ancestor "$c" refs/remotes/origin/main ||
		die "$2 is not on main" ;;
notes) notes "$2" || die "CHANGELOG.md has no entry for $2" ;;
*) die "unknown: $1" ;;
esac
