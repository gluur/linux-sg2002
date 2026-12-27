# Origins and licences

Our licences cover only our own work: the first table. Every other part keeps the
terms and notices of its authors. All notices in the source files are unchanged.

## Our own work

| Part | Licence |
|---|---|
| Build scripts in `scripts/`, notes and texts | BSD-3-Clause, in `LICENSE-BSD` |
| Configuration in `config/` | GPL-2.0-only, in `LICENSE` |
| Patches | the licence of the file that they change; otherwise GPL-2.0-only |
| `nk_srtp` | GPL-2.0-only, in `LICENSE` |
| `coda980.bin`, H.264 encoder firmware, and its assembler | BSD-3-Clause, in `firmware/coda980/LICENSE` |

## Where the work of others comes from

| Part | From |
|---|---|
| Linux: `Image`, `boot.sd`, modules in `kernel/` | https://github.com/scpcom/linux, commit a5ca71ad775d68ffc02c662521ccef6a5c52aa03 |
| Device tree: `*.dtb`, `boot.sd` | https://github.com/scpcom/sophgo-build, commit a1087fb135fd5fe94d78f7547fc3407b641cd703 |
| Modules `soph_*` and `cvi_wiegand_gpio` | https://github.com/scpcom/sophgo-osdrv, commit cacc9e87e8a539d89641cbcc910127bfdd208a71 |
| Modules `aic8800_*` | https://github.com/scpcom/sophgo-osdrv, commit cacc9e87e8a539d89641cbcc910127bfdd208a71 |
| Module `8733bs`, with the firmware of the chip | https://github.com/scpcom/sophgo-osdrv, commit cacc9e87e8a539d89641cbcc910127bfdd208a71 |
| Module `btrtksdio` | https://github.com/scpcom/sophgo-osdrv, commit cacc9e87e8a539d89641cbcc910127bfdd208a71 |
| `usr/share/fw_vcodec/monet.bin`, H.265 encoder firmware | https://github.com/scpcom/sophgo-ramdisk, commit a4dd5c346c3368fbd0fefc577a680942e9e4e294 |
| `lib/firmware/aic8800_sdio/`, Wi-Fi and Bluetooth firmware, 59 files | https://github.com/lxowalle/aic8800-sdio-firmware, commit c56f910044cc854d6c553bcb9a644f3bca5a4c38 |
| `lib/firmware/rtl_bt/`, RTL8733BS Bluetooth firmware, 2 files | https://github.com/radxa/rtkbt, commit 72ef9b75374fdde945e0a19f6aba68e13d4d426d |

## Licences of drivers and kernel

| Part | Licence |
|---|---|
| Linux: `Image`, `boot.sd`, modules in `kernel/` | GPL-2.0-only with the system call note (`COPYING`); some files also allow other licences |
| Modules `soph_*` and `cvi_wiegand_gpio` | `MODULE_LICENSE("GPL")` |
| Modules `aic8800_*` | `MODULE_LICENSE("GPL")` |
| Module `8733bs`, with the firmware of the chip | `MODULE_LICENSE("GPL")`; GPL, version 2, in the file headers |
| Module `btrtksdio` | `MODULE_LICENSE("GPL")`; GPL, version 2 or later, in the file headers |

## Source

The source archive of a release holds the source of the kernel, the device tree,
every module and `coda980.bin`, with the patches applied, and the scripts that
build them.

We do not have the source of `monet.bin`, of the AIC8800 and RTL8733BS Bluetooth
firmware, or of the firmware inside `8733bs`, which is a list of numbers in its source.
`firmware.lock` has the address and the checksum of each firmware file.

## Not in a release

- Drivers for RTL8812AU Wi-Fi and for touch screens: the boards do not have them.
- The programs in the initramfs of the original image.
