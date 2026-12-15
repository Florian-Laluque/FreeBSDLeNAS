# Action plan — MVP status

## MVP scope

A USB stick that:

1. boots in **BIOS and UEFI** mode; `gptboot`/`gptboot.efi` follow the GPT
   `bootme` attribute and load the active slot (`nasos_a`/`nasos_b`), which
   decompresses `mfsroot.gz` into `md(4)`;
2. mounts `gpt/nascfg` (p5) **read-only** on `/conf` and reads
   `config.json`;
3. imports the ZFS pools declared in the config by scanning (`cachefile=none`),
   with no pool name baked into the image;
4. generates the service files in RAM and starts ssh/SFTP, NFS, SMB, iSCSI,
   Bastille, vm-bhyve and the UI;
5. exposes an HTTPS/HTMX UI (and the equivalent `/api/v1` API) for status,
   configuration, shares, jails, A/B slots, `Revert` and
   `Download configuration`;
6. updates through **A/B slots**: writes the inactive slot
   (`nasctl slot-update`), flips `bootme`, and supports rollback; the `nascfg`
   config is shared and is never touched by an update.

Out of MVP scope: HAST, clustering, multi-base, config backup on the pool,
default swap. Since then, the following entered scope: bhyve/vm-bhyve
(decision 66), A/B and update/rollback (decision 68), versioned releases and
Forgejo Packages (decision 69), and the move to FreeBSD 15.2 (decision 70).

## Non-negotiable principles (see `AGENTS.md`)

- synchronous build: one step = one runner step, **never** background;
- rootfs **wiped** before creating the image;
- packages installed directly from the official signed pkgbase/ports
  repositories (poudriere and manifest removed, decision 67);
- no generated files committed (`work/`, `ui/nasctl`, images);
- `/conf` never RW during normal operation;
- no generated file (`smb4.conf`, `exports`, …) edited by hand;
- GPT labels only, never partition numbers (`nasos_a`, `nasos_b`,
  `nascfg`, `efi`, `nasboot`).

---

## Status by phase

### Phase 0 — Project skeleton ✅

`build/`, `overlay/`, `ui/`, `ci/`, `test/`, `docs/` tree; build scripts;
`rc.conf`/`loader.conf`/`pf.conf` overlay and `rc.d` scripts; `nasctl` binary;
Go tests.

### Phase 1 — Configuration and `apply-config` ✅

- [x] Go tests: `Load`, `Validate`, rendering of all service files,
      `enable=false` cases, SFTP, `schema_version`, UID/GID.
- [x] `sshd_config` with a `Match Group <sftp_group>` block + `ChrootDirectory`.
- [x] pf rules for NFS (111/2049 TCP+UDP, mountd 875 TCP+UDP), `pfctl -e -f`
      fallback.
- [x] Local accounts with stable UID/GID (`nas-accounts.conf`,
      `nasctl accounts-apply`), forced SMB group.
- [x] `schema_version` (1; other values rejected until a migration exists).
- [x] `_comment` keys ignored by `apply-config`.

### Phase 2 — Bootable image and update ✅

- [x] pkgbase read-only image: RAM root (`mfsroot.gz`), `/usr/local` in
      `mdlocal.uzip`, `/boot` nullfs-mounted from the active slot, `/conf` RO.
- [x] Single chain `make -C build all` (UI + rootfs + GPT A/B image + update
      image + sha256), base **FreeBSD 15.2** (`base_release_2`).
- [x] **BIOS and UEFI** boot validated on Proxmox, without
      `panic: error reading '/mfsroot'`.
- [x] `zpool set cachefile=none`, import by scan, datasets mounted under `/mnt`.
- [x] A/B slots: `nasctl slot-status|slot-update [--activate]|slot-switch|
      slot-rollback`, API `/api/v1/system/slots*`, UI `/system/slots`.
      Validated in BIOS and UEFI (inactive-slot update + rollback).
- [x] Automatic `gpart recover` when the medium is larger than the image.
- [x] Version `<pkgbase base>-<VERSION>` (`15.2-RELEASE-1`), CI tag and
      generic Forgejo Package published (full image + update + sha256).
- [ ] Finish `build/scripts/flash.sh` (initial flash of the full image to the
      USB stick; currently still a non-operational guard).
- [ ] Automate BIOS + UEFI boot testing in CI (`ENABLE_DEPLOY_TEST=true`,
      currently opt-in and BIOS VM only).

### Phase 3 — Core services on the host ✅

- [x] Order `nas_local` → `nas_zfs` → `nas_config` before services.
- [x] SSH/SFTP (`internal-sftp`, host keys in `/conf/ssh`, chroot).
- [x] NFSv3 (CIDR translated to `-network/-mask`, `reloadNFS`), SMB (`tdbsam`
      and secrets in `/conf/samba`), iSCSI (`ctl.conf`, zvols), pf.
- [x] Identical UID/GID for SMB, NFS and SFTP.
- [x] Real SMB and NFS clients tested from other hosts.

### Phase 4 — Bastille, jails and logs 🟡

- [x] Bastille entirely on the data pool (`storage.jails_dataset` +
      `jails.prefix`), `nasctl bastille-start/sync`, in-memory jobs.
- [x] Releases, templates (BastilleBSD catalog, custom Git, embedded Garage),
      networking, lifecycle, per-jail web console (phase 1).
- [x] Dataset mounts inside jails (`jails.entries[].mounts`, RO nullfs)
      and API/UI.
- [x] Persistent logs via `storage.log_dataset` mounted on `/var/log` and
      `syslogd` started after the mount.
- [ ] Dedicated logging jail (the log dataset is sufficient for now).
- [ ] iSCSI and Windows/macOS/Time Machine SMB client validation.
- [ ] Dedicated Kopia template and full restore test.

### Phase 5 — Administration UI ✅

- [x] Self-signed HTTPS, PBKDF2-SHA256 admin session, rate limiting,
      `Origin`/`Sec-Fetch-Site` checks.
- [x] Global navigation (Operations / Storage / Administration), responsive.
- [x] Dashboard, network (DHCP/static, IPv6 SLAAC/static, DNS), accounts,
      complete storage (disks, pools, datasets, snapshots, volumes,
      import/detection), SMART + smartd, cron, snapshot scheduling.
- [x] SMB/NFS shares, iSCSI targets, directory browser.
- [x] Bastille (wizard, configuration, networking, releases, jails, templates,
      console) and vm-bhyve VMs (config persisted, guest boot not validated).
- [x] System configuration, download, `Revert`, `Download configuration`.
- [x] Versioned `/api/v1` API, OpenAPI 3.0 (`docs/openapi.yaml`, Swagger UI),
      stdio MCP (`nas-mcp`, 28 curated tools, `--read-only`).
- [x] Destructive actions: preview/execute with token, `confirm`, disk
      fingerprint and audit log `/var/log/nas-audit.log`.

### Phase 6 — Hardening and MVP release 🟡

- [x] Manual end-to-end tests in VMs (boot, config, services, reboot, A/B,
      update/rollback).
- [x] Documentation: README, AGENTS, UPDATE, BUILD-PKGBASE, API/OpenAPI, MCP,
      ZFS, PERIMETRE, PROD-GAP, ci/README, test/tofu/README.
- [x] Forgejo CI: synchronous steps, FreeBSD 15 runner with `doas`, build and
      tests on push to master, image + Package on tag.
- [x] Forgejo Package `FreeBSDLeNAS/15.2-RELEASE-1` published.
- [ ] Automated initial flash (`flash.sh`) and end-to-end documented
      restore/upgrade (A/B rollback is documented and validated).
- [ ] `deploy-test` successfully enabled in CI (SOPS already planned).
- [ ] Hardware validation on a real 2 GB USB stick and real disks.

## Reference test plan

Principle: **no configuration on first boot** is not an error.
The appliance boots with DHCP, **only `sshd` and the UI** are running, and no
ZFS pool is imported even if one exists. The admin then declares pools,
datasets and services in the UI; everything is replayed at boot. Console menu
postponed until after the MVP.

### Test 1 — first boot without config ✅

- [x] Boot without `/conf/config.json`; DHCP on all interfaces.
- [x] SSH reachable, HTTPS UI reachable, `/setup` page asks for the password.
- [x] Hash written via `cfg-write`; `/conf` goes back to RO.
- [x] No NFS/SMB/iSCSI/Bastille service active, `zpool list` empty.

### Test 2 — persistent ZFS pools ✅

- [x] Pool creation via preview/execute (e.g. `tank`), datasets under `/mnt`.
- [x] `storage.pools` in `config.json`; reboot → pool re-imported, dataset mounted.
- [x] File written before reboot is readable again afterwards.

### Test 3 — Samba share ✅

- [x] Share created from the UI; `smbd`/`nmbd` active, ports 139/445.
- [x] Write from another VM (`smbclient`), correct owner.
- [x] Reboot, share still present.

### Test 4 — NFS share ✅

- [x] Export created on the same dataset; `/etc/exports` and `nfsd`/`mountd`.
- [x] NFSv3 mount from the runner, write/read-back, `showmount -e`.
- [x] Reboot, export still active.

### Test 5 — A/B slots and update ✅

- [x] BIOS and UEFI boot slot A (`bootme`).
- [x] BIOS: `slot-switch b` → reboot on `nasos_b`, return to A.
- [x] UEFI: `slot-update <slot.ufs.gz> --activate` to slot B, reboot on B,
      then `slot-rollback` → reboot on A.
- [x] Package `FreeBSDLeNAS/15.2-RELEASE-1` published by CI on tag.

### Overall criterion

No implicit state: everything that must survive a reboot lives in
`config.json`. Anything not present there is neither mounted nor started. An
update never modifies the active slot or the configuration.

## Decisions

All decisions are in `AGENTS.md` (1 to 70), including the Forgejo Actions
runner, official pkgbase (poudriere removed, decision 67), A/B slots
(decision 68), releases and Packages (decision 69), and the move to 15.2
(decision 70).

## Definition of done (MVP)

- [x] BIOS and UEFI boot validated in VMs.
- [x] RAM root, `/conf` RO, pools imported without `zpool.cache`.
- [x] Core services active and configurable from `config.json`.
- [x] Persistent logs on the pool (dedicated logging jail: future target).
- [x] HTTPS UI: status, configuration, Revert, Download.
- [x] A/B update/rollback validated; Package published.
- [ ] Automated initial flash to USB stick (currently writing the full image).
- [x] `go test ./...` and build scripts green in CI.
