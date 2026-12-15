# Functional scope — FreeBSDLeNAS

Reference document based on the configuration backup of a production XigmaNAS
appliance (`nas-prod`, domain `example.lan`, config version 53, 2026-12-12).
**No secrets from the backup are reproduced here** (passwords, hashes, TLS
keys, e-mail credentials and tokens are deliberately excluded).

> Current status and remaining gaps as of 2026-12-15:
> [`PROD-GAP.md`](PROD-GAP.md). This document describes the original scope;
> statuses were updated after validating the **FreeBSD 15.2** image on Proxmox
> in BIOS and UEFI mode (pools, SMB/NFS, jails, Garage, dataset mounts, A/B
> slots, update/rollback, Forgejo Package).

## Legend

| Status | Meaning |
|---|---|
| ✅ **Now** | implemented in the current code (validated or to be revalidated in a VM) |
| 🟡 **MVP** | first-release target, to finish/validate |
| 🔵 **Target** | planned after the MVP on the host |
| 🟥 **Jail** | outside the host: carried by a Bastille jail |
| ⚪ **Out of scope** | not planned for v1 |

## 1. Production XigmaNAS inventory

- **System**: FreeBSD 15.1, hostname `nas-prod`, domain `example.lan`, NTP,
  HTTPS, e-mail, daily reports, SMART, UPS, PF firewall, mDNS/zeroconf.
- **Storage**: multiple disks arranged in mirrored pools (SSD and HDD, e.g.
  `ssdpool` and `datapool`) + USB boot drive.
- **ZFS**: two mirrored pools (`ssdpool`, `datapool`), a set of datasets,
  2 daily auto-snapshots (30-day and 1-week retention), lz4/off compression,
  atime off/on, xattr and ACLs.
- **Shares**: 2 SMB shares (e.g. `media`, `documents`); 9 NFS exports (`/32`
  clients and one `/24` subnet, `mapall` to the user or root).
- **Active host services**: SSH, SMB, NFS, MiniDLNA, Transmission, smartd,
  syslog, reports, UPS, firewall, mDNS.
- **Jails/extensions**: Bastille (jails such as `media` and `backup`),
  OneButtonInstaller, services inside jails (Nextcloud, Syncthing, Plex, MySQL,
  etc.).
- **Automation**: ZFS health cron and ACME renewal.

## 2. Scope matrix

### 2.1 System / boot / networking

| XigmaNAS feature | Now | MVP | Target | Out of scope / jail |
|---|---|---|---|---|
| USB boot BIOS + UEFI | ✅ BIOS and UEFI/OVMF validated (15.2) | ✅ | 🔵 custom loader rebuild if mfsroot >48 MB | — |
| RAM root (`mfsroot.gz`) | ✅ RAM root + `/usr/local` uzip + `/boot` nullfs | ✅ | 🔵 root = uzip | — |
| A/B update | ✅ `nasos_a`/`nasos_b`, `bootme`, `slot-update/switch/rollback` | ✅ | 🔵 automated initial flash | — |
| Monolithic config | ✅ JSON + `cfg-write` + `.prev` | ✅ UI setup/revert/download | 🔵 `schema_version` migrations | — |
| DHCP on first boot | ✅ applied in `nas-config` | 🟡 lab validation | — | — |
| IPv4 DHCP / static | ✅ `/network` menu, immediate apply, rc/pf generation | 🟡 lab validation | 🔵 VLAN/LAG | — |
| IPv6 SLAAC / static | ✅ `/network` menu, rtsold, routes, ICMPv6 pf | 🟡 IPv6 lab validation | 🔵 DHCPv6 | — |
| DNS | ✅ IPv4/IPv6 list, automatic DHCP or explicit | 🟡 validation | 🔵 local DNS | — |
| NTP / timezone | ✅ timezone + DNS rendered | 🟡 NTP | 🔵 custom NTP servers | — |
| Recovery console | ✅ IP banner / static IP help | 🟡 network console menu | 🔵 full menu | — |
| E-mail reports | — | — | 🔵 host monitoring | 🟥 monitoring jail |
| UPS | — | — | 🔵 clean shutdown | 🟥 nut jail |
| XigmaNAS PHP WebGUI | — | — | — | ⚪ replaced by Go UI |

### 2.2 Disks / ZFS

| Feature | Now | MVP | Target | Out of scope / jail |
|---|---|---|---|---|
| Disk list + GPT label | ✅ `/api/v1/disks` | 🟡 disks UX | — | — |
| SMART / temperature | ✅ display + `nasctl smart-check` + `smartd` + webhook | 🟡 real-disk tests | 🔵 e-mail notifications | 🟥 smartd jail |
| Pool creation | ✅ STRIPE/MIRROR/RAID-Z1/2/3 | 🟡 UX validation | 🔵 cache/log/spare | — |
| Import existing pool | ✅ `zpool import -o cachefile=none` | 🟡 UX validation | 🔵 assisted rename/altroot | — |
| Multiple pools | ✅ `storage.pools` | 🟡 | — | — |
| Status / capacity / health | ✅ dashboard + status | 🟡 | 🔵 I/O stats | — |
| Scrub | ✅ API + UI | 🟡 scheduling | 🔵 scheduler | — |
| Offline / online / clear | ✅ API + UI | 🟡 | — | — |
| Disk replacement | ✅ API + UI | 🟡 assisted | 🔵 wizard | — |
| Attach / detach / add / remove | ✅ API | 🟡 dedicated UI | — | — |
| Pool export | ✅ API + UI | 🟡 confirmation docs | — | — |
| Dataset create/delete | ✅ real ZFS + config | 🟡 | — | — |
| Dataset properties | ✅ compression/quota/readonly/mountpoint | 🟡 UI validation | 🔵 NFSv4 ACLs, reservation, copies | — |
| Snapshots | ✅ create/delete/rollback/clone | ✅ | 🔵 per-jail policy | — |
| Auto-snapshots | ✅ `dataset.snapshot` + `nasctl snapshots-auto` (retention) | ✅ | 🔵 usage-based scheduling | 🟥 possible jail |
| zvol volumes | ✅ create/delete | 🟡 UI validation | 🔵 native iSCSI | — |
| ZFS replication | — | — | 🔵 send/receive | 🟥 backup jail |
| Dedup | — | — | — | ⚪ disabled by default (memory bomb) |

### 2.3 File sharing

| Feature | Now | MVP | Target | Out of scope / jail |
|---|---|---|---|---|
| SSH / SFTP | ✅ SSH; basic SFTP chroot | 🟡 SFTP validation | 🔵 key management | — |
| SMB / CIFS | ✅ global panel + full shares (`smb.conf` generated, ZFS ACL, recycle, Apple/Time Machine, shadow_copy2, auxiliary options) | 🟡 Windows/macOS client validation | 🔵 AD/LDAP, printing | — |
| NFSv3 | ✅ exports + `mapall` to be extended | 🟡 client validation | 🔵 NFSv4/ACL | — |
| Users/groups | ✅ `/accounts`, stable UID/GID, SMB/SFTP/NFS, `accounts-apply` | ✅ | 🔵 AD/LDAP | 🟥 directory jail |
| FTP / FTPS | — | — | — | 🟥 FTP jail |
| AFP / Time Machine | — | — | — | 🟥 Netatalk jail |
| RSYNC | — | — | — | 🟥 rsync jail |
| WebDAV | — | — | — | 🟥 web jail |

### 2.4 Jail management (host)

| Feature | Now | MVP | Target | Out of scope / jail |
|---|---|---|---|---|
| Bastille | ✅ init wizard, config, releases, networking, jails, templates, web console | ✅ | 🔵 migration/export | — |
| Bastille state on data | ✅ `bastille.conf`, releases, templates, jails, logs under `<pool>/jails/bastille` | 🟡 per-jail quotas | 🔵 tooling for backup/restore | — |
| Jail networking | ✅ loopback, shared, VNET (existing bridge) | 🟡 automatic NAT/PF | 🔵 VLAN | — |
| Lifecycle | ✅ create/start/stop/restart/destroy | 🟡 advanced templates | 🔵 clone/migrate | — |
| Templates | ✅ BastilleBSD catalog, custom Git, arguments, one-click deploy | 🟡 real-template validation | 🔵 scheduled updates | — |

### 2.5 Application services (carried by Bastille jails)

| Production service | v1 status | Target |
|---|---|---|
| Nextcloud | 🟥 Bastille jail | dedicated template |
| Transmission | 🟥 Bastille jail | dedicated template |
| MiniDLNA | 🟥 Bastille jail | dedicated template |
| Plex | 🟥 Bastille jail | dedicated template |
| Syncthing | 🟥 Bastille jail | dedicated template |
| Kopia / backups | 🟥 Bastille jail | dedicated template |
| MySQL / databases | 🟥 Bastille jail | dedicated template |
| ACME / certificates | 🟥 Bastille jail | dedicated template |
| OneButtonInstaller | ⚪ XigmaNAS PHP extension | 🟥 application equivalent in a jail |
| Web server / reverse proxy | 🟥 Bastille jail | dedicated template |
| Download client / indexing | 🟥 Bastille jail | to be qualified |

### 2.6 System services / monitoring

| Feature | Now | MVP | Target | Out of scope / jail |
|---|---|---|---|---|
| System dashboard | ✅ CPU/RAM/swap/pools | 🟡 | 🔵 history | — |
| PF firewall | ✅ generated rules | 🟡 rules UI | 🔵 advanced UI | — |
| Logs | ✅ `storage.log_dataset` mounted on `/var/log` + `syslogd` | ✅ | 🔵 logs UI, dedicated logging jail | 🟥 logging jail |
| Reports / cron | ✅ `system.cron[]` + `/system/cron` | ✅ | 🔵 e-mail reports | 🟥 monitoring jail |
| RRDtool / graphs | — | — | — | 🟥 monitoring jail |
| SNMP | — | — | — | 🟥 monitoring jail |
| Dynamic DNS | — | — | — | 🟥 network jail |
| LDAP / AD | — | — | — | 🟥 directory jail |
| LCDproc | — | — | — | ⚪ not planned |
| TFTP | — | — | — | 🟥 network jail |
| UPnP / WSDD | — | — | — | 🟥 network jail |
| VirtualBox | — | — | — | ⚪ not planned |

### 2.7 iSCSI / virtualization

| Feature | Now | MVP | Target | Out of scope / jail |
|---|---|---|---|---|
| Native iSCSI target | ✅ `ctld` + `ctl.conf`, UI/API `/shares/iscsi` | 🟡 real client test | 🔵 multiple portals/auth | — |
| zvol for iSCSI | ✅ zvol creation + UI association | ✅ | 🔵 | — |
| bhyve / VMs | ✅ vm-bhyve: config/UI/API on dataset, autostart | 🟡 guest boot not validated (no nested VT-x) | 🔵 bhyve web console | — |
| HAST / clustering | — | — | — | ⚪ out of v1 |

## 3. What is actually managed today

1. **Boot**: BIOS and UEFI, RAM root, A/B slots (`bootme`), RO JSON config,
   DHCP, console banner.
2. **API/UI**: dashboard, admin setup, config, pools/datasets/snapshots/zvols,
   networking, accounts, SMB/NFS/iSCSI shares, cron, SMART, real time.
3. **ZFS**: disk detection, multi-pool create/import, status, scrub,
   offline/online/clear, replace/attach/detach/add/export, auto-snapshots.
4. **Persistence**: pools and datasets declared in `storage.pools`, re-imported
   and remounted at boot through `nas_zfs`.
5. **Shares**: SMB and NFS generated from config, persistence across boot,
   clients tested from other hosts; iSCSI generated.
6. **Bastille/VM**: Bastille on the data pool (templates, Garage, web console),
   vm-bhyve (config/API/UI; guest not validated).
7. **Update**: A/B `nasctl slot-update/switch/rollback`, UI/API, update image
   + Forgejo Package on tag (`15.2-RELEASE-1`).
8. **Security**: HTTPS, self-signed certificate, admin hash, confirmations for
   destructive actions, audit log.

## 4. What is missing for the MVP

- Additional **real client** validation: Windows/macOS SMB, Time Machine,
  iSCSI.
- Automated initial flash (`flash.sh`), currently writing the full image.
- Automated boot/reboot non-regression tests in CI (`deploy-test` opt-in).
- E-mail notifications, UPS/NUT, ACME, mDNS, ZFS replication.
- Dedicated logging jail (the persistent log dataset is in place).

## 5. Post-MVP targets (FreeBSDLeNAS host)

- Custom EFI loader if `mfsroot.gz` exceeds `EFI_STAGING_SIZE`.
- Root = uzip, ARC and tmpfs limits.
- Per-jail snapshots, ZFS replication, NFSv4 ACLs.
- Complete UI for iSCSI targets (portals, auth, LUN mapping).
- Monitoring, alerts and reports.
- Fine-grained ZFS property management (reservation, copies, cache, sync).
- Multi-base FreeBSD if needed (not in v1).

## 6. What will **never** be on the host

Everything application-level or heavyweight runs in **Bastille jails** on the
pool: Nextcloud, Transmission, MiniDLNA, Plex, Syncthing, Kopia, MySQL, ACME,
web servers/reverse proxies, FTP, AFP, RSYNC, monitoring, directory services,
etc.

The host keeps only: **ssh/SFTP, NFS, SMB, iSCSI, firewall, ZFS and the admin
UI**.

## 7. XigmaNAS → FreeBSDLeNAS mapping (secret-free example)

| XigmaNAS | FreeBSDLeNAS |
|---|---|
| `system.hostname/domain` | `system.hostname/domain` |
| `interfaces.lan.ipaddr/subnet` | `network.interface` + `network.ipv4` (`CIDR`) |
| `zfs.pools.pool.name` | `storage.pools[].name` |
| `zfs.vdevices.vdevice.type/device` | `storage.pools[].vdevs[].type/disks` |
| `zfs.datasets.dataset.name/pool` | `storage.pools[].datasets[].name` |
| compression / quota / readonly | `storage.pools[].datasets[].compression/quota/readonly` |
| `samba.share.name/path` | `services.smb.shares[]` |
| `nfsd.export.param.path/network/mapall` | `services.nfs.exports[]` (+ `mapall` to be extended) |
| `rc.param` extensions | `jails.entries[]` (Bastille templates) |
| `cron.job` | system scripts or dedicated jail |

## 8. Identified gaps and risks

- The XigmaNAS config contains **plaintext or base64 secrets**: no automatic
  import may copy them without encryption.
- Production pools use **GPT partitions on HDDs** and whole disks on SSDs: our
  creation supports both cases, but import must preserve existing labels.
- NFS `mapall`, SMB `guestonly`, ACLs, shadow copy and `vfs_fruit` are **not
  yet modeled** in `config.json`.
- XigmaNAS PHP extensions are not migratable: they must be rewritten or
  replaced by jails.
- Production UID/GID values must be preserved to avoid permission regressions
  on existing data.
