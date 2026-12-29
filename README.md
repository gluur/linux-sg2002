# Linux for SG2002 KVM boards

> [!IMPORTANT]
> **This repository has moved** to [`soc/sg200x`](https://github.com/gluur/gluur/tree/main/soc/sg200x) in `gluur/gluur`, with Linux 7.3.
> Nothing changes here any more. The source of Linux 5.10 and the releases stay, for Gluur versions up to 0.1.0-rc.3.

This repository builds Linux 5.10.276 and its video, crypto and network drivers for the NanoKVM Cube and NanoKVM PCIe. It holds only source files, including our own open firmware for the H.264 encoder. The ready-built kernel, modules and firmware are in the [releases](https://github.com/gluur/linux-sg200x/releases).

> [!WARNING]
> v0.2.0-rc.1 was tested on a NanoKVM PCIe on 2026-12-28: start, network, HDMI input, USB and display. A NanoKVM Cube or Lite is not tested yet. If a kernel does not start, you cannot reach the board over the network. Try it only if you can take the SD card out and write it on another computer.

## Is this kernel for you?

It is meant for Gluur's own system image, which is not published yet. You can also use it to:

- move from the original 5.10.4 kernel to a 5.10 kernel with later fixes
- build the kernel and drivers yourself, and compare the result with a release
- use the SG2002's crypto engine for encrypted video streams (SRTP), with our `nk_srtp` driver

## Open video stack

This repository is a part of Gluur, open source software to see and control a computer from a browser. Gluur opens the whole video stack of these boards, wherever that is possible:

| Part | Source |
|---|---|
| Capture, scaling and encoder drivers | Open, in the release's source archive. Our fixes are in [`patches/osdrv`](patches/osdrv) |
| H.264 encoder firmware, `coda980.bin` | Written by us, in [`firmware/coda980`](firmware/coda980), with its assembler. It replaces the original file, which has no public source |
| Video encryption driver, `nk_srtp` | Written by us, in [`drivers/nk_srtp`](drivers/nk_srtp) |
| Library that controls capture and encoding | Written by us, in the [Gluur server](https://github.com/gluur/server) |
| Firmware inside the HDMI chip | Closed. It is stored in that chip, and we do not change it |

The H.264 firmware has run on a NanoKVM Cube and a NanoKVM PCIe, with the original 5.10.4 kernel. For the other devices and the parts that are still closed, see [Open video stack](https://gluur.github.io/docs/project/open-video/) in the documentation.

## What is in a release

`SHA256SUMS` has the checksums of all files. The other names start with `linux-5.10.276-gluur-` and the version, for example `linux-5.10.276-gluur-v0.1.0-boot.sd`:

| File | Content |
|---|---|
| `boot.sd` | Kernel and device tree in one file, as the boot loader expects it |
| `modules.tar.gz` | Kernel modules |
| `firmware.tar.xz` | Firmware for video encoding, Wi-Fi and Bluetooth |
| `source.tar.xz` | Source of the kernel, all modules and our H.264 firmware, with the build scripts |
| `Image`, `sg2002_licheervnano_sd.dtb` | The kernel and the device tree as separate files |
| `config`, `System.map` | Build settings and symbol addresses, for debugging |
| `LICENSES.txt`, `manifest.json` | Licences, source commits and compiler version |

### Firmware

| Firmware | Used for | Source code |
|---|---|---|
| `coda980.bin` | H.264 video encoding | Ours, in this repository |
| `monet.bin` | H.265 video encoding | Not available |
| `aic8800_sdio` | Wi-Fi and Bluetooth on boards with an AIC8800 chip | Not available |
| `rtl_bt` | Bluetooth on boards with an RTL8733BS chip | Not available |

The Wi-Fi driver for boards with an RTL8733BS chip (`8733bs`) has the chip's firmware built in, also without source code.

## Checking a download

1. Download the files that you need, and `SHA256SUMS`, into one directory.

2. Compare the checksums:

   ```bash
   sha256sum --ignore-missing -c SHA256SUMS
   ```

   Each file must end with `OK`.

3. Optionally, check that GitHub built a file from this repository. This needs the [GitHub command line tool](https://cli.github.com/):

   ```bash
   gh attestation verify FILE --owner gluur
   ```

## Installing a release

On the NanoKVM PCIe, the kernel was tested as a part of the complete system of Gluur, not with these steps by hand.

### Before starting

You need:

- a spare SD card with a working copy of your system
- a Linux computer that can write to both partitions of that card
- `modules.tar.gz`, `firmware.tar.xz` and `boot.sd` from the release

The start scripts of the original system expect kernel 5.10.4. We have not checked whether they work with this kernel.

### Steps

1. Mount the first partition of the card (FAT) and the second partition (the system). The steps below use these placeholders:

   | Placeholder | Meaning |
   |---|---|
   | `BOOT` | Where the first partition is mounted |
   | `ROOT` | Where the second partition is mounted |
   | `VERSION` | The release version, such as `v0.1.0` |

2. Copy your present kernel to the computer. You need it to go back:

   ```bash
   cp BOOT/boot.sd boot.sd.old
   ```

3. Unpack the modules:

   ```bash
   sudo tar --keep-directory-symlink -xzf linux-5.10.276-gluur-VERSION-modules.tar.gz -C ROOT
   ```

   They go into `lib/modules/5.10.276-gluur`, next to the modules of the old kernel.

4. Keep a copy of the original firmware, then unpack the new firmware over it:

   ```bash
   sudo tar -czf firmware.old.tar.gz -C ROOT usr/share/fw_vcodec lib/firmware
   sudo tar --keep-directory-symlink -xJf linux-5.10.276-gluur-VERSION-firmware.tar.xz -C ROOT
   ```

5. Replace the kernel:

   ```bash
   sudo cp linux-5.10.276-gluur-VERSION-boot.sd BOOT/boot.sd
   ```

   The first partition of the original card is 16 MB, so the old and the new file do not fit together.

6. Unmount both partitions, put the card in the board and switch it on.

7. Check the version on the board:

   ```bash
   uname -r
   ```

   The output must be `5.10.276-gluur`.

The boot loader, `fip.bin`, does not change.

### Setting module options

Set these options when you load the modules:

| Module | Options | Why |
|---|---|---|
| `soph_mipi_rx` | `lt_int=1` | Without it, the driver treats the interrupt line of the HDMI chip as a reset line |
| `soph_vc_driver` | `MaxVencChnNum=9 MaxVdecChnNum=9` | These are the values that our image uses |
| `aic8800_bsp` | `aic_fw_path=/lib/firmware/aic8800_sdio/aic8800DC` | Only for boards with an AIC8800DC chip. For an AIC8800D80X2 chip, use `aic8800D80X2` as the last part |

The [kernel notes](notes/kernel.md) describe the modules in more detail.

### Going back to the old kernel

1. Copy `boot.sd.old` back to the first partition as `boot.sd`.
2. Unpack the original firmware on the second partition:

   ```bash
   sudo tar --keep-directory-symlink -xzf firmware.old.tar.gz -C ROOT
   ```

The old modules are still there.

## Building the kernel

### Before starting

You need an x86-64 Linux computer. We have only tested Debian 13, which needs these packages:

```bash
sudo apt install ca-certificates curl gcc git kmod libc6-dev make perl python3 xz-utils
```

The script downloads the compiler, the source and the other tools, and checks each download. It installs nothing on your system.

### Steps

1. Clone this repository and go to its directory:

   ```bash
   git clone -b linux-5.10 https://github.com/gluur/linux-sg200x
   cd linux-sg200x
   ```

2. Build and check everything:

   ```bash
   scripts/build.sh all
   ```

   The result is in `build/clang/pkg`.

3. Check the result:

   ```bash
   (cd build/clang/pkg && sha256sum -c SHA256SUMS)
   ```

With eight processor cores, the build takes about two minutes, plus the time for the downloads. It uses about 2.5 GB of disk space.

To install your own build, follow [Installing a release](#installing-a-release) with the files from `build/clang/pkg`. Instead of unpacking the two archives, copy `lib/modules/5.10.276-gluur` and the contents of `firmware` to the second partition.

### Build options

Set these variables before the command, for example `COMPILER=gcc scripts/build.sh all`:

| Variable | Effect |
|---|---|
| `COMPILER=gcc` | Uses T-Head GCC 10.2 instead of Clang 18. The result is in `build/gcc/pkg` |
| `JOBS` | Number of jobs at the same time |
| `WORK` | Directory for the build |
| `DOWNLOADS` | Directory for downloaded files, to use them again |
| `VI_STOP_GUARD=1` | Adds patches that make stopping the video input safer. They have never been run |

## Publishing a release

For maintainers. GitHub builds and publishes a release when you push a version tag.

1. Add a section to `CHANGELOG.md` with the version as its heading, such as `## v0.2.0`.

2. Push the change to `main`, and wait for the build to pass.

3. Create the tag and push it:

   ```bash
   git tag -a v0.2.0 -m "v0.2.0"
   git push origin v0.2.0
   ```

Versions follow [Semantic Versioning](https://semver.org/) and are separate from the kernel version. Every `v0` version, and every version with a suffix such as `-rc.1`, becomes a pre-release. A release is never overwritten: to correct a mistake, publish a new version.

## Known limits

- Tested on a NanoKVM PCIe only, without Wi-Fi and Bluetooth, because that card has no chip for them.
- The kernel mounts the system partition itself. Unlike the original image, it does not check the file system or grow the partition at start.
- The compiler version is fixed, so a second build gives the same kernel. The archives are identical only if the computer also has the same versions of `tar`, `gzip` and `xz`.

## Further reading

- [Kernel notes](notes/kernel.md): patches, drivers and differences from the original kernel
- [Changelog](CHANGELOG.md): changes in each version
- [`sources.conf`](sources.conf): the exact source commits
- [Boot loader for the same boards](https://github.com/gluur/boot-sg2002)

## Licence

Our build scripts and texts are under the [BSD 3-Clause licence](LICENSE-BSD), and so is our [encoder firmware](firmware/coda980/LICENSE). The kernel configuration and the `nk_srtp` driver are under [GPL-2.0-only](LICENSE). Patches have the licence of the file that they change.

These licences cover only our own work. Linux, the vendor drivers and the firmware from the chip makers keep their own terms and notices. The [licence list](LICENSES.md) shows where each part comes from.
