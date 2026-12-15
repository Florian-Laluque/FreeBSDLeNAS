# Functional specification — ZFS (Disks > ZFS)

**Retrospective** document: reconstruction of the features of XigmaNAS's
*Disks > ZFS* menu from the wiki documentation and screens, adapted to the
FreeBSDLeNAS model (single JSON config, RAM root, API-first).
References: XigmaNAS wiki `zfs:main`, `disks_zfs_pools_management`,
`disks_zfs_pools_virtual_device`, `disks_zfs_pools_tools`,
`disks_zfs_datasets_dataset`, `disks_zfs_volumes_volume`,
`disks-zfs-snapshots-*`, `disks_zfs_configuration_synchronize`, `webgui_interface`.

## 1. Object model

| Object | Definition | FreeBSD command |
|---|---|---|
| Disk | physical backing device, identified by **GPT label** (never `/dev/ada0`) | `geom`, `gpart` |
| vdev | top-level element of a pool: disk, `mirror`, `raidz1/2/3`, `spare`, `cache`, `log` | `zpool create` |
| Pool | base unit, aggregates vdevs | `zpool create/import/export` |
| Dataset | pool filesystem, with inherited properties | `zfs create/set` |
| Volume (zvol) | block device from the pool (typically an iSCSI target) | `zfs create -V` |
| Snapshot | read-only reference to a dataset/volume state | `zfs snapshot` |
| Clone | new dataset/volume created from a snapshot | `zfs clone` |

XigmaNAS hierarchy:

```
Disks > ZFS
├── Pools
│   ├── Management (list + Add)
│   ├── Virtual device (disk/vdev preparation)
│   ├── Tools (pool actions)
│   ├── Information (detailed status)
│   └── I/O Statistics
├── Datasets (Dataset, Information)
├── Volumes (Volume, Information)
├── Snapshots (Snapshot, Clone, Auto Snapshot, Information)
└── Configuration (Detected, Current, Synchronize)
```

## 2. Pools

### 2.1 List / Information

XigmaNAS displays: **Name, Size, Alloc, Free, Frag, Capacity, Health, Altroot**.
Additional information: `zpool status`, history, vdev status,
scrub progress, `zpool iostat` statistics.

Our equivalent:
- `GET /api/v1/pools` (declared in the config);
- `GET /api/v1/pools/detected` (pools present on the disks, importable);
- `GET /api/v1/pools/{name}/status` (`zpool status`), `/statistics` (`zpool iostat`),
  `/history`.

### 2.2 Create a pool on blank disks

XigmaNAS asks for: **Name**, vdev selection, optional `Root` and `Mount point`
(default `/mnt/<Name>` or `/mnt/<Root>`).

Accepted vdev types (taken from `zpool(8)`):

| Type | Disks | Equivalent | Usage |
|---|---|---|---|
| STRIPE | 1+ | RAID 0 | pure storage, no redundancy |
| MIRROR | 2+ | RAID 1 | N disks → size of one disk, tolerates N-1 failures |
| RAID-Z1 | 3+ | RAID 5 | 1 parity disk |
| RAID-Z2 | 4+ | RAID 6 | 2 parity disks |
| RAID-Z3 | 5+ | — | 3 parity disks |
| HOT SPARE | 1+ | — | spare disk (caution: see §7) |
| CACHE | 1+ (SSD) | L2ARC | read cache |
| LOG | 1+ (SSD/NVRAM) | ZIL | synchronous write journal, can be mirrored |

Typical command:
```
zpool create -o cachefile=none -O mountpoint=/mnt/<name> <name> \
    mirror /dev/gpt/disk1 /dev/gpt/disk2 \
    cache /dev/gpt/ssd1
```

**FreeBSDLeNAS pitfall**: do not use `-o altroot` at creation. `altroot`
then prefixes every dataset `mountpoint` (`/mnt/zdata/mnt/zdata/data`).
Use `-O mountpoint=/mnt/<name>` (uppercase): `-o` only applies to
pool properties and rejects `mountpoint`.

Our equivalent: `POST /api/v1/pools/create` with
`{"name":"zdata","vdevs":[{"type":"mirror","disks":["d1","d2"]}],"mountpoint":"/mnt/zdata"}`.
The created pool is then **declared** in `storage.pools` to be reimported at boot.

### 2.3 Import an existing pool

Use case: disks moved from another machine, or lost config.

XigmaNAS: `Disks > ZFS > Pools > Management` offers import of detected pools,
with optional renaming and `altroot`. Sequence:

```
zpool import                       # lists exported/importable pools
zpool import [-f] [-o altroot=/mnt/<name>] <pool> [newname]
zpool set cachefile=none <pool>
```

Our equivalent:
- `GET /api/v1/pools/detected` → detected pools (name, state, disks, size);
- `POST /api/v1/pools/import` → `{"pool":"zdata","new_name":"...","force":false}`;
- the imported pool is added to `storage.pools` with its existing datasets
  (discovered via `zfs list -r`) so that it comes back up at the next boot.

**Requirement**: import **without writing `zpool.cache`** (`cachefile=none`), otherwise
the RAM root breaks (decision 5 of `AGENTS.md`).

### 2.4 Pool tools (`Pools > Tools`)

XigmaNAS actions, all at pool level:

`attach` (add a disk to a mirror), `cache add/remove`, `clear` (forget errors),
`detach` (remove a disk from a mirror), `history`, `offline`, `online`,
`remove`, `replace`, `scrub`, `spare add/remove`, `upgrade`, `vdev add`.

Our equivalent: `POST /api/v1/pools/{name}/tools`
`{"action":"scrub"|"offline"|"online"|"clear"|"replace"|"attach"|"detach"|
"spare_add"|"spare_remove"|"cache_add"|"cache_remove"|"upgrade"|"history",
"device":"...","new_device":"..."}`.

MVP: `scrub`, `offline`, `online`, `clear`, `history`. The rest is phase 2.

## 3. Datasets

XigmaNAS: create/delete datasets, and editable properties:
`compression` (lz4, lzjb, gzip[1-9], zle, none), `dedup`, `atime`, `readonly`,
`copies`, `quota`, `reservation`, `mountpoint`, NFSv4 ACLs. The *Information* screen
shows usage.

Our equivalent:
- `GET/POST /api/v1/pools/{name}/datasets` (already in place);
- `GET/PUT/DELETE /api/v1/datasets/{name}` for properties;
- `mountpoint` default `/mnt/<dataset>`, consistent with `nas_zfs`.

**Dedup**: disabled by default and not offered in the MVP UI. XigmaNAS documents
a "memory bomb" risk when deleting a deduplicated dataset containing
snapshots/clones, and recommends 16 GB of RAM per TB (32 GB recommended).

## 4. Volumes (zvol)

XigmaNAS: create/delete block volumes, size, `blocksize`, properties,
used as iSCSI targets. Information: size, used, references.

Our equivalent (phase 2, linked to iSCSI):
`GET/POST /api/v1/pools/{name}/volumes`, `GET/PUT/DELETE /api/v1/volumes/{name}`.

## 5. Snapshots

XigmaNAS:
- *Snapshot*: list and create; `Path` field (pool/dataset/volume), `Name`,
  `Recursive` checkbox (snapshot of the parent and all children with the same name).
- *Clone*: create a dataset/volume from a snapshot.
- *Auto Snapshot*: daily tasks per path, `Recursive`, time,
  `Life Time` (retention); retention is shared by children if recursive.
- *Information*: list, restore (`zfs rollback`), delete.

Our equivalent (phase 2):
`GET/POST /api/v1/snapshots`, `DELETE /api/v1/snapshots/{name}`,
`POST /api/v1/snapshots/{name}/clone`, `POST /api/v1/snapshots/{name}/rollback`,
`GET/POST/PUT/DELETE /api/v1/autosnapshots`.

## 6. Configuration (Detected / Current / Synchronize)

XigmaNAS allows **synchronizing the actual ZFS state into its WebGUI configuration**:
- *Detected*: what is seen on the disks;
- *Current*: what the config knows about;
- *Synchronize*: copies the detected state into the config, with checkboxes to
  keep the existing autosnapshot config, populate *Disks|Management* with the
  vdev disks, and mark their filesystem as "ZFS Storage Device".

Our equivalent: `GET /api/v1/zfs/detected`, `GET /api/v1/zfs/current`,
`POST /api/v1/zfs/synchronize`. This is the mechanism that lets you recover the
config of a pool imported manually from the CLI.

## 7. FreeBSDLeNAS constraints and pitfalls

1. **Immutability**: never write `zpool.cache`; always `cachefile=none`.
2. **Persistence**: every mounted pool/dataset must be declared in `config.json`
   (`storage.pools`); otherwise it is not imported at reboot (decision 33).
3. **Disks**: use GPT labels, never raw device names.
4. **RAM root**: do not put the data pool on the boot key; do not
   import the system root pool.
5. **Hot spare**: FreeBSD does not automatically activate a hot spare —
   document it in the UI (XigmaNAS also points this out).
6. **Dedup**: outside MVP, mandatory warning if re-enabled later.
7. **ALTROOT**: mount under `/mnt/<name>`; consistent with the `mountpoint` field
   of `storage.pools`.
8. **Import `-f`**: only force import on explicit confirmation (the pool
   may still be mounted elsewhere).
9. **Destruction (decision 44)**: no implicit destruction. A disk is only
   added to a pool if it is `EMPTY` or `EMPTY_ZFS_PARTITION`, revalidated right
   before writing. Any data-erasing action is separate and requires
   server-side operator confirmation (`confirm` + disk fingerprint + single-use token).
   Import of an existing pool is offered before any formatting.

### Disk states

| State | Detection | Action |
|---|---|---|
| `EMPTY` | no partition table/signature | creation possible after confirmation |
| `EMPTY_ZFS_PARTITION` | GPT `freebsd-zfs` with no active/exported ZFS label | creation possible after confirmation |
| `IMPORTABLE_POOL` | `zpool import -n` | import only |
| `ZFS_MEMBER` | disk already in use | refused |
| `FOREIGN_FS` | UFS/FAT/exFAT/NTFS/GELI… | refused without explicit reset |
| `BOOT` | ESP/EFI, `nasos_a`, `nasos_b`, `nasos` (legacy), `nascfg`, `nasboot` | refused |
| `UNKNOWN` | error or undetermined state | refused |

The classifier is **conservative**: if `/etc` cannot prove that a disk
is empty (`zpool` error, unreadable signature, data without a table), the state is
`UNKNOWN` or `FOREIGN_FS` and adding it is refused. `EMPTY` is only declared after
reading a zeroed sample at the beginning and end of the disk; this is not a
cryptographic guarantee, hence the operator confirmation.

### Operator confirmation (API and UI)

1. `POST /api/v1/storage/preview`: classification and preview of the exact
   command, plus a single-use token bound to the plan fingerprint.
2. Explicit confirmation: `confirm` checkbox, entry of the **exact target
   name** and token.
3. Revalidation and reconstruction of the plan just before writing; if a disk,
   pool, dataset or snapshot has changed, the token is refused.
4. JSON lines audit log in `/var/log/nas-audit.log`, written **before**
   execution; the operation is refused if the audit cannot be written.

The token lives in memory (5 minutes, single-use): restarting the UI
invalidates all pending confirmations. Destructive actions without a token
return 409.

**Known limitations**: the audit log is on `tmpfs` (`/var/log`) and disappears at reboot;
it will need to be sent to the logging jail (decision 4). Classification reads two
1 MiB samples per disk and does not detect data present only
in the middle of a disk with no table; the operator remains responsible for
confirmation.

## 8. Implementation scope

### MVP (implemented and validated)
- `GET /api/v1/disks`, `POST /api/v1/storage/preview` and
  `/api/v1/storage/execute` (classifier, token, confirmation, audit).
- `GET /api/v1/pools/detected`, `POST /api/v1/pools/create`,
  `POST /api/v1/pools/import`.
- `GET /api/v1/pools/{name}/status` and `POST /api/v1/pools/{name}/tools`
  (scrub, offline/online, clear, history, replace/attach/detach/add).
- Datasets, snapshots, zvols, properties, auto-snapshots and retention.
- Persistence via `storage.pools` and `/etc/rc.d/nas_zfs`.
- Dedicated UI: `/disks`, `/pools`, `/datasets`, `/snapshots`, `/volumes`,
  `/storage/import`.

### Phase 2 (remaining)
Advanced properties (reservation, copies, sync), `zfs synchronize`, I/O
statistics, spare/cache/log, replication, scrub scheduling.

## 9. Full flow example

1. First boot without config → DHCP + UI, `/setup`, admin password.
2. UI *Storage > Pools > Detected disks* → `da1` blank.
3. `POST /api/v1/storage/preview` then `POST /api/v1/storage/execute` →
   `zpool create -o cachefile=none -O mountpoint=/mnt/tank1 tank1 /dev/gpt/d1`.
4. Config updated: `storage.pools=[{"name":"tank1","datasets":[]}]`.
5. `POST /api/v1/pools/tank1/datasets` → `tank1/data`, `/mnt/tank1/data`.
6. `zfs create tank1/data` (the dashboard can display the declared/actual discrepancy).
7. Reboot → `nas_zfs` imports `tank1` and mounts `tank1/data`.
8. SMB/NFS shares declared via `/api/v1/shares/*` on `/mnt/tank1/data`.

Alternative scenario: arrive at a machine with `zdata` already present →
`GET /api/v1/pools/detected` → `POST /api/v1/pools/import` → same final config.

## 10. Implementation status (MVP)

Implemented and validated on the FreeBSD 15.1 test VM `192.0.2.47` (and
revalidated since on the pkgbase 15.2 images in BIOS and UEFI):

- `GET /api/v1/disks` → classified disks (`BOOT`, `ZFS_MEMBER`, `EMPTY`,
  `EMPTY_ZFS_PARTITION`, `IMPORTABLE_POOL`, `FOREIGN_FS`, `UNKNOWN`) with label,
  fingerprint, partitions and SMART health;
- protected creation on a blank disk (`da2`): preview then execution →
  `gpart create/add` + `zpool create -o cachefile=none -O mountpoint=/mnt/tanktest`,
  pool declared in `storage.pools` and `/etc/nas-zfs.conf`, mounted on
  `/mnt/tanktest`;
- partial failure verified: a `zpool create` error leaves the disk in
  `EMPTY_ZFS_PARTITION` (GPT created), the operation is refused/audited and a
  new confirmation allows resuming without reformatting;
- protected creation and deletion of datasets, snapshots and zvols;
- refusal of a dataset with snapshots and refusal of a `ZFS_MEMBER` disk;
- protected export of a pool, then reset of the configuration;
- `GET /api/v1/pools/detected` after `zpool export zdata` → pool listed as
  importable; `POST /api/v1/pools/import {"pool":"zdata"}` → reimported without
  duplication in `storage.pools`, `altroot` reset to `-`, correct mountpoints;
- `zdata` and `zdata/data` were preserved throughout all tests.

The safety shield (decision 44) is implemented: disk classification,
fingerprints, command preview, single-use tokens and audit. Pool
creation, destructive tools, dataset/volume deletion and
snapshot operations go through `POST /api/v1/storage/preview` then
`POST /api/v1/storage/execute`.

Auto-snapshots and retention (`dataset.snapshot` + `nasctl snapshots-auto`,
decision 60) have since been implemented. Remaining phase 2: advanced properties,
synchronize, I/O statistics, spare/cache/log, replication, scrub scheduling.
