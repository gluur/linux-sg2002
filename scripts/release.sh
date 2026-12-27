#!/bin/bash
# SPDX-License-Identifier: BSD-3-Clause
# Build and put the files of a release in out/release. Publishes nothing.
#
# Usage: scripts/release.sh TAG        a version, such as v0.1.0
#        scripts/release.sh dev-NAME   a test build
# NO_BUILD=1 uses the finished build in WORK. The other variables are those of
# scripts/build.sh. Needs a clean Git checkout.
set -euo pipefail
umask 022
export LC_ALL=C TZ=UTC SOURCE_DATE_EPOCH=1798156800
top=$(cd "$(dirname "$0")/.." && pwd)
die() { echo "$*" >&2; exit 1; }
ver=${1:-}
case $ver in
dev-*) [[ $ver =~ ^dev-[0-9A-Za-z.-]+$ ]] || die "bad name: $ver" ;;
*) "$top/scripts/version.sh" check "$ver"
	"$top/scripts/version.sh" notes "$ver" >/dev/null ;;
esac
export COMPILER=${COMPILER:-clang}
export WORK=${WORK:-$top/build/$COMPILER}
[ "${VI_STOP_GUARD:-0}" != 1 ] || die "a release has no optional patches"
commit=$(git -C "$top" rev-parse HEAD)
[ -z "$(git -C "$top" status --porcelain)" ] || die "uncommitted changes"
[ "${NO_BUILD:-0}" = 1 ] || "$top/scripts/build.sh" all
W=$(cd "$WORK" && pwd)
[ -s "$W/pkg/SHA256SUMS" ] || die "no finished build in $W"

krel=$(cat "$W/out/include/config/kernel.release")       # 5.10.276-gluur
name=linux-$krel-$ver
o=$top/out/release
t=$W/release.tmp
rm -rf -- "${top:?}/out/release" "${W:?}/release.tmp"
mkdir -p "$o" "$t"
PATH=$W/tools/usr/bin:$PATH
# Always the same bytes for the same files.
pack() { # DIRECTORY NAME...
	local d=$1; shift
	tar -C "$d" --format=gnu --sort=name --mtime="@$SOURCE_DATE_EPOCH" \
		--owner=0 --group=0 --numeric-owner --mode=u+rwX,go+rX,go-w -cf - "$@"
}

cp "$W/pkg/boot.sd" "$o/$name-boot.sd"
cp "$W/pkg/Image" "$o/$name-Image"
cp "$W/pkg/sg2002_licheervnano_sd.dtb" "$o/$name-sg2002_licheervnano_sd.dtb"
cp "$W/pkg/config" "$o/$name-config"
cp "$W/pkg/System.map" "$o/$name-System.map"

# Modules and firmware, with paths from the root directory.
# The encoder driver: with our fixes, and it reads the firmware we add.
vc=$W/pkg/lib/modules/$krel/extra/soph_vc_driver.ko
[ "$(modinfo -F version "$vc")" = nanokvm-vc-driver-v3 ] || die "wrong soph_vc_driver"
grep -qF /usr/share/fw_vcodec/coda980.bin "$vc" || die "soph_vc_driver reads another file"
pack "$W/pkg" lib | gzip -9 -n > "$o/$name-modules.tar.gz"
# A fixed number of threads: it changes the result.
pack "$W/pkg/firmware" lib usr | xz -6 -T4 > "$o/$name-firmware.tar.xz"

# Source: this repository plus the patched sources that were built.
s=$t/$name-source
mkdir -p "$s/sources"
git -C "$top" ls-files -z | tar -C "$top" --null -T - -cf - | tar -C "$s" -xf -
for n in build linux osdrv; do
	mkdir "$s/sources/$n"
	# What Git knows and what is there: not the parts that were pruned or never
	# fetched, and no build results.
	git -C "$W/$n" ls-files -z | (cd "$W/$n" && while IFS= read -r -d '' f; do
		if [ -e "$f" ] || [ -L "$f" ]; then printf '%s\0' "$f"; fi
	done) | tar -C "$W/$n" --null --no-recursion -T - -cf - |
		tar -C "$s/sources/$n" -xf -
done
cat > "$s/sources/SOURCES-READY" <<X
The sources of $name with all patches applied. Build them with
    WORK=\$PWD/sources scripts/build.sh all
X
pack "$t" "$name-source" | xz -6 -T4 > "$o/$name-source.tar.xz"

{
	cat "$top/LICENSES.md"
	printf '\n\n===== GNU General Public License, version 2 =====\n\n'
	cat "$top/LICENSE"
	printf '\n\n===== BSD 3-Clause licence: our build scripts and texts =====\n\n'
	cat "$top/LICENSE-BSD"
	printf '\n\n===== coda980.bin =====\n\n'
	cat "$top/firmware/coda980/LICENSE"
} > "$o/$name-LICENSES.txt"

python3 -B "$top/scripts/manifest.py" "$top" "$W" "$o" "$name" "$ver" "$commit" \
	> "$t/manifest.json"
mv "$t/manifest.json" "$o/$name-manifest.json"
(cd "$o" && sha256sum -- * > "$t/SHA256SUMS" && mv "$t/SHA256SUMS" . &&
	sha256sum -c --quiet SHA256SUMS && cat SHA256SUMS && ls -l)
rm -rf -- "${W:?}/release.tmp"
