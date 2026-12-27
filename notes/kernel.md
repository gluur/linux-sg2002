# Notes on the kernel

## Configuration

The project's `sg2002_licheervnano_sd_defconfig` from sophgo-build, plus
`config/nanokvm.config`: what an Alpine Linux root expects (cgroups, overlayfs,
autofs, fanotify, file handles, tmpfs attributes), one fixed release string,
and no automatic clearing of the stack, which GCC 10 does not know either.
`config.changes` in the build directory shows the difference.

## Patches

| Directory | What |
|---|---|
| `patches/build` | device tree and memory layout of the NanoKVM image: 75 MB for video buffers, SD card and SDIO at 25 MHz |
| `patches/linux` | registers of the cache instructions; without the Hynitron touch drivers; `forced_eject` for USB mass storage, commit 421c8d9a20da of Linux 6.0 by Maxim Devaev |
| `patches/osdrv` | ioctl numbers and scaling values as in the 5.10.4 driver, JPEG fixes, sensor reset GPIO, encoder start and stop, AIC8800 firmware in `/lib/firmware` |
| `patches/clang` | only for Clang: assembler syntax of the vector and `-march` code, warnings, function types |
| `patches/optional/vi-stop-guard` | a safer stop of video capture. Off by default, because it has never run. `VI_STOP_GUARD=1` adds it; a release refuses it |

## Modules

Vendor drivers, and ours, in `extra/`:

| Module | For |
|---|---|
| `soph_sys`, `soph_base` | common functions, ION memory, video buffers |
| `soph_mipi_rx`, `soph_snsr_i2c` | camera interface, which receives HDMI; I2C to its chip |
| `soph_vi`, `soph_vpss`, `soph_dwa`, `soph_rgn` | video input, scaling, lens correction, overlays |
| `soph_vcodec`, `soph_jpeg`, `soph_vc_driver` | codec hardware, JPEG hardware, video encoder |
| `soph_vo`, `soph_mipi_tx`, `soph_fb` | video output, frame buffer |
| `soph_ive`, `soph_tpu` | image operations, neural network unit |
| `soph_rtos_cmdqu`, `soph_fast_image` | messages to and pictures from the second core |
| `soph_rtc`, `soph_wdt`, `soph_pwm`, `soph_saradc`, `soph_mon`, `soph_clock_cooling`, `soph_wiegand`, `cvi_wiegand_gpio` | clock, watchdog, PWM, analog input, bus monitor, temperature, card readers |
| `aic8800_bsp`, `aic8800_fdrv`, `aic8800_btlpm` | AIC8800 Wi-Fi and Bluetooth |
| `8733bs`, `btrtksdio` | RTL8733BS Wi-Fi and Bluetooth |
| `nk_srtp` | SRTP on the crypto engine |

`soph_mipi_rx` needs `lt_int=1`. Without it there is no `/proc/lt_int`, and the
driver uses the interrupt line of the HDMI chip as a sensor reset. Our image
loads `soph_vc_driver` with `MaxVencChnNum=9 MaxVdecChnNum=9`.

## Firmware

| File in `firmware.tar.xz` | Read by | Origin |
|---|---|---|
| `usr/share/fw_vcodec/coda980.bin` | `soph_vc_driver`, H.264 | ours, revision 9, built from `firmware/coda980` |
| `usr/share/fw_vcodec/monet.bin` | `soph_vc_driver`, H.265 | the maker's, without source |
| `lib/firmware/aic8800_sdio/` | `aic8800_bsp`, `aic8800_fdrv` | the maker's, without source |

The build assembles `coda980.bin` and stops if it is not exactly the revision that
ran on a board. Names such as `fw1` and `specs/` in its source are our own
documents, which are not published.

The AIC8800 files belong to the same version of the maker's SDK as the driver
(V4.0, 2025_0926_91c9dae5). The driver looks in one directory only:
`aic8800_and_aic8800D80`, unless `aic8800_bsp` is loaded with
`aic_fw_path=/lib/firmware/aic8800_sdio/aic8800DC` or `.../aic8800D80X2`, for
boards with those chips. For the first revisions of some chips the driver has
file names that are not in the SDK's firmware.

`8733bs` contains its firmware. `btrtksdio` asks for `rtl_bt/rtl8723fs_fw` (or
`rtl8821ds_fw`), and a `_config` file that may be missing. The `rtl8723fs` files
are those for the SDIO interface from https://github.com/radxa/rtkbt. That
repository also has files with the same names for UART, in `rtlbt/`: do not use
those here.

## Differences from the 5.10.4 drivers for user space

- `VI_DEV_ATTR_S`: byte 137, padding before, is now `disEnableSbm`. Callers must
  set the whole struct to zero.
- `USER_RC_INFO_S` grew from 32 to 40 bytes, and `USER_FRAME_INFO_S` from 184 to 192.
- `CVI_VPSS_SET_CHN_LDC` and `GET_CHN_LDC`: 32 to 292 bytes.
  `CVI_VPSS_SET_BLD_CFG` is gone.
- The structs for LDC, DWA, RGN, VO and IVE differ too.

## boot.sd

A FIT image with the layout that the U-Boot on the cards expects;
`scripts/check_bootsd.py` checks it: configuration
`config-sg2002_licheervnano_sd`, kernel uncompressed at 0x80200000, file of at
most 16 MB, kernel with bss of at most 22 MB, 75 MB for ION.

The original image has programs in its initramfs, which check and grow the
file systems. Ours holds only `/dev/console` and no `/init`. The kernel then
mounts the partition of `root=` itself: `/dev/mmcblk0p2`, from U-Boot's command
line.

## Same bytes every time

User, host, build number and date of the kernel are fixed, no path of the build
directory gets into the files, and archives have a fixed order and date. The
source archive of a release gives the same kernel and modules as the
repository. Results with GCC differ from those with Clang.
