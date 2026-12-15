# Administration API — `/api/v1`

**Complete OpenAPI 3.0 specification: [`docs/openapi.yaml`](openapi.yaml)**.
A Swagger UI is provided in [`docs/swagger.html`](swagger.html)
(serve it from the `docs/` directory so the browser can load the
YAML).

An **MCP** server (`ui/cmd/nas-mcp`) exposes a curated selection of these
endpoints, with secret redaction and two-step destructive confirmation; see
[`docs/MCP.md`](MCP.md).

Principle (decision 38): **every UI function is an API endpoint**.
The web interface and scripts call exactly the same endpoints. No
action is implemented only in an HTML template.

- Base: `https://<nas>:8181/api/v1`
- Format: JSON (`Content-Type: application/json`)
- Errors: `{"error": "message"}` with an appropriate HTTP status code
- Writes: every mutation goes through `cfg-write` then `apply-config`; the API
  never touches a generated file or `/etc` directly.
- Endpoints accept **JSON** (scripts) and **form-urlencoded** (UI). To
  delete from an HTML form, post to the same path with
  `_method=DELETE`: the UI and scripts use exactly the same URLs.
- **Authentication required**: `nas_session` session (HttpOnly,
  Secure, SameSite=Strict cookie, 12 h, in memory), obtained via `POST /api/v1/login`.
  All endpoints require a session, except `/api/v1/login`,
  `/api/v1/session` and `/api/v1/setup` (first boot only).
- Mutating methods check `Origin` / `Sec-Fetch-Site` in addition to
  SameSite=Strict. A script without an `Origin` header remains allowed.
  `Origin: null` is accepted **only** if the browser also sends
  `Sec-Fetch-Site: same-origin` (Safari/Chrome case for a form POST on
  a page with `Referrer-Policy: no-referrer`). Otherwise it is refused: remove
  the header or send the exact origin (`https://<nas>:8181`). The UI now
  uses `Referrer-Policy: same-origin`, so Safari forms
  send the real origin.
- The admin hash is **PBKDF2-SHA256** (210,000 iterations). The legacy
  `sha256$...` format remains verifiable and is replaced on the first successful login.
- Five failed logins block the source IP for 30 seconds.

## Authentication

| Method | Path | Description | Status |
|---|---|---|---|
| POST | `/api/v1/login` | Opens a session (`password`) and sets the cookie | ✅ |
| POST | `/api/v1/logout` | Destroys the current session | ✅ |
| GET | `/api/v1/session` | `{"authenticated":bool,"expires_at":...}` | ✅ |
| POST | `/api/v1/password` | Changes the password (`current`, `password`, `confirm`); invalidates other sessions | ✅ |
| POST | `/login` | HTML login form | ✅ |
| POST | `/logout` | Logout from the UI | ✅ |

## Status

| Method | Path | Description | Status |
|---|---|---|---|
| GET | `/api/v1/status` | System, network, pools, services and config presence status | ✅ |
| GET | `/api/v1/dashboard` | Detailed system information (see `/` dashboard) | ✅ |
| GET | `/api/v1/config` | Current configuration (`config_present` + `config` object) | ✅ |
| PUT | `/api/v1/config` | Replaces `config.json` via `cfg-write` (form: `_method=PUT`) | ✅ |

## Initial setup

| Method | Path | Description | Status |
|---|---|---|---|
| POST | `/api/v1/setup` | Creates `config.json` with the admin hash (`password`, `confirm`); public only when no config exists | ✅ |

## Storage (multiple pools)

| Method | Path | Description | Status |
|---|---|---|---|
| GET | `/api/v1/pools` | List of pools and datasets | ✅ |
| POST | `/api/v1/pools` | Adds a pool (`name`) | ✅ |
| DELETE | `/api/v1/pools/{name}` | Removes a pool | ✅ |
| POST | `/api/v1/pools/{name}/datasets` | Adds a dataset (`name`, `mountpoint`) | ✅ |
| DELETE | `/api/v1/pools/{name}/datasets/{dataset}` | Removes a dataset | ✅ |
| GET | `/api/v1/disks` | Disks seen by GEOM (name, size, GPT label) | ✅ |
| GET | `/api/v1/pools/detected` | Importable pools (`zpool import`) and already imported pools | ✅ |
| POST | `/api/v1/storage/preview` | Classifies disks and returns the exact command + a confirmation token | ✅ |
| POST | `/api/v1/storage/execute` | Executes a confirmed operation (`token`, `confirm`, `confirmation`) | ✅ |
| POST | `/api/v1/pools/create` | Creates a pool on empty disks (`name`, `vdevs`, `mountpoint`, `token`, `confirm`, `confirmation`) | ✅ |
| POST | `/api/v1/pools/import` | Imports an existing pool (`pool`, `new_name`); `force` requires a token | ✅ |
| GET | `/api/v1/pools/{name}/status` | `zpool status` (text) | ✅ |
| POST | `/api/v1/pools/{name}/tools` | Pool action (`scrub`, `offline`, `online`, `clear`, `history`); destructive actions require a token | ✅ |

The **Storage** page (`/storage`) uses these endpoints, including the
form alias `POST /api/v1/pools/tools` (`pool` field instead of the path).
Full specification: `docs/ZFS.md`.

## Advanced ZFS management

| Method | Path | Description | Status |
|---|---|---|---|
| GET | `/api/v1/pools/info` | Pools + datasets + snapshots + zvols | ✅ |
| POST | `/api/v1/pools/{name}/datasets` | Creates the ZFS dataset and declares it in the config; a short name (`data`) is prefixed with the pool | ✅ |
| DELETE | `/api/v1/pools/{name}/datasets/{dataset}` | Destroys the dataset (`token`, `confirm`, `confirmation`) | ✅ |
| POST | `/api/v1/pools/{name}/datasets/{dataset}` | Form alias `_method=DELETE` + token | ✅ |
| PUT | `/api/v1/datasets/{dataset}` | Modifies a property (`property`, `value`) | ✅ |
| POST | `/api/v1/datasets/update` | Form alias for `PUT` | ✅ |
| POST | `/api/v1/pools/{name}/volumes` | Creates a zvol (`name`, `size`, `blocksize`); short name accepted | ✅ |
| POST | `/api/v1/pools/volumes` | Form alias to create a zvol (`pool`, `name`, `size`, `blocksize`) | ✅ |
| POST | `/api/v1/volumes/delete` | Destroys a zvol (`token`, `confirm`, `confirmation`) | ✅ |
| POST | `/api/v1/snapshots` | Creates a snapshot (`path`, `name`, `recursive`) | ✅ |
| POST | `/api/v1/snapshots/delete` | Destroys a snapshot (`token`, `confirm`, `confirmation`) | ✅ |
| POST | `/api/v1/snapshots/rollback` | Restores a snapshot (`token`, `confirm`, `confirmation`) | ✅ |
| POST | `/api/v1/snapshots/clone` | Clones a snapshot (`snapshot`, `target`); short target accepted | ✅ |

### Storage safety (decision 44)

Every operation that writes to a disk or destroys data follows a two-step
process, **server-side** (the UI and scripts go through the same path):

1. `POST /api/v1/storage/preview` with `kind` (`pool_create`, `pool_tool`,
   `dataset_delete`, `volume_delete`, `snapshot_delete`, `snapshot_rollback`,
   `pool_import_force`) and the action parameters.
   The response contains the **exact command**, the **disk classification**
   (`EMPTY`, `EMPTY_ZFS_PARTITION`, `IMPORTABLE_POOL`, `ZFS_MEMBER`, `BOOT`,
   `FOREIGN_FS`, `UNKNOWN`), the **fingerprint** of each disk and a **single-use
   token** valid for 5 minutes.
2. `POST /api/v1/storage/execute` (or the business endpoint with `token`) with
   `token`, `confirmation` (the exact target name) and `confirm=on`.
   The server rebuilds the plan, compares the actual storage state with the preview,
   writes an audit entry **before** execution, then consumes the token.

Rules:

- A disk can only be added to a pool if it is `EMPTY` or
  `EMPTY_ZFS_PARTITION`, revalidated just before writing.
- No implicit recursive deletion: a dataset with children or snapshots
  is refused; a volume used by an iSCSI target is refused.
- `zpool import -f` is a separate operation with a token.
- The audit log is written as JSON lines to `/var/log/nas-audit.log`
  (overridable via `NAS_AUDIT_LOG`): timestamp, caller, type, target,
  token fingerprint, command, disks and result.
- Without a valid token, destructive endpoints return **409 Conflict**; an
  expired token, one already used, or one bound to another target is refused.

> **The destruction token is not authentication.** It complements the admin
> session: it protects against errors and accidental actions, while the
> session controls access. Both are required. Restricting the UI
> to a VLAN or firewall remains recommended anyway.

Example:

```sh
# 1. preview
curl -sk -X POST https://nas:8181/api/v1/storage/preview \
  -H 'Content-Type: application/json' \
  -d '{"kind":"dataset_delete","name":"tank/old"}'
# -> {"ok":true,"data":{"command":["zfs destroy tank/old"],"token":"...","confirmation":"tank/old"}}

# 2. explicit confirmation
curl -sk -X POST https://nas:8181/api/v1/storage/execute \
  -H 'Content-Type: application/json' \
  -d '{"token":"...","confirmation":"tank/old","confirm":true}'
```

## SMB / CIFS shares

| Method | Path | Description | Status |
|---|---|---|---|
| GET | `/api/v1/services/smb` | Global Samba settings (+ shares) | ✅ |
| PUT | `/api/v1/services/smb` | Replaces the global settings; `POST` + `_method=PUT` for forms | ✅ |
| POST | `/api/v1/services/smb/reload` | Restarts `samba_server` with the current config | ✅ |
| GET | `/api/v1/shares/smb` | List of shares | ✅ |
| POST | `/api/v1/shares/smb` | Creates a full share and enables SMB | ✅ |
| GET | `/api/v1/shares/smb/{name}` | Share details | ✅ |
| PUT | `/api/v1/shares/smb/{name}` | Replaces a share's configuration | ✅ |
| POST | `/api/v1/shares/smb/{name}` | Form alias `_method=PUT` or `_method=DELETE` | ✅ |
| DELETE | `/api/v1/shares/smb/{name}` | Deletes a share | ✅ |

Global settings: `enable`, `workgroup`, `netbios_name`, `server_string`,
`local_master`, `domain_master`, `preferred_master`, `time_server`,
`wins_support`, `wins_server` (mutually exclusive with `wins_support`), `interfaces`,
`bind_interfaces_only`, `min_protocol`, `max_protocol`, `unix_charset`,
`dos_charset`, `log_level`, `map_to_guest`, `guest_account`, `null_passwords`,
`unix_extensions`, `ea_support`, `store_dos_attributes`, `hosts_allow`,
`hosts_deny`, `extra`.

Share: `name`, `comment`, `path`, `browseable`, `available`, `readonly`,
`guest_ok`, `guest_only`, `access_based_share_enum`, `valid_users`,
`invalid_users`, `read_list`, `write_list`, `admin_users`, `hosts_allow`,
`hosts_deny`, `max_connections`, `force_user`, `force_group`, `create_mask`,
`directory_mask`, `inherit_permissions`, `inherit_acls`, `inherit_owner`,
`zfs_acl`, `show_dot_files`, `hide_files`, `veto_files`, `delete_veto_files`,
`wide_links`, `store_dos_attributes`, `recycle`, `recycle_repository`,
`recycle_keep_tree`, `recycle_versions`, `recycle_touch`, `recycle_exclude`,
`apple`, `time_machine`, `time_machine_max_size`, `fruit_metadata`,
`fruit_resource`, `shadow_copy`, `shadow_format`, `extra`.

- The path must be under `/mnt/` (dataset path or mounted path).
- Share names are unique case-insensitively.
- `extra` accepts one `parameter = value` line per line; sections and
  `include` are forbidden.
- Every SMB change is persisted via `cfg-write`, applied by
  `apply-config`, then the `samba_server` service is restarted.
- SMB is enabled automatically when a share is created and disabled when
  the last share is deleted.

## NFS exports

| Method | Path | Description | Status |
|---|---|---|---|
| GET | `/api/v1/shares/nfs` | List of exports | ✅ |
| POST | `/api/v1/shares/nfs` | Creates an export (`path`, `clients`, `options`) | ✅ |
| DELETE | `/api/v1/shares/nfs/{path}` | Deletes an export | ✅ |

- The path must be under `/mnt` (absolute or relative to the pool, prefixed with
  `/mnt`).
- `clients` and `options` are refused if they contain a newline;
  `options` cannot contain a space or start with `-` (the generator
  adds the hyphen). Defaults: `clients=*`, `options=rw`.

## Automatic snapshots

| Method | Path | Description | Status |
|---|---|---|---|
| PUT | `/api/v1/datasets/snapshot` | Dataset policy (`dataset`, `enabled`, `every_hours`, `keep`, `prefix`) | ✅ |
| POST | `/api/v1/datasets/snapshot` | Form alias (same fields) | ✅ |

The hourly task `/etc/cron.d/nas` runs `nasctl snapshots-auto`: creates
`<dataset>@<prefix>-AAAAMMJJ-HHMMSS` according to `every_hours`, deletes beyond
`keep`. Only snapshots carrying the prefix are pruned.

## Scheduled tasks

| Method | Path | Description | Status |
|---|---|---|---|
| GET | `/api/v1/system/cron` | List `system.cron` | ✅ |
| PUT | `/api/v1/system/cron` | Replaces the list (`jobs`) | ✅ |
| POST | `/api/v1/system/cron` | Adds a task (`name`, `schedule`, `command`, `user`, `enabled`) | ✅ |
| DELETE | `/api/v1/system/cron/{name}` | Deletes a task | ✅ |

Generated in `/etc/cron.d/nas` by `apply-config`.

## iSCSI

| Method | Path | Description | Status |
|---|---|---|---|
| GET | `/api/v1/services/iscsi` | Declared targets | ✅ |
| POST | `/api/v1/services/iscsi/targets` | Creates a target (`name` IQN, existing `zvol`); enables iSCSI and restarts ctld | ✅ |
| DELETE | `/api/v1/services/iscsi/targets/{name}` | Deletes the target; disables iSCSI if none remain | ✅ |

The zvol must exist (`zfs list -t volume`). A zvol already used by another
target is refused, and deleting a zvol used by iSCSI is
blocked by the storage safeguard.

## bhyve VMs (vm-bhyve)

| Method | Path | Description | Status |
|---|---|---|---|
| GET | `/api/v1/vms` | Config, bhyve availability, vm-bhyve list | ✅ |
| PUT | `/api/v1/vms/config` | Dataset, switch, interface, activation | ✅ |
| POST | `/api/v1/vms` | Declares a VM (`name`, `cpus`, `memory`, `disk`, `loader`, `autostart`) | ✅ |
| POST | `/api/v1/vms/{name}/{action}` | `start`, `stop`, `restart`, `destroy` (confirmation required) | ✅ |

The configuration is written under the dataset (`<name>/<name>.conf`, sparse
disk, `.config/system.conf`) and `vm_enable`/`vm_dir`/`vm_list` are generated
in `rc.conf.d/nas`. On a host without VT-x (`/dev/vmm` absent), the config
remains persisted and start actions fail cleanly.

## System A/B slots

| Method | Path | Description | Status |
|---|---|---|---|
| GET | `/api/v1/system/slots` | Active slot (`bootme`), `a`/`b` slots, version | ✅ |
| POST | `/api/v1/system/slots/switch` | Switches `bootme` to `slot` (`a` or `b`) | ✅ |
| POST | `/api/v1/system/slots/rollback` | Switches to the other slot | ✅ |
| POST | `/api/v1/system/slots/update` | Writes the update image (`path` under `/mnt`) to the inactive slot, verifies sha256/content, activates if `activate=true` | ✅ |

See `docs/UPDATE.md` for the full procedure.

## SMART monitoring

| Method | Path | Description | Status |
|---|---|---|---|
| GET | `/api/v1/smart` | Configuration and last state (`/var/db/nas/smart.json`) | ✅ |
| PUT | `/api/v1/smart` | Configures `system.smart` (`enabled`, `every_hours`, `warning_temp`, `critical_temp`, `webhook`) | ✅ |
| POST | `/api/v1/smart/check` | Runs an immediate check | ✅ |

`smartd` can be enabled (`smartd: true`, `self_test`): `apply-config` generates
`/etc/smartd.conf` and smartd alerts go through
`nas-smartd-alert` → `nasctl smartd-alert` (log, state, webhook).
`nasctl smart-check` runs every hour (`/etc/cron.d/nas`) and applies
the configured interval. It writes state, logs new alerts to
`/var/log/nas-smart.log` and posts JSON to the webhook. Alerts: SMART
health, pending/uncorrectable sectors, reallocations, CRC, NVMe media errors,
wear and temperatures. The `/system/smart` UI displays the state, and the
dashboard reports alerts.

## Accounts and groups

Identities have **explicit and stable UID/GIDs**, shared by SFTP, SMB and
NFS (decision 22). Configuration is the source of truth; `apply-config`
writes `/usr/local/etc/nas-accounts.conf` and `nasctl accounts-apply` creates or
updates system groups and accounts with `pw` (at boot, after mounting the
datasets, and after every UI mutation).

| Method | Path | Description | Status |
|---|---|---|---|
| GET | `/api/v1/accounts` | Declared groups and accounts | ✅ |
| PUT | `/api/v1/accounts/groups` | Primary and SFTP groups (`group`, `gid`, `sftp_group`, `sftp_gid`); `POST` + `_method=PUT` for forms | ✅ |
| POST | `/api/v1/accounts/users` | Adds an account (`name`, `uid`, `gid`, `home`, `sftp`, `smb`) | ✅ |
| PUT | `/api/v1/accounts/users/{name}` | Updates an account; renaming is refused | ✅ |
| POST | `/api/v1/accounts/users/{name}` | Form alias `_method=PUT` or `_method=DELETE` | ✅ |
| POST | `/api/v1/accounts/users/{name}/password` | Sets the system password and, if `smb`, the SMB password (`password`, `confirm`) | ✅ |
| DELETE | `/api/v1/accounts/users/{name}` | Removes an account from the config (`confirm=true`) | ✅ |
| POST | `/api/v1/accounts/apply` | Reapplies system accounts via `pw` | ✅ |

Rules:

- Group/account name: `^[a-z_][a-z0-9._-]{0,31}$`.
- An account's `gid` must be the primary GID or the SFTP GID.
- The home must designate a path under `/mnt` (absolute, or relative prefixed with
  `/mnt`); it is created with mode `0750` and owned by the account.
- The SFTP group is added or removed automatically according to the `sftp` flag.
- `nasctl accounts-apply` also prepares `services.ssh.sftp_root` as
  `root:wheel` mode `0755`, as required by the `sshd` chroot.
- Removing an account from the configuration **destroys neither the system account nor the home**:
  this is intentional. The SMB entry (`tdbsam`) is, however, removed
  immediately. The system account disappears on the next boot (RAM root
  rebuilt).
- **Local authentication only**: no AD/LDAP. The password is
  applied to the system account (`pw usermod -h`) and, for an `smb` account, to the
  local `tdbsam` backend (`smbpasswd`). Both therefore use the same
  credentials.
- Only the **system hash** is kept in `config.json`
  (`accounts.users[].password_hash`); no plaintext password. It is
  reapplied at boot via `pw usermod -H`.
- Samba state (`passdb.tdb`, `secrets.tdb`) lives in RAM in
  `/var/db/samba4/private` during operation. It is restored from
  `/conf/samba` at boot and persisted to `/conf/samba` after each password
  change (temporary RW remount of `/conf`).
- A password changed outside the UI (`passwd` on the console) is not
  synchronized to SMB: use the UI or this endpoint to keep the two
  aligned.
- SFTP relies on SSH keys (SSH password disabled in
  `sshd_config`).

## Directory browser

| Method | Path | Description | Status |
|---|---|---|---|
| GET | `/api/v1/files/browse?path=/mnt/...` | Lists the subdirectories of a path under `/mnt` | ✅ |

Response:

```json
{
  "path": "/mnt/zdata/data",
  "parent": "/mnt/zdata",
  "roots": [
    {"path": "/mnt", "label": "/mnt"},
    {"path": "/mnt/zdata", "label": "zdata"},
    {"path": "/mnt/zdata/data", "label": "zdata/data"}
  ],
  "entries": [
    {"name": "public", "path": "/mnt/zdata/data/public"}
  ]
}
```

- Only **directories** are listed; files and hidden directories
  (`.zfs`, `.recycle`…) are excluded.
- The path must be absolute, under `/mnt`, and the real path after resolving
  symbolic links must remain under `/mnt`. A link escaping `/mnt` is
  refused, as is a file or a nonexistent path.
- `roots` includes `/mnt` and the mountpoints of pools/datasets declared in the
  configuration (those that actually exist).
- The SMB/NFS shares and account homes UI uses this browser via a
  "Choose…" button; the text field remains editable.

## Network

| Method | Path | Description | Status |
|---|---|---|---|
| GET | `/api/v1/network` | Network configuration (IPv4/IPv6/DNS) | ✅ |
| PUT | `/api/v1/network` | Saves the configuration; `POST` + `_method=PUT` for forms | ✅ |
| POST | `/api/v1/network/apply` | Applies IPv4/IPv6/DNS immediately on the host | ✅ |
| GET | `/api/v1/network/interfaces` | Interfaces, MAC, IPv4/IPv6 addresses | ✅ |

Fields: `interface`, `ipv4_mode` (`dhcp` | `static` | `none`), `ipv4`
(CIDR), `gateway`, `ipv6_mode` (`off` | `slaac` | `static`), `ipv6` (CIDR),
`ipv6_gateway`, `dns` (list of IPv4/IPv6 addresses), `pf_extra` (additional
pf rules, one per line, added after the standard rules).

`pf_extra` makes it possible to expose a jail service behind the generated
`block in all`. Example for Garage S3: `pass in proto tcp to port 3900`.

- Empty `interface` = DHCP on all interfaces (first boot).
- Empty `dns` = resolver provided by DHCP; no `/etc/resolv.conf` is
  rewritten.
- Saving goes through `cfg-write` + `apply-config`. Immediate application is a
  separate action and may cut the session if the management address
  changes.
- As soon as IPv6 is active, `pf.conf` includes `pass in inet6 proto icmp6 all`.

## Bastille / jails

All Bastille state lives on the data pool (`storage.jails_dataset` or
`jails.dataset`, prefix `jails.prefix`). No file is written to
`/usr/local`; commands use `BASTILLE_CONFIG` on the dataset.

| Method | Path | Description | Status |
|---|---|---|---|
| GET | `/api/v1/bastille/status` | Binary, dataset, releases, templates, jails | ✅ |
| GET | `/api/v1/bastille/config` | General Bastille configuration | ✅ |
| PUT | `/api/v1/bastille/config` | Updates `enable`, `dataset`, `prefix`, `release`, pkgbase, URL | ✅ |
| GET | `/api/v1/bastille/network` | Bastille network | ✅ |
| PUT | `/api/v1/bastille/network` | `mode`, interface, gateway, loopback/shared, VNET, PF | ✅ |
| POST | `/api/v1/bastille/init` | Creates the jails dataset and initializes `bastille.conf` on the data disk | ✅ |
| POST | `/api/v1/bastille/bootstrap` | Starts a `bastille bootstrap` job (`release`, `pkgbase`) | ✅ |
| GET | `/api/v1/bastille/jobs/{id}` | Job status and output | ✅ |
| GET | `/api/v1/bastille/releases` | Installed releases | ✅ |
| DELETE | `/api/v1/bastille/releases/{release}` | Destroys a release (`confirm`, `confirmation`) | ✅ |
| GET | `/api/v1/bastille/jails` | List of jails (`bastille list -j`) + config entries | ✅ |
| POST | `/api/v1/bastille/jails` | Creates a jail (`name`, `release`, `ip`, `interface`, `vnet`, `template`, `tags`, `priority`, `type`, `autostart`, `start`) | ✅ |
| POST | `/api/v1/bastille/jails/{name}/start` | Starts a jail | ✅ |
| POST | `/api/v1/bastille/jails/{name}/stop` | Stops a jail | ✅ |
| POST | `/api/v1/bastille/jails/{name}/restart` | Restarts a jail | ✅ |
| POST | `/api/v1/bastille/jails/{name}/destroy` | Destroys a jail (`confirm`, `confirmation` = name) | ✅ |

- `POST /api/v1/bastille/init` creates `<pool>/jails` if needed, adds it to
  `storage.pools[].datasets`, then creates the Bastille dataset and writes
  `bastille.conf` to the data disk.
- Bootstrap and long operations return a job identifier; the
  output is available via `/api/v1/bastille/jobs/{id}`. Jobs live in
  memory and disappear when the UI restarts.
- Destroying a release or a jail requires `confirm` and exact entry of
  the name.
- Network modes are `loopback` (bastille0), `shared` (alias on the host
  interface) and `vnet` (existing epair/bridge). See `/bastille/network`.

### Jail mounts

| Method | Path | Description | Status |
|---|---|---|---|
| PUT | `/api/v1/bastille/jails/{name}/mounts` | Replaces the mounts (`mounts` as a JSON array or `source:target[:ro|rw]` lines); restarts the jail | ✅ |

Nullfs mounts are written to the jail's `fstab` with a `nas-mounts` sidecar;
the source must be under `/mnt`.

### Jail console

| Method | Path | Description | Status |
|---|---|---|---|
| POST | `/api/v1/bastille/jails/{name}/console/ticket` | Issues a single-use ticket (`confirm=true`) to open the console | ✅ |
| GET | `/api/v1/bastille/jails/{name}/console?ticket=...` | WebSocket: PTY for `bastille console <jail>` | ✅ |

- The UI page is `/bastille/jails/{name}/console` (embedded xterm.js).
- The ticket is bound to the session, the jail and the source IP, valid for **30 s**
  and usable **only once**. The jail must be running.
- The WebSocket handshake checks `Origin`/`Sec-Fetch-Site`; the ticket is
  consumed before opening the PTY.
- Protocol: **binary** frames for terminal input/output; **JSON text**
  frames for resizing:
  `{"type":"resize","cols":120,"rows":40}`.
- Limits: 4 concurrent consoles, 30 minutes per session, message size
  1 MiB.
- JSON lines audit in `/var/log/nas-console.log` (overridable via
  `NAS_CONSOLE_LOG`): open, close, refusals, errors.
- This is a **root shell in the jail**, not a host shell. The admin session is
  required. OpenAPI documents the ticket, not the WebSocket stream.

### Bastille templates

| Method | Path | Description | Status |
|---|---|---|---|
| GET | `/api/v1/bastille/templates` | Catalog, installed templates, jails, source | ✅ |
| POST | `/api/v1/bastille/templates/refresh` | Refreshes the catalog from GitHub | ✅ |
| POST | `/api/v1/bastille/templates/bootstrap` | Installs/updates the full catalog (job) | ✅ |
| POST | `/api/v1/bastille/templates/apply` | Deploys a template to a jail (job) | ✅ |

`apply` body: `source` (`catalog` or `git`), `template` (`category/name`
name), `git_url` and `subpath` for a Git source, `target`
(existing jail), `args` (`KEY=value` lines), `confirm=true`.

- The built-in catalog mirrors `https://github.com/BastilleBSD/templates`;
  `refresh` fetches the GitHub tree then merges it with the embedded
  templates (they remain visible).
- The first deployment of an uninstalled template bootstraps the catalog
  on the data pool. The full catalog can also be installed by the
  `templates/bootstrap` job.
- Embedded template **`www/garage`**: single-node local S3 object storage.
  It is materialized automatically under `<prefix>/templates/www/garage` before
  application, without going through GitHub. It installs `www/garage`, generates
  `garage.toml`, applies a `dc1`/10G layout and creates the `default` bucket and
  key. The S3 API listens on `3900`; web/admin remain on loopback
  (`3902`/`3903`). Credentials are written to
  `/var/db/garage/.nas-s3-credentials` (0600) and shown in the job output.
- A Git source without `subpath` is passed directly to Bastille (repository with
  a root Bastillefile). With `subpath`, the repository is bootstrapped then the
  sub-template is applied.
- A template runs root commands in the jail: `confirm` is
  required. `git` must be present in the image.

## Example

```sh
# 1. open a session (cookie jar)
curl -sk -c nas.cookies -X POST https://192.0.2.10:8181/api/v1/login \
  -H 'Content-Type: application/json' -d '{"password":"..."}'

# 2. call the API with the session
curl -sk -b nas.cookies https://192.0.2.10:8181/api/v1/status

# 3. close the session
curl -sk -b nas.cookies -X POST https://192.0.2.10:8181/api/v1/logout
```
