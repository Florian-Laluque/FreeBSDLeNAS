# Gap versus production XigmaNAS — status as of 2026-12-15

Comparison between the production appliance `nas-prod` (described in
[`PERIMETRE.md`](PERIMETRE.md)) and the **FreeBSD 15.2** `pkgbase` image
validated on Proxmox (BIOS and UEFI, A/B slots, update and rollback). Serves
as a migration roadmap.

## 1. Covered and validated on the pkgbase image

| Area | Status |
|---|---|
| BIOS + UEFI boot | validated on Proxmox/KVM, reboot included, 15.2 (`uname -r` = `15.2-RELEASE`) |
| RAM root, `/usr/local` and `/boot` outside RAM | `mfsroot.gz` ~44 MB, `/usr/local` uzip ~184 MB, `/boot` nullfs from the active slot |
| A/B slots (`nasos_a`/`nasos_b`, `bootme`) | validated in BIOS and UEFI: switch, `slot-update --activate`, rollback |
| Releases and Forgejo Packages | version `15.2-RELEASE-1`, Package `FreeBSDLeNAS/15.2-RELEASE-1` published on tag |
| Read-only monolithic config (`/conf`), `cfg-write` | validated |
| IPv4 static/DHCP networking, DNS, pf | validated (including hot reload) |
| ZFS pools, datasets, snapshots, zvols | pool created through preview/execute |
| Disks: detection, classification, fingerprint, token | validated (`file -s` + magic) |
| SMB | share written to from another VM |
| NFSv3 | export mounted from the runner, write OK |
| Local accounts (UID/GID, SMB, SFTP) | validated |
| iSCSI (`ctld`, `ctl.conf`) | generated and started; no client test |
| Bastille | bootstrap, sample jails, autostart, `bastille cmd` |
| Garage template | deployed, S3 `:3900` responds (403 without auth) |
| Mounting a dataset inside a jail (Kopia) | `bastille mount ... nullfs ro`, persistent across reboot |
| HTTPS UI + login, API, MCP | validated |
| Per-jail web console (phase 1) | validated |

## 2. Production jails

### 2.1 `backup` — backups (Kopia)

What already works:

- the jail runs and can see the data: `bastille mount testjail
  /mnt/tank/data /data nullfs ro 0 0` adds an entry to `fstab`, applied at
  startup; validated inside the jail (`/data` read-only) **and after reboot**;
- the backup pool can be a dedicated dataset (`tank/backup`);
- ZFS snapshots are available through the API.

What is missing:

| Gap | Impact | Priority |
|---|---|---|
| ~~Jail mounts not managed by the UI/API~~ | **done**: `jails.entries[].mounts` + UI/API | ~~high~~ |
| ~~Scheduling (cron) missing from the UI~~ | **done**: `system.cron[]` + `/system/cron` | ~~high~~ |
| ~~Auto-snapshots + retention~~ | **done**: `dataset.snapshot` + `nasctl snapshots-auto` | ~~high~~ |
| Documented restore test | backup not proven | high |
| Failure notifications | silent failure | medium |
| Dedicated Kopia template | manual install inside the jail | medium |

Recommended pattern for production: take a ZFS snapshot of the data dataset,
mount `tank/data/.zfs/snapshot/<snap>` **read-only** inside the backup jail,
then run `kopia snapshot create`. This requires `snapdir=visible` and
scheduling to be in place.

### 2.2 `garage` — S3

- Embedded template `www/garage`: deployed on the pkgbase image, `garage` 2.4.1,
  S3 on `192.0.2.16:3900`, credentials in
  `/var/db/garage/.nas-s3-credentials` (0600).
- pf: the S3 port is opened via `network.pf_extra`
  (`pass in proto tcp to port 3900`), applied **at runtime**.
- Missing: bucket/key management in the UI (deliberately outside MCP), Garage
  dataset backup (snapshots), capacity monitoring.

### 2.3 `packaging` — packaging project (empty jail)

Created on 2026-12-13 on the test VM: **empty** Bastille jail, release
15.1-RELEASE (at creation time), `192.0.2.15`, autostart, no application
installed.
It serves as a sandbox for the packaging project (packaging tools inside the
jail, mounting a source dataset, publishing a port). To be treated as a
separate project: the jail exists, nothing else is provisioned.

## 3. Production features still missing from the host

Ordered by migration impact:

| Production feature | FreeBSDLeNAS status | Current workaround |
|---|---|---|
| ZFS auto-snapshots + retention (30 d / 1 week) | **done**: `dataset.snapshot` + `nasctl snapshots-auto` (decision 60) | — |
| Cron / scheduled tasks in the UI | **done**: `system.cron[]`, `/etc/cron.d/nas`, `/system/cron` | — |
| Persistent logs | **done**: `storage.log_dataset` dataset mounted on `/var/log`, `syslogd` active | dedicated logging jail later |
| SMART alerts | **done**: `nasctl smart-check`, `/system/smart`, webhook (decision 61) | — |
| E-mail reports / notifications | **absent** | — |
| UPS / NUT | **absent** | — |
| NTP client (servers) | timezone only | — |
| ACME / TLS renewal | self-signed certificate | — |
| mDNS / zeroconf | **absent** | — |
| ZFS replication (`send`/`receive`) | **absent** | kopia in a jail |
| NFS: explicit `mapall`, NFSv4/ACL | free-form options + validated NFSv3 | — |
| SMB: Windows/macOS validation, Time Machine | modeled, not client-tested | — |
| iSCSI: target/portal/auth UI | **done**: `/shares/iscsi`, API, LUN validated | multiple auth/portals to come |
| Per-jail dataset mounts | **done**: `jails.entries[].mounts` + API/UI (decision 60) | — |
| Jail backup/restore | snapshots of the `tank/jails` dataset via auto policy | restore doc below |
| Image update | **done**: A/B slots, `nasctl slot-update/switch/rollback`, UI `/system/slots`, API `/api/v1/system/slots*`; Forgejo Package on tag | initial flash still manual (full image) |
| Recovery console menu | IP banner only | SSH |
| Per-jail quotas/snapshots | **absent** | — |
| Monitoring (RRD, SNMP, history) | **absent** | — |

Assumed out of scope: AD/LDAP, FTP/AFP, WebDAV, VirtualBox, HAST, PHP.

## 4. Robustness / CI gaps

- `mfsroot.gz` 15.2 is ~44 MB (42 MiB) against a 48 MB EFI limit: small margin
  (~4 MB). Any package added to the root must be monitored (otherwise rebuild
  the loader, decision 17).
- Proxmox deployment remains manual by default: `deploy-test` in CI is
  opt-in (`ENABLE_DEPLOY_TEST=true`) and the runner's SOPS secrets allow it to
  be enabled. The 15.2/A/B validation was performed with the BIOS and UEFI
  test VMs on `proxmox-node`.
- Poudriere chain removed from the repo and runner (decision 67); 15.2 base via
  `FreeBSD:15:amd64/base_release_2` (decision 70). The runner remains on 15.1-p8
  (host tools only) with no impact on the 15.2 pkgbase packages.
- `build/scripts/flash.sh` remains a guard: initial flash is done by writing
  the full image (1.5 GB) to the USB stick; updates go through the inactive
  slot and never write `nascfg`.
- `config.json` migrations: `schema_version` > 1 rejected, no migration.
- A share directory must be made writable manually (`chown`); the UI does not
  touch permissions.

## 5. Next steps

1. ~~Jail mounts in `config.json` + UI~~ — done (decision 60).
2. ~~Auto-snapshots + retention~~ — done (decision 60).
3. ~~Cron scheduler UI~~ — done (decision 60).
4. ~~Persistent logs on the pool~~ — done via `storage.log_dataset`;
   dedicated logging jail remains a target.
5. ~~Jail backups~~ — snapshot policy on `tank/jails`; restore documented
   below.
6. ~~SMART/alerts~~ — done (periodic check + webhook); e-mail notifications
   still to do.
7. **Client validation**: Windows/macOS for SMB, Time Machine, iSCSI.
8. **CI**: enable `deploy-test` with SOPS on the runner (tag + opt-in) or an
   automated QEMU harness.
9. **Initial flash**: finish `build/scripts/flash.sh` to write the full A/B
   image to a USB stick while checking GPT labels.
10. **Operations**: dedicated logging jail (today `storage.log_dataset` dataset
    on `/var/log`), hardware validation with a 2 GB USB stick and real disks,
    e-mail notifications.

### Restoring a jail

```sh
bastille stop backup
zfs list -t snapshot tank/jails/bastille/jails/backup
zfs rollback tank/jails/bastille/jails/backup@auto-20261213-0200
bastille start backup
```

To start from a copy without touching the original: `zfs clone <snap>
tank/jails/bastille/jails/restore`, then `bastille mount`/edit the `fstab` and
start it. `nas-mounts` mounts are kept in the jail dataset.

Reminder: production keeps its UID/GID values and dataset layout; migration is
done by **importing** existing pools, never by formatting.
