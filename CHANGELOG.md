# Changelog

Versions are those of this build, not of Linux. Every v0 version is a
pre-release.

## v0.1.0

First build of Linux 5.10.276 for the SG2002 NanoKVM boards.

**This kernel has not been started on a board yet.** Keep a copy of your
present `boot.sd`, and have a way to write the SD card from another computer.

- Kernel, device tree and modules, built with Clang 18.1.8 and LLD from pinned
  public sources.
- `nk_srtp`: SRTP encryption on the SG2002's crypto engine.
- `coda980.bin`, an H.264 encoder firmware of our own, built from source.
- Drivers for AIC8800 and RTL8733BS Wi-Fi and Bluetooth.
- The AIC8800 firmware and the H.265 encoder firmware of the makers.
- `soph_vc_driver`, the video encoder driver, with fixes for starting and stopping
  the encoder and for JPEG.
- Fixes in the camera interface and video processing drivers.

Not in this release:

- Bluetooth firmware for the RTL8733BS: we found no public source. Bluetooth on
  that chip does not work without it.
- Drivers for touch screens and RTL8812AU, which the boards do not have.
- The programs in the original boot file that check and grow the file systems.
