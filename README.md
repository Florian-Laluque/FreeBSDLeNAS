# FreeBSDLeNAS

**FreeBSD Le NAS** — a small, immutable FreeBSD NAS appliance: the operating
system boots from a USB key into RAM, only a tight set of core services run on
the host, and everything else runs in Bastille jails on the ZFS data pool.

A single JSON configuration file on the boot key is the source of truth. The
system regenerates all service files from it on every boot.

![FreeBSDLeNAS dashboard](docs/images/dashboard.png)

## What it is

- **FreeBSD 15.2 pkgbase** minimal image, root filesystem in RAM (`mfsroot.gz`)
  and `/usr/local` in a read-only compressed image (`mdlocal.uzip`).
- **USB key with A/B system slots** (`nasos_a` / `nasos_b`): updates write the
  inactive slot, flip the GPT `bootme` flag, and roll back instantly if needed.
- **Boot in BIOS and UEFI** using `gptboot` / `gptboot.efi` from pkgbase.
- **Core host services**: SSH/SFTP, NFSv3, SMB/CIFS, iSCSI, firewall (pf), and
  the HTTPS admin UI/API.
- **Applications in jails**: Bastille on the data pool, release/template
  management (including a built-in Garage S3 template), web console per jail,
  and optional bhyve VMs through vm-bhyve.
- **Single source of truth**: `/conf/config.json` on the `nascfg` partition,
  written only through `cfg-write`; persistence is replayed at boot.
- **API-first administration**: a single Go binary (`nasctl`) serves the
  HTMX UI and `/api/v1`; an OpenAPI 3.0 specification and a curated MCP stdio
  server (`nas-mcp`) expose the same operations.
- **No poudriere**: the image is assembled from the official signed FreeBSD
  pkgbase repositories and ports packages.

### What it is not

- Not a fork of XigmaNAS: it keeps the embedded, monolithic-config spirit
  without PHP or the XigmaNAS web GUI.
- Not TrueNAS: no heavy middleware, Angular UI, or 1 GB base package.
- Not a hypervisor appliance: vm-bhyve is available, but guest execution is
  not validated on hosts without nested virtualization.

## Screenshots

The admin UI is available in **English and French** (use the `FR`/`EN` switch in the top bar or on the login page; the default follows the browser `Accept-Language`, falling back to English). The documentation is in English.

| Storage pools and datasets |
|---|
| ![Storage pools](docs/images/storage-pools.png) |

| SMB share configuration |
|---|
| ![SMB share](docs/images/smb-share.png) |

| Local accounts and groups |
|---|
| ![Accounts](docs/images/accounts.png) |

| A/B system slots and updates |
|---|
| ![A/B slots](docs/images/ab-slots.png) |

## Architecture

```text
USB key (active system slot, read-only)
  ├── /boot (kernel, modules, loader)       -> mounted via nullfs RO on /boot
  ├── mfsroot.gz                           -> decompressed into md(4) as /
  ├── mdlocal.uzip                         -> mounted RO on /usr/local
  └── VERSION
USB key (p5 nascfg)                        -> /conf RO; RW only via cfg-write
Data disks                                 -> ZFS pools imported by scan (cachefile=none)
                                             -> Bastille jails / vm-bhyve VMs
```

### Boot disk layout

| Partition | Label | Size | Role |
|---|---|---:|---|
| p1 | `efi` | 64 MB | FAT16 ESP, `EFI/BOOT/BOOTX64.EFI` = `gptboot.efi` |
| p2 | `nasboot` | 64 KB | BIOS bootcode (`pmbr` + `gptboot`) |
| p3 | `nasos_a` | 640 MB | system slot A |
| p4 | `nasos_b` | 640 MB | system slot B |
| p5 | `nascfg` | 128 MB | `config.json`, shared by both slots |

The active slot carries the GPT `bootme` attribute. Both slots contain a full
`/boot`, `mfsroot.gz`, `mdlocal.uzip`, and `VERSION`. The configuration
partition is never overwritten by an update.

## Requirements

- x86-64 machine with **BIOS or UEFI** boot.
- USB key of **2 GB or more** (full image is 1.5 GB; ~500 MB free margin).
- At least one disk for the ZFS data pool (imported or newly created from the UI).
- A network connection; first boot uses DHCP and exposes only SSH and the UI.

## Quick start

### 1. Download and flash

Download the latest release from
[GitHub Releases](https://github.com/Florian-Laluque/FreeBSDLeNAS/releases). Each release
provides:

- `FreeBSDLeNAS-<version>-amd64-pkgbase.img` — full installation image;
- `...img.sha256` — checksum;
- `FreeBSDLeNAS-<version>-amd64-pkgbase-slot.ufs.gz` — A/B update image;
- `...slot.ufs.gz.sha256` — checksum.

Verify the checksum, then write the full image to the USB key (this overwrites
the **whole** key):

```sh
[ "$(sha256 -q FreeBSDLeNAS-<version>-amd64-pkgbase.img)" = \
  "$(cat FreeBSDLeNAS-<version>-amd64-pkgbase.img.sha256)" ]
doas dd if=FreeBSDLeNAS-<version>-amd64-pkgbase.img of=/dev/da0 bs=1m conv=fsync
```

### 2. First boot and setup

Boot the machine from the key (BIOS or UEFI). On first boot:

- the host gets an IPv4 address over DHCP on all interfaces;
- only `sshd` and the admin UI are started;
- no ZFS pool is imported automatically.

Open `https://<nas-ip>:8181/`, accept the self-signed certificate, and follow
`/setup` to set the admin password. The password is stored as a
PBKDF2-SHA256 hash in `config.json`; the partition returns to read-only mode
immediately after writing.

SSH root access uses the key embedded in the image at build time
(`ROOT_SSH_PUB=/path/to/id_ed25519.pub`, default `$HOME/.ssh/id_rsa.pub`).

### 3. Storage, accounts, and shares

In the UI:

1. **Storage → Disks / Pools** — inspect and classify disks, import an existing
   pool, or create a new pool (STRIPE, MIRROR, RAID-Z1/2/3). Destructive
   operations require an explicit preview token, confirmation, and are audited.
2. **Storage → Datasets** — create datasets and configure compression, quotas,
   snapshots, and automatic snapshot retention.
3. **Administration → Accounts** — declare groups and users with stable
   UID/GID, optional SFTP and SMB access.
4. **Operations → SMB Shares / NFS Exports / iSCSI Targets** — expose datasets
   using the generated `smb.conf`, `/etc/exports`, and `ctl.conf`.

Every change is persisted to `config.json` through `cfg-write`, then applied
immediately (`apply-config`).

### 4. Bastille jails and templates

Configure Bastille on a dataset of the data pool (**Administration → Bastille**
or the setup wizard). From **Bastille → Templates** you can deploy
`BastilleBSD/templates`, a custom Git template repository, or the built-in
**Garage** S3 template. Each jail has a browser console (xterm.js over
WebSocket) with a single-use ticket, session binding, and audit logging.

### 5. A/B updates and rollback

Copy the update image and its `.sha256` file to the data pool, then:

```sh
nasctl slot-status
nasctl slot-update /mnt/tank/data/FreeBSDLeNAS-<version>-amd64-pkgbase-slot.ufs.gz --activate
reboot
```

`slot-update` verifies the checksum and content of the inactive slot before
switching `bootme`. To go back:

```sh
nasctl slot-rollback
reboot
```

The same operations are available in **Administration → Mises à jour A/B**
(`/system/slots`) and through `/api/v1/system/slots*`. See
[`docs/UPDATE.md`](docs/UPDATE.md) for the full procedure, including larger
disks (`gpart recover` is handled automatically).

## Features

- **ZFS management**: disks, pools (create/import/export), datasets, snapshots,
  clones, volumes/zvols, datasets properties, scrub, offline/online, clear,
  replace, attach/detach/add.
- **SMB/CIFS**: global Samba settings and per-share options (access/guest,
  hosts, masks, inheritance, ZFS ACLs, recycle bin, Apple/Time Machine,
  `shadow_copy2`, auxiliary options).
- **NFSv3**: exports with CIDR-to-network translation for FreeBSD `mountd`,
  reload at runtime, and firewall rules opened automatically.
- **iSCSI**: targets mapped to zvols through `ctld` / `/etc/ctl.conf`.
- **Bastille**: releases, templates, network modes (loopback/shared/VNET),
  jail lifecycle, mounts, autostart, web console.
- **bhyve VMs**: vm-bhyve configuration and lifecycle persisted on a dataset
  (guest boot requires nested virtualization and is not validated).
- **Networking**: DHCP, static IPv4, IPv6 SLAAC/static, DNS, pf rules, and
  extra `pf_extra` rules applied live.
- **Monitoring**: SMART dashboard/check command, `smartd` integration, webhook
  alerts, dashboard system information, persistent logs on a pool dataset.
- **Scheduling**: cron tasks managed in the UI and automatic ZFS snapshots with
  retention.
- **Security**: admin session (PBKDF2-SHA256, HttpOnly/Secure/SameSite cookie),
  CSRF/origin checks, login throttling, destructive-action tokens and audit
  log, secret redaction in MCP output.
- **Bilingual UI**: gettext-style `.po` catalogs (English and French) embedded in the binary, switchable at runtime without rebuild.
- **API and MCP**: OpenAPI 3.0 in [`docs/openapi.yaml`](docs/openapi.yaml),
  reference in [`docs/API.md`](docs/API.md), MCP tools in
  [`docs/MCP.md`](docs/MCP.md).

## Build from source

The build runs on a FreeBSD 15.x host (no poudriere required); the image content
comes from official pkgbase packages (`FreeBSD:15:amd64/base_release_N`, 15.2
uses `base_release_2`).

```sh
make -C build all          # UI + rootfs + GPT A/B image + update image + sha256
make -C build ui           # nasctl only
make -C build pkgbase-root # rootfs only
make -C build version      # computed release version
```

Outputs are written to `work/`:

- `FreeBSDLeNAS-<version>-amd64-pkgbase.img` and `.sha256`;
- `FreeBSDLeNAS-<version>-amd64-pkgbase-slot.ufs.gz` and `.sha256`.

Version format is `<pkgbase base>-<VERSION file revision>`, e.g.
`15.2-RELEASE-1`. Bump `VERSION` for every release (base system patch or
security fix in an exposed port) and push a matching tag.

The build must stay synchronous: CI steps run one per runner step and must
never background a build process. Tests are run with:

```sh
cd ui && go test ./...
```

See [`docs/BUILD-PKGBASE.md`](docs/BUILD-PKGBASE.md), [`ci/README.md`](ci/README.md)
and [`AGENTS.md`](AGENTS.md) for all build decisions and pitfalls.

## Releases and CI

- Source and official release downloads live on GitHub.
- GitHub Actions does **not** build the image (FreeBSD runners are not
  available there). The build runs in **Forgejo Actions** on a self-hosted
  FreeBSD 15 runner (`freebsd15:host`).
- On a release tag, the Forgejo CI builds the images, verifies
  `tag == computed version`, publishes the Forgejo Package, and uploads the
  four assets to a **GitHub Release** through `ci/publish-github-release.sh`.
- `deploy-test` (Proxmox/OpenTofu integration test) is optional and controlled
  by `ENABLE_DEPLOY_TEST=true`.

The GitHub publication design, required Forgejo/GitHub variables and secrets,
and migration checklist are documented in [`docs/GITHUB.md`](docs/GITHUB.md).

## Documentation

- [`docs/UPDATE.md`](docs/UPDATE.md) — A/B USB layout, updates, rollback.
- [`docs/BUILD-PKGBASE.md`](docs/BUILD-PKGBASE.md) — image build and size/RAM model.
- [`docs/API.md`](docs/API.md) and [`docs/openapi.yaml`](docs/openapi.yaml) — HTTP API.
- [`docs/MCP.md`](docs/MCP.md) — MCP stdio server for agents.
- [`docs/ZFS.md`](docs/ZFS.md) — storage scope and ZFS safety model.
- [`docs/MVP.md`](docs/MVP.md) — project status and test plan.
- [`docs/PERIMETRE.md`](docs/PERIMETRE.md) and [`docs/PROD-GAP.md`](docs/PROD-GAP.md) —
  feature scope and remaining gaps versus a production XigmaNAS setup.
- [`AGENTS.md`](AGENTS.md) — canonical technical decisions and pitfalls.
- [`ci/README.md`](ci/README.md) — runner, variables, secrets, release process.
- [`test/tofu/README.md`](test/tofu/README.md) — Proxmox test deployment with OpenTofu.

## License

FreeBSDLeNAS is released under the **BSD 2-Clause License**; see
[`LICENSE`](LICENSE). Third-party components (xterm.js, Go modules, FreeBSD
packages, ports packages, templates) keep their own licenses: see
[`THIRD-PARTY.md`](THIRD-PARTY.md). FreeBSD is a registered trademark of The
FreeBSD Foundation; this project is independent and not affiliated with or
endorsed by the Foundation.
