#!/bin/bash
# SPDX-License-Identifier: GPL-2.0-only
# Build Linux 5.10.276 for the SG2002 NanoKVM boards, its modules and its device
# tree, from pinned public sources.
#
# Usage: scripts/build.sh all | STAGE...
#   stages: download fetch tools config kernel dtb bootsd osdrv drivers firmware
#           package check
# Environment:
#   WORK           build directory, about 3 GB (default: build/COMPILER here)
#   DOWNLOADS      directory of the downloaded files (default: WORK/downloads)
#   COMPILER       clang (default) or gcc
#   VI_STOP_GUARD  1 adds the patches in patches/optional/vi-stop-guard
#   JOBS           parallel jobs (default: all processors)
#   HEAVY          command in front of the heavy steps, such as nice
#
# Runs on x86-64 Linux and installs nothing. The README lists what it needs.
set -euo pipefail
umask 022
here=$(cd "$(dirname "$0")" && pwd)
top=$(cd "$here/.." && pwd)
COMPILER=${COMPILER:-clang}
W=${WORK:-$top/build/$COMPILER}
mkdir -p "$W"; W=$(cd "$W" && pwd)
DL=${DOWNLOADS:-$W/downloads}
mkdir -p "$DL"; DL=$(cd "$DL" && pwd)
J=${JOBS:-$(nproc)}
heavy=${HEAVY:-}
BOARD=sg2002_licheervnano_sd
# No path of this machine, no name of it and no clock in the results.
export KBUILD_BUILD_USER=gluur KBUILD_BUILD_HOST=build KBUILD_BUILD_VERSION=1
export KBUILD_BUILD_TIMESTAMP="2026-12-25 00:00:00 +0000"
export SOURCE_DATE_EPOCH=1798156800 TZ=UTC LC_ALL=C
# Set but empty: otherwise setlocalversion adds "+" outside a tag.
export LOCALVERSION=
export ARCH=riscv
unset LLVM LLVM_IAS MAKEFLAGS KCFLAGS
case $COMPILER in
clang)
	tcfile=llvm-18.1.8-x86_64.tar.xz
	tcbin=$W/tc/llvm-18.1.8-x86_64/bin; cc=clang; strip=llvm-strip
	# The prefix only sets the Clang target. No program with this prefix is in
	# the path, so a GNU tool is not used unnoticed.
	export CROSS_COMPILE=riscv64-linux-gnu- LLVM=1 LLVM_IAS=1
	hostld="-fuse-ld=lld " ;;
gcc)
	tcfile=riscv64-linux-gcc-thead_20230307-10.2.0-x86_64.tar.gz
	tcbin=$W/tc/riscv64-linux-x86_64/bin
	export CROSS_COMPILE=riscv64-unknown-linux-gnu-
	cc=${CROSS_COMPILE}gcc; strip=${CROSS_COMPILE}strip
	hostld= ;;
*) echo "COMPILER is clang or gcc" >&2; exit 2 ;;
esac
export PATH=$tcbin:$W/tools/usr/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
export LD_LIBRARY_PATH=$W/tools/usr/lib/x86_64-linux-gnu
export BISON_PKGDATADIR=$W/tools/usr/share/bison M4=$W/tools/usr/bin/m4
hostinc="-I$W/tools/usr/include -I$W/tools/usr/include/x86_64-linux-gnu"
kmake() {
	$heavy make -C "$W/linux" O="$W/out" -j"$J" HOSTCFLAGS="$hostinc" \
		HOSTLDFLAGS="$hostld-L$W/tools/usr/lib/x86_64-linux-gnu" "$@"
}

gofile=go1.27.3.linux-amd64.tar.gz

# Files of downloads.lock that this compiler needs: name, sha256, address.
wanted() {
	awk -v tc="$tcfile" -v go="$gofile" \
		'/^[^#]/ && ($1 == tc || $1 == go || $1 ~ /\.deb$/)' "$top/downloads.lock"
}
# The same for firmware.lock; the files get their place in $DL/firmware.
wanted_firmware() {
	awk '/^[^#]/ {print "firmware/" $1, $2, $3}' "$top/firmware.lock"
}

# Every file is checked each time, also one from a cache.
stage_download() {
	local f sum url
	while read -r f sum url; do
		if [ ! -e "$DL/$f" ]; then
			echo "download $f"
			mkdir -p "$DL/$(dirname "$f")"
			curl -sfL --retry 3 --proto '=https' -o "$DL/$f.part" "$url"
			mv "$DL/$f.part" "$DL/$f"
		fi
		echo "$sum  $DL/$f" | sha256sum -c --quiet || {
			echo "wrong checksum: $f; delete it and try again" >&2; exit 1; }
	done < <(wanted; wanted_firmware)
}

# checkout NAME PATCHDIR...: the pinned commit plus our patches. Git checks the
# contents against the commit's hash.
checkout() {
	local n=$1 url rev d; shift
	read -r url rev < <(awk -v n="$n" '$1 == n {print $2, $3}' "$top/sources.conf")
	if [ ! -d "$W/$n/.git" ]; then
		git init -q "$W/$n"
		git -C "$W/$n" remote add origin "$url"
	fi
	git -C "$W/$n" config core.abbrev 12
	git -C "$W/$n" config core.sparseCheckout true
	git -C "$W/$n" config core.sparseCheckoutCone false
	cp "$top/config/sparse/$n.sparse" "$W/$n/.git/info/sparse-checkout"
	git -C "$W/$n" cat-file -e "$rev^{commit}" 2>/dev/null ||
		git -C "$W/$n" fetch -q --depth 1 --filter=blob:none origin "$rev"
	[ ! -d "$W/$n/.git/rebase-apply" ] || git -C "$W/$n" am --abort
	git -C "$W/$n" checkout -q -f --detach "$rev"
	git -C "$W/$n" read-tree -mu HEAD
	git -C "$W/$n" clean -qfdx
	[ "$(git -C "$W/$n" rev-parse HEAD)" = "$rev" ]
	for d; do
		git -C "$W/$n" -c user.name=build -c user.email=build@localhost \
			am -q --whitespace=nowarn "$top/patches/$d"/*.patch
	done
}

# Only paths inside the two source trees, and each must exist.
prune() {
	local how path p
	while read -r how path; do
		case $how in '' | '#'*) continue ;; esac
		case $path in
		*..*) echo "prune.txt: $path?" >&2; exit 1 ;;
		linux/?* | osdrv/?*) ;;
		*) echo "prune.txt: $path?" >&2; exit 1 ;;
		esac
		compgen -G "$W/$path" >/dev/null || { echo "prune.txt: no $path" >&2; exit 1; }
		case $how in
		empty) : > "$W/$path" ;;
		remove) for p in "$W"/$path; do rm -r -- "${p:?}"; done ;;
		keep-kconfig)
			find "${W:?}/${path:?}" -mindepth 1 \
				! -path "$W/$path/Kconfig" -delete ;;
		*) echo "prune.txt: $how?" >&2; exit 1 ;;
		esac
	done < "$top/config/prune.txt"
}

stage_fetch() {
	# The source archive of a release holds the finished sources.
	if [ -e "$W/SOURCES-READY" ]; then echo "using the sources in $W"; return; fi
	local c=
	[ "$COMPILER" != clang ] || c=1
	checkout build build
	checkout linux linux ${c:+clang/linux}
	checkout osdrv osdrv ${c:+clang/osdrv} \
		$([ "${VI_STOP_GUARD:-0}" != 1 ] || echo optional/vi-stop-guard)
	prune
}

# fresh NAME: an empty directory in the build directory.
fresh() {
	rm -rf -- "${W:?}/${1:?}"
	mkdir -p "$W/$1"
}

stage_tools() {
	local f
	if [ ! -x "$tcbin/$cc" ]; then
		fresh tc
		if [ "$COMPILER" = clang ]; then
			tar xf "$DL/$tcfile" -C "$W/tc"
		else
			# The kernel needs only the C compiler and binutils.
			tar xf "$DL/$tcfile" -C "$W/tc" --wildcards \
				--exclude='*/sysroot/*' --exclude='*/share/*' \
				--exclude='*cc1plus' --exclude='*/lto1' \
				--exclude='*lto-dump' --exclude='*f951' \
				--exclude='*gdb*' --exclude='*/include/c++/*' \
				--exclude='*.a'
		fi
	fi
	if [ ! -x "$W/go/bin/go" ]; then tar xf "$DL/$gofile" -C "$W"; fi
	fresh tools
	while read -r f _; do
		case $f in *.deb) dpkg-deb -x "$DL/$f" "$W/tools" ;; esac
	done < <(wanted)
	ln -sf "$(command -v kmod)" "$W/tools/usr/bin/depmod"
	ln -sf "$(command -v kmod)" "$W/tools/usr/bin/modinfo"
}

stage_config() {
	local l
	fresh out
	cp "$W/build/boards/sg200x/$BOARD/linux/${BOARD}_defconfig" "$W/out/.config"
	kmake -s olddefconfig
	cp "$W/out/.config" "$W/config.project"
	(cd "$W/linux" && scripts/kconfig/merge_config.sh -m -O "$W/out" \
		"$W/config.project" "$top/config/nanokvm.config" >/dev/null)
	kmake -s olddefconfig
	# Every line of our file must have survived.
	grep -E '^(CONFIG|# CONFIG)' "$top/config/nanokvm.config" | while read -r l; do
		# GCC 10 does not know this choice.
		[ "$COMPILER$l" != gccCONFIG_INIT_STACK_NONE=y ] || continue
		grep -qxF "$l" "$W/out/.config" || { echo "lost: $l" >&2; exit 1; }
	done
	"$W/linux/scripts/diffconfig" "$W/config.project" "$W/out/.config" \
		> "$W/config.changes" || true
	cat "$W/config.changes"
}

stage_kernel() {
	kmake Image
	kmake modules
}

stage_dtb() {
	local b=$W/build/boards o=$W/dtb
	fresh dtb
	python3 -B "$W/build/scripts/mmap_conv.py" --type h \
		"$b/sg200x/$BOARD/memmap.py" "$o/cvi_board_memmap.h"
	"$cc" $([ "$COMPILER" != clang ] || echo --target=riscv64-linux-gnu) \
		-E -nostdinc -undef -D__DTS__ -x assembler-with-cpp \
		-I "$o" -I "$b/default/dts/sg200x" -I "$W/linux/include" \
		"$b/sg200x/$BOARD/dts_riscv/$BOARD.dts" -o "$o/$BOARD.dts.i"
	dtc -q -I dts -O dtb -o "$o/$BOARD.dtb" "$o/$BOARD.dts.i"
	dtc -q -s -I dtb -O dts -o "$o/$BOARD.dts" "$o/$BOARD.dtb"
}

# boot.sd, a FIT image like the one on the cards. The U-Boot on the cards
# starts it; nothing else on the first partition has to change.
stage_bootsd() {
	local b=$W/bootsd
	fresh bootsd
	cp "$W/out/arch/riscv/boot/Image" "$b/"
	cp "$W/dtb/$BOARD.dtb" "$b/board.dtb"
	"$W/out/usr/gen_init_cpio" -t "$SOURCE_DATE_EPOCH" \
		"$top/config/initramfs.txt" | gzip -9 -n > "$b/boot.cpio.gz"
	sed "s/@BOARD@/$BOARD/g" "$top/config/boot.its.in" > "$b/boot.its"
	(cd "$b" && mkimage -f boot.its boot.sd)
	python3 -B "$here/check_bootsd.py" "$b/boot.sd" "$BOARD" "$W/out/System.map"
}

# The vendor's modules are built in their source directory; results in $W/ko.
stage_osdrv() {
	fresh ko; mkdir -p "$W/ko/3rd"
	$heavy env CHIP_ARCH=SG200X CVIARCH=CV181X SDK_VER=musl_riscv64 \
		CONFIG_CP_EXT_WIRELESS=y CONFIG_ARCH=riscv \
		KCFLAGS="-ffile-prefix-map=$W/=" \
		CONFIG_CROSS_COMPILE_KERNEL="$CROSS_COMPILE" \
		make -C "$W/osdrv" KERNEL_DIR="$W/out" INSTALL_DIR="$W/ko" \
		EXT_KO_LIST="wiegand-gpio wireless" \
		OTHERS=cp_ext_wireless all
}

stage_drivers() {
	fresh nk_srtp
	cp "$top"/drivers/nk_srtp/* "$W/nk_srtp/"
	kmake M="$W/nk_srtp" modules
	cp "$W/nk_srtp/nk_srtp.ko" "$W/ko/"
}

# $W/firmware, with the paths of the root file system: our encoder firmware,
# built from source, and the files of firmware.lock.
stage_firmware() {
	local f v=usr/share/fw_vcodec
	fresh firmware
	while read -r f _; do
		install -D -m 644 "$DL/$f" "$W/$f"
	done < <(wanted_firmware)
	(cd "$top/firmware/coda980" &&
		export GOTOOLCHAIN=local GOPROXY=off GOFLAGS=-buildvcs=false GOENV=off &&
		export GOCACHE="$W/gocache" GOPATH="$W/gopath" CGO_ENABLED=0 &&
		"$W/go/bin/go" build -trimpath -o "$W/tools/bitas" ./cmd/bitas &&
		"$W/tools/bitas" -o "$W/firmware/$v/coda980.bin" fw/src/m3.s)
	echo "21635a0d643c1d7c2403303e9446db92ae3750ee3e9188306d436ac95e304397" \
		" $W/firmware/$v/coda980.bin" | sha256sum -c --quiet || {
		echo "coda980.bin is not the tested revision 9" >&2; exit 1; }
}

# $W/pkg: Image, dtb, boot.sd, System.map, config, firmware and lib/modules,
# without debug information.
stage_package() {
	local o=$W/pkg r m
	r=$(cat "$W/out/include/config/kernel.release")
	fresh pkg
	cp "$W/out/arch/riscv/boot/Image" "$W/out/System.map" "$o/"
	cp "$W/out/.config" "$o/config"
	cp "$W/config.changes" "$W/dtb/$BOARD.dtb" "$W/bootsd/boot.sd" "$o/"
	cp -r "$W/firmware" "$o/"
	kmake -s INSTALL_MOD_PATH="$o" INSTALL_MOD_STRIP=1 modules_install
	rm -f -- "$o/lib/modules/${r:?}/build" "$o/lib/modules/${r:?}/source"
	mkdir -p "$o/lib/modules/$r/extra"
	for m in "$W"/ko/*.ko "$W"/ko/3rd/*.ko; do
		"$strip" --strip-debug -o "$o/lib/modules/$r/extra/${m##*/}" "$m"
	done
	depmod -b "$o" -F "$o/System.map" "$r"
	(cd "$o" && find . -type f ! -name SHA256SUMS | LC_ALL=C sort |
		xargs sha256sum > SHA256SUMS)
	du -sh "$o" "$o/lib"
}

stage_check() {
	local o=$W/pkg r bad=0 n
	r=$(cat "$W/out/include/config/kernel.release")
	n=$(find "$o" -name '*.ko' | wc -l)
	echo "release $r, $n modules, Image $(stat -c %s "$o/Image") bytes"
	echo "vermagic:"
	find "$o" -name '*.ko' -exec modinfo -F vermagic {} \; | sort | uniq -c
	[ "$(find "$o" -name '*.ko' -exec modinfo -F vermagic {} \; | sort -u | wc -l)" = 1 ] || bad=1
	echo "names found twice:"
	find "$o" -name '*.ko' -printf '%f\n' | tr - _ | sort | uniq -d
	echo "depmod -e:"
	depmod -n -e -b "$o" -F "$o/System.map" "$r" 2>&1 >/dev/null |
		tee "$W/depmod.log"
	[ ! -s "$W/depmod.log" ] || bad=1
	(cd "$o" && sha256sum -c --quiet SHA256SUMS) || bad=1
	echo "files that name the build directory:"
	if grep -rlF "$W" "$o"; then bad=1; fi
	if [ "$COMPILER" = clang ]; then
		echo "instructions the processor does not have:"
		python3 -B "$here/isa_scan.py" --selftest "$W/out/vmlinux" \
			"$W/out/arch/riscv/kernel/vdso/vdso.so.dbg" \
			$(find "$o" -name '*.ko') || bad=1
	fi
	if [ $bad = 0 ]; then echo "check passed"; else echo "check FAILED"; exit 1; fi
}

stage_all() {
	local s
	for s in download fetch tools config kernel dtb bootsd osdrv \
		drivers firmware package check; do
		echo "== $s"; "stage_$s"
	done
}

[ $# -gt 0 ] || { sed -n '3,17p' "$0" | sed 's/^# \{0,1\}//'; exit 2; }
for s in "$@"; do
	declare -F "stage_$s" >/dev/null || { echo "unknown stage $s" >&2; exit 2; }
	[ "$s" = all ] || echo "== $s"
	"stage_$s"
done
