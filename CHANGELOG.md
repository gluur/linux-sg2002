# Changelog

Versions are those of this build, not of Linux. Every v0 version is a
pre-release.

## v0.2.0-rc.1

- The virtual CD drive can be emptied while the computer locks it: the USB mass
  storage function has the file `forced_eject`, from Linux 6.0. A Linux computer
  locks every CD that is in use.
- `fadvise` and `madvise` work (`CONFIG_ADVISE_SYSCALLS`). Programs expect them.

The modules, the device tree and the firmware come from the same sources as those of v0.1.0.

When this version was made, it had not started on a board, only its sources in a virtual machine. v0.1.0 runs on a NanoKVM PCIe.

## v0.1.0

First build of Linux 5.10.276 for the SG2002 NanoKVM boards.

It runs on a NanoKVM PCIe since 2026-12-27. Keep a copy of your
present `boot.sd`, and have a way to write the SD card from another computer.

- Kernel, device tree and modules, built with Clang 18.1.8 and LLD from pinned
  public sources.
- `nk_srtp`: SRTP encryption on the SG2002's crypto engine.
- `coda980.bin`, an H.264 encoder firmware of our own, built from source.
- Drivers for AIC8800 and RTL8733BS Wi-Fi and Bluetooth.
- The makers' firmware for AIC8800 Wi-Fi and Bluetooth, RTL8733BS Bluetooth and the
  H.265 encoder.
- `soph_vc_driver`, the video encoder driver, with fixes for starting and stopping
  the encoder and for JPEG.
- Fixes in the camera interface and video processing drivers.

Not in this release:

- Drivers for touch screens and RTL8812AU, which the boards do not have.
- The programs in the original boot file that check and grow the file systems.
