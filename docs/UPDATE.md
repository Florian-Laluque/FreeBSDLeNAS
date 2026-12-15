# A/B updates on the USB key

## Principle

The image contains **two identical system slots** on first flash. Each slot
is a complete UFS partition (`/boot` + `mfsroot.gz` + `mdlocal.uzip` +
`VERSION`). The GPT attribute **`bootme`** designates the active slot; it is honored
by `gptboot` (BIOS, p2) and by `gptboot.efi` (UEFI, in p1 which chainloads
`/boot/loader.efi` from the active slot).

| Partition | Label | Size | Role |
|---|---|---:|---|
| p1 | `efi` | 64 MB | FAT16 ESP: `EFI/BOOT/BOOTX64.EFI` = `gptboot.efi` |
| p2 | `nasboot` | 64 KB | BIOS bootcode (`pmbr` + `gptboot`) |
| p3 | `nasos_a` | 640 MB | system slot A |
| p4 | `nasos_b` | 640 MB | system slot B |
| p5 | `nascfg` | 128 MB | `config.json` (shared by both slots) |

Full image: 1.5 GB (~1.18 GB payload in the partitions, the rest is
margin/alignment) → fits on a **2 GB** key with ~500 MB free.
Each slot uses ~402 MB out of 640 MB in 15.2 (~240 MB margin).

**Initial flash**: write the full `*.img` image (1.5 GB) to the key (2 GB or
larger); both slots then contain the current version and `bootme` is on
A. Subsequent updates never reflash the key.

`nas-local` detects the active slot via `bootme` (`gpart list`), mounts
`/dev/gpt/nasos_<a|b>` on `/var/nasos`, `/boot` as a nullfs, and
`mdlocal.uzip` on `/usr/local`. The RAM root is rebuilt on every boot:
nothing else is modified by an update.

## Version and publication

The version is `<base system>-<FLNAS revision>`: `15.2-RELEASE-1` (pkgbase
base `15.2`, `VERSION` revision=1). Bump `VERSION` at every release
(base system patch or security fix for exposed ports). The CI only builds
the image on a **tag** equal to that version and publishes the generic
Forgejo Package `FreeBSDLeNAS/<version>` (full image, update, sha256). See
`ci/README.md`.

## Build outputs

`make -C build all` produces:

- `work/FreeBSDLeNAS-<version>-<arch>-pkgbase.img`: full image to flash
  (both slots contain the current version, `bootme` on A);
- `work/FreeBSDLeNAS-<version>-<arch>-pkgbase-slot.ufs.gz`: **update image**
  (UFS image of one slot, 640 MB uncompressed, ~283 MB compressed in 15.2);
- `...-slot.ufs.gz.sha256`: checksum verified by `nasctl slot-update`;
- the same files (plus the full image's `.sha256`) are published in the
  **Forgejo Package** `FreeBSDLeNAS/<version>` on release tag.

## Updating

Copy the update image and its `.sha256` to the pool (SMB, scp, etc.), then:

```sh
nasctl slot-status
# active slot: a (bootme)
#   * a : /dev/gpt/nasos_a (index 3, da0) VERSION 15.2-RELEASE-1
#     b : /dev/gpt/nasos_b (index 4, da0) VERSION 15.2-RELEASE-1

nasctl slot-update /mnt/tank/data/FreeBSDLeNAS-<version>-amd64-pkgbase-slot.ufs.gz --activate
# writes to the inactive slot, verifies sha256 + VERSION + slot files,
# then switches bootme to the new slot
reboot
```

Without `--activate`, the image is only written and verified on the
inactive slot; you then choose with:

```sh
nasctl slot-switch b     # or a
reboot
```

## Rollback

The previous slot is never overwritten as long as you do not write to it:

```sh
nasctl slot-rollback     # switches bootme to the other slot
reboot
```

Rollback is instantaneous (no copying) as long as the original slot is
intact.

## UI / API

- Page **Administration → A/B updates** (`/system/slots`): slot status,
  `Boot on a/b`, `Rollback`, write form from a path under `/mnt` with
  optional activation.
- API: `GET /api/v1/system/slots`, `POST .../switch`, `.../rollback`,
  `.../update` (see `docs/API.md`).

## GPT and keys larger than the image

The image is 1.5 GB; a 2 GB key (or a 2 GB Proxmox disk) is larger.
The secondary GPT header is then no longer at the end of the medium and
`gpart` marks the table `[CORRUPT]` when reading: `nasctl slot-switch` /
`slot-rollback` / `slot-update --activate` automatically call
`gpart recover <disk>` online before modifying `bootme`. No manual
intervention is needed.

## Validated on Proxmox (2026-12-15)

- BIOS and UEFI boot on slot A (`/dev/gpt/nasos_a` mounted);
- BIOS: `slot-switch b` → reboot → boot on `nasos_b`; `slot-switch a` →
  reboot → `nasos_a`;
- UEFI: `slot-update ... --activate` (old marker in B overwritten, VERSION
  verified, 671 088 640 bytes written) → reboot on `nasos_b`, pool mounted;
  `slot-rollback` → reboot on `nasos_a`.
