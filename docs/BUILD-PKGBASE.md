# Build — minimal pkgbase + custom scripts

**Status**: single build chain (`make -C build all`), **FreeBSD 15.2** base.
The old poudriere chain has been removed (decision 67). The image is assembled
directly from FreeBSD **pkgbase** packages and ports packages
(`pkg -r`), then `makefs`/`mkuzip`/GPT A/B.

## Why (history)

The old poudriere image was larger than necessary:

- the poudriere jail came from the full `base.txz`, not from `FreeBSD-set-minimal`;
- `poudriere image` added the ports packages after pruning, so
  `share/doc` and `share/man` remained;
- `split-local.sh` copied `/usr/local` then ran `makefs`, which broke the
  hardlinks of `git-core` (608 MB instead of 25 MB);
- `mdlocal.uzip` was put back into the mfsroot, so the RAM root still contained
  ~600 MB.

The real criterion is not the size of the `.img` file: it is **what remains
occupied in RAM after boot**. The root is an `md(4)` and the loader materializes
the entire UFS image in it, not just the used blocks: a 900 MB `makefs` image
costs 900 MB of RAM, even if its content only uses 670 MB. Every
MB of the root is taken from the ZFS cache and from the jails.

## Measurements (FreeBSD 15.2, build 2026-12-15)

pkgbase rootfs installed with `pkg -r` from `FreeBSD:15:amd64/base_release_2`
then pruned:

| Item | Size |
|---|---:|
| full root | **831 MB** |
| of which `/usr/local` (ports) | 529 MB |
| of which `/boot` (kernel + modules + firmware) | 182 MB |
| `git-core` (hardlinks preserved) | 25 MB |
| installed packages | 169 |

Image:

| Item | Size |
|---|---:|
| `mfsroot.gz` (compressed) | **~44 MB** |
| internal UFS `/usr/local` | 520 MB used |
| `mdlocal.uzip` | **~184 MB** |
| UFS slot `nasos_a`/`nasos_b` | 640 MB (≈402 MB used per slot) |
| GPT A/B image | **1.5 GB** raw (2 GB key, ~500 MB free) |
| partitions | p1 ESP 64 MB, p2 boot 64 KB, p3 `nasos_a` 640 MB, p4 `nasos_b` 640 MB, p5 `nascfg` 128 MB |
| update image | `*-slot.ufs.gz` **~283 MB** (640 MB uncompressed) + `.sha256` |
| version | `15.2-RELEASE-1` (pkgbase base `15.2`, `VERSION`=1) |

Mounts at boot (slot A active):

```
/dev/gpt/nasos_a on /var/nasos (ufs, local, read-only)
/var/nasos/boot on /boot (nullfs, local, read-only)
/dev/md1.uzip on /usr/local (ufs, local, read-only)
/dev/gpt/nascfg on /conf (ufs, local, read-only)
```

`sysctl -n machdep.bootmethod` returns `BIOS` or `UEFI`, `uname -r` returns
`15.2-RELEASE`, and `/var/nasos/VERSION` contains `15.2-RELEASE-1`.

## Pruning: what cost RAM

Historical before/after measurements on the same rootfs:

| Item | Before | After | Why |
|---|---:|---:|---|
| `/var/cache/pkg` | 203 MB | 0 | cache of downloaded `.pkg` files |
| `/var/db/pkg/repos` | 107 MB | 0 | repository catalogs; `local.sqlite` kept |
| `boot/kernel/*.ko` | 130 MB | ~10 MB | 860 modules → allowlist (`MFSROOT_MODULES`) |
| `boot/kernel/kernel` | 28 MB | 0 | the loader reads the kernel from the system slot |
| `usr/share/i18n` + `locale` + `dict` | 60 MB | <1 MB | English only, no `localedef` |
| `usr/share/misc/magic` (sources) | 2 MB | 0 | `magic.mgc` kept: `file -s` is used by the classifier |
| `makefs` image of the mfsroot | 900 MB | sized | `du` of content + 20%, rounded to 64 KB |

Three mechanisms, not only deletions:

1. **`/boot` outside RAM**: the active slot (`nasos_a`/`nasos_b`) contains the full
   `/boot` (kernel, ~860 modules, firmware); `nas-local` mounts it as a **read-only
   nullfs** on `/boot` after mounting the slot. Hot-loadable modules remain
   available without costing 130 MB of RAM; only ~10 MB of "critical" modules
   are duplicated in the mfsroot for `devmatch` before the nullfs.
2. **`/usr/local` outside RAM**: `mdlocal.uzip` (~184 MB compressed in 15.2) on the
   slot, mounted by `geom_uzip`: the RAM cost is the block cache, not the
   520 MB.
3. **Computed mfsroot size**: `du` of the content + 20%, rounded to the 64 KB
   block. This is the most important line for RAM.

The RAM root now only contains: base binaries and libraries, `rescue`,
useful `usr/share`, `/etc`, and the pkg database. `rescue` and `local.sqlite` are the
last two debatable items; keeping them makes recovery and `pkg info` easier.

## Comparison with the old poudriere chain (removed)

| Metric | Poudriere | custom pkgbase (15.1, first version) |
|---|---:|---:|
| Base | full `base.txz` (~800 MB) | minimal pkgbase + kernel |
| `/usr/local` installed | 1.4 GB | 520 MB |
| `git-core` | 608 MB (hardlinks broken) | 25 MB |
| `mdlocal.uzip` | 597 MB | **172 MB** |
| `mfsroot` in RAM | ~900 MB | **167 MB** (132 MB used) |
| `mfsroot.gz` | 880 MB | **41 MB** |
| Disk image | 2.0 GB | **700 MB** at the time |
| Build | poudriere bulk + image + split | `pkg -r` + makefs/mkuzip + GPT |
| Upstream base | full base | official minimal pkgbase |

The three-partition layout of the first version (700 MB image) has been
replaced by A/B slots (1.5 GB image, decision 68); the pkgbase RAM savings
remain the same.

## Version and outputs

The version is computed by `build/scripts/version.sh` (or
`make -C build version`) from the installed `FreeBSD-kernel-generic` package
(`15.2` → `15.2-RELEASE`, `15.1p8` → `15.1-RELEASE-p8`) and the `VERSION` file
at the repository root (FLNAS revision): for example **`15.2-RELEASE-1`**.

`make -C build all` chains `ui` and `pkgbase-image`, and produces in `work/`:

- `FreeBSDLeNAS-<version>-amd64-pkgbase.img` (+ `.sha256`): full image to
  flash, two identical slots, `bootme` on A;
- `FreeBSDLeNAS-<version>-amd64-pkgbase-slot.ufs.gz` (+ `.sha256`): update
  image to write to the inactive slot via `nasctl slot-update`;
- `FreeBSDLeNAS-<version>-amd64-pkgbase-slot.ufs.gz.sha256`: verified before
  writing.

## Commands

```sh
make -C build all          # ui + pkgbase image (rootfs built as needed)
make -C build ui           # nasctl only
make -C build pkgbase-root # rootfs only
make -C build pkgbase-image
make -C build version      # print the computed version
```

`pkgbase-root` produces `work/pkgbase/root` and prints the sizes.
`pkgbase-image` assembles the GPT A/B image and the update image.
Useful variables: `PKG_BASE_URL`, `PKG_PORTS_URL`,
`PKG_BASE_FINGERPRINTS`, `PKG_PORTS_FINGERPRINTS`, `MFSROOT_MODULES`,
`P1_SIZE`, `P2_SIZE`, `SLOT_SIZE`, `CFG_SIZE`, `IMG_SIZE`, `VERSION`.
`TEST_CONFIG=/path/config.json` initializes `config.json` in the test image.

## Fixes discovered at boot

1. `/usr/local` being RO, `smb4.conf` and `nas-accounts.conf` are
   **symlinks** to `/etc/...` (the RAM root is writable).
2. The minimal pkgbase set contains neither sshd, NFS, nor pf: add
   `FreeBSD-ssh`, `FreeBSD-nfs`, `FreeBSD-pf` to `pkgbase.txt`, and load
   `zfs`/`geom_uzip` via the loader (the other modules come from the nullfs
   `/boot`).
3. A 64 MB ESP is enough: it contains `EFI/BOOT/BOOTX64.EFI` = `gptboot.efi`
   (provided by `FreeBSD-bootloader`), which follows `bootme` and loads the loader
   from the active slot. FAT16, otherwise FAT32 requires too many clusters on a small
   partition.
4. `pkg` sets the `schg` flag on system files: the build cleanup
   must run `chflags -R noschg` before `rm -rf`, and the mfsroot is built
   with **tmpfs mounted on `/usr/local` and `/boot`** rather than with a
   `mv` (otherwise a failed `makefs` would leave the rootfs truncated).
5. `makefs -s` must be a multiple of the block size (64 KB) and include a margin,
   otherwise the image is too small as soon as `du` underestimates.
6. On a key larger than the flashed image (2 GB vs 1.5 GB), the secondary GPT
   header is no longer at the end of the medium: `gpart` marks it `[CORRUPT]`.
   `nasctl slot-switch`/`slot-rollback`/`slot-update --activate` automatically
   call `gpart recover` before modifying `bootme`.

The test runner only has 2 GB of RAM: a 4 GB QEMU VM is killed by the host's OOM,
and even at 1 GB memory pressure on the host causes `smbd` to be killed at boot.
This is not an image bug; load validation is done on Proxmox/KVM.

## Proxmox validation (BIOS/UEFI, A/B)

On 2026-12-13, the `pkgbase` image (15.1) was first deployed on the Proxmox node
(`pve1`, KVM) in BIOS then in UEFI/OVMF with the stock `loader.efi` from pkgbase.
On 2026-12-15, the upgrade to 15.2 validated the full A/B layout on both
firmwares:

- `test/scripts/prepare-image.sh` detects a pkgbase image (`nascfg` partition
  in p5), writes `config.json` into it, reapplies the BIOS bootcode to p2, and
  converts it to qcow2;
- `test/scripts/upload-image.sh` copies the qcow2 into the node's
  `/var/lib/vz/import/`;
- OpenTofu (`test/tofu`) creates the BIOS (`seabios`) and UEFI (`ovmf`,
  `efi_disk`) VMs: `q35`, `virtio-scsi-single`, 2 vCPU, 2 GB, `serial0`,
  `virtio` NIC on `vmbr0`;
- **BIOS** (VM 9103, `192.0.2.12`): boots 15.2 on slot A (`/var/nasos` =
  `/dev/gpt/nasos_a`), `nasctl slot-switch b` → reboot on `nasos_b` →
  `slot-switch a` → reboot on `nasos_a`;
- **UEFI** (VM 9104, `192.0.2.11`): `sysctl -n machdep.bootmethod` = `UEFI`, boots
  15.2 on slot A, `nasctl slot-update <image-slot.ufs.gz> --activate` (marker
  in B overwritten, 671 088 640 bytes, VERSION verified) → reboot on `nasos_b`
  with pool mounted → `slot-rollback` → reboot on `nasos_a`;
- API/UI `/api/v1/system/slots` and `/system/slots` tested with reboots;
- root SSH by key, UI `200` + admin login, `apply-config` exit=0,
  `sshd`/`mountd`/`nfsd`/Samba/`ctld` started, `kldload` from the nullfs
  `/boot`, reboot OK.

**UEFI**: the compressed 15.2 `mfsroot.gz` (~44 MB) remains below the
48 MB `EFI_STAGING_SIZE`: a custom loader rebuild (decisions 17/23) is not
needed, but the margin is small and must be monitored with each added package.

## Functional campaign (Proxmox, UEFI, 2 GB)

On VM 9104, a 4 GB `scsi1` data disk added hot, all through the
API (i.e. exactly the UI path):

1. `GET /disks`: `da1` classified `EMPTY` (`file -s` → `data`);
2. `POST /storage/preview` → token + exact command, then
   `POST /storage/execute` → striped `tank` pool;
3. dataset `tank/data` (lz4), groups `nasusers`/`sftp` (2000/2001), account
   `alice` (2001, home `tank/data/alice`, sftp+smb) and password;
4. SMB share `data` and NFS export `/mnt/tank/data`;
5. `bastille/init` on `tank/jails`, bootstrap of a release (base.txz),
   `shared` network, `testjail` jail at `192.0.2.14` started;
6. full reboot.

Checks:

- NFSv3 mounted **from the runner** (`192.0.2.10`) on `/mnt/tank/data`,
  write and read-back OK; `showmount -e` lists the export;
- SMB used **from another VM** (`192.0.2.47`): `smbclient` writes
  `apres-reboot.txt`, file present server-side, owned by `alice`;
- jail: `jls` + `bastille list` (with `BASTILLE_CONFIG`), `uname -a` inside the
  jail, DNS resolved from inside, autostart at reboot (JID 1);
- after reboot: pool imported, datasets mounted, exports and Samba active, jail
  up, `/conf` still RO, UI `200`.

Three defects found by this campaign (fixed):

| Symptom | Cause | Fix |
|---|---|---|
| every disk `UNKNOWN` | `file -s` without `magic.mgc` (pruned) | `magic.mgc` kept |
| `sysrc`/`jail`/`jls` not found | minimal set | `FreeBSD-jail`, `FreeBSD-bsdconfig` |
| NFS unreachable, SMB blocked from outside | dynamic mountd, CIDR ignored, pf not reloaded | `-p 875`, `-network/-mask`, `pfctl -e -f` + `reloadNFS` |

Rule details: decision 58. The shared directory must be writable
by the account (`chown alice:nasusers /mnt/tank/data`): the UI does not modify
dataset permissions.

Two bugs revealed by this test, invisible in QEMU because `nas-config`
starts services explicitly:

1. FreeBSD only reads `/etc/rc.conf.d/` if `rc_conf_files` includes it; the
   generated flags were therefore ignored. The overlay now sets
   `rc_conf_files="/etc/rc.conf /etc/rc.conf.local /etc/rc.conf.d/*"`.
2. Static `hostname` (`nas`) in the overlay overrode `system.hostname`:
   `rc.d/hostname` runs after `nas-config`. `hostname` is no longer in
   `rc.conf` and `apply-config` applies `system.hostname` + `system.domain`.

## Ways to go lower still

By order of gain:

1. **Root = uzip** instead of "UFS root + `/usr/local` uzip": a mfsroot of
   ~30 MB (init, mount, mdconfig, geom_uzip) mounts the compressed system as
   `/`, with tmpfs for `/etc`, `/var`, `/root`. RAM only contains the
   block cache anymore. This is the pfSense/NomadBSD model, more complex
   (boot pivot, `/etc` reseeded).
2. Remove `rescue` (19 MB) and `var/db/pkg/local.sqlite` (13 MB).
3. `vfs.zfs.arc_max`: cap ARC explicitly to leave room for
   jails on small machines.
4. Cap the `/tmp`, `/var/log` tmpfs (currently unbounded).

## Risks / points to settle

- **Reproducibility**: freeze the pkgbase/ports URLs and signing keys
  (currently `base_release_N` and `latest`).
- **Updates**: A/B update image (`nasctl slot-update`, rollback) rather
  than `pkg upgrade` on the key; initial flash remains manual.
- **Modules**: the allowlist covers the test and usual NICs (most
  are in GENERIC). Exotic hardware may require adding its module
  to `MFSROOT_MODULES` or preloading it in `loader.conf`.
- **`nas-local`**: detects the active slot by `bootme`, mounts
  `/dev/gpt/nasos_<a|b>`, then the `/boot` nullfs, then the uzip; everything stays RO.

## Decision

The pkgbase path is the single chain (`make -C build all`). Poudriere has been
removed from the runner and the repository (decision 67). The image has been A/B since decision
68, the 15.2 base has been in place since decision 70, and publication is via
a Forgejo Package on tag (decision 69).
