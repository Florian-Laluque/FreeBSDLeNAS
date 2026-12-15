# CI — Forgejo Actions

Chosen orchestrator: **Forgejo Actions** (decision 18). Workflow:
`.forgejo/workflows/ci.yml`.

## Runner

- **FreeBSD 15.x/amd64** machine (currently 15.1-p8);
- registered with the `freebsd15` label and the `host` backend:

```
forgejo-runner register --no-interactive \
  --labels freebsd15:host \
  --name <name> --token <token>
```

- passwordless `doas` for the runner user;
- required tools: `go`, `pkg`, `make`, `fetch`, `mdconfig`, `gpart`,
  `newfs`, `makefs`, `mkuzip`, `qemu-img`, `curl`, `nc`, `tofu` (for
  `deploy-test`);
- the build chain is **pkgbase only** (poudriere removed, decision 67);
- the image base comes from the official `pkgbase` packages (currently
  `FreeBSD:15:amd64/base_release_2` for 15.2); the runner only provides the
  build tools and does not need to be at the same patch level as the image.

The workflow requests `runs-on: freebsd15` and `shell: sh`: no dependency
on `bash` on the runner.

## Version and releases

The version follows `<base system>-<FLNAS revision>`:

- base = version of the installed pkgbase package (`FreeBSD-kernel-generic`, e.g.
  `15.2` → `15.2-RELEASE`, `15.1p8` → `15.1-RELEASE-p8`);
- revision = contents of the `VERSION` file at the repository root (reset to `1`
  when changing base).

Example: **`15.2-RELEASE-1`**. `make -C build version` (or
`sh build/scripts/version.sh`) prints the computed version. Increment
`VERSION` for every release: base system patch **or** security fix
in an exposed ports component (Samba, etc.).

A release is published via a tag:

```sh
echo 2 > VERSION          # new revision
git commit -am "Release 15.2-RELEASE-2"
git tag 15.2-RELEASE-2
git push origin master --tags
```

The CI verifies that the tag is exactly equal to the computed version (step
`Verify tag matches version`).

## Forgejo variables and secrets

To be defined in the repository / `proxmox-test` environment settings:

| Name | Type | Role |
|---|---|---|
| `PKG_BASE_URL` | variable | pkgbase repository (default: `https://pkg.freebsd.org/FreeBSD:15:amd64/base_release_2`) |
| `PKG_PORTS_URL` | variable | ports repository (default: `https://pkg.freebsd.org/FreeBSD:15:amd64/latest`) |
| `ENABLE_DEPLOY_TEST` | variable | `true` to enable the `deploy-test` job on tag |
| `NAS_TEST_VM_ID` | variable | ID of the BIOS test VM (CI default: `9201`) |
| `PKG_FORGEJO_URL` | variable | Forgejo base URL for publishing the Package (e.g. `https://gogs.e-responsables.com`; default: `https://forgejo.example.com`) |
| `GH_RELEASE_REPOSITORY` | variable | optional GitHub `owner/repo` (e.g. `Florian-Laluque/FreeBSDLeNAS`); when set on a tag, CI publishes the GitHub Release |
| `PROXMOX_ENDPOINT` | variable | Proxmox API URL (`TF_VAR_proxmox_endpoint`) |
| `PROXMOX_NODE` | variable | Proxmox node (`TF_VAR_node_name`) |
| `PROXMOX_NODE_SSH` | variable | SSH address of the node (`TF_VAR_node_ssh_address`) |
| `NAS_TEST_HOSTS` | variable | test VM hosts for the smoke tests |

Forgejo secrets:

| Name | Role |
|---|---|
| `PKG_TOKEN` | Forgejo token with the `write:package` scope to publish the image and update (required on tag) |
| `GH_RELEASE_TOKEN` | fine-grained GitHub PAT with Contents: write, used to create the GitHub Release and upload assets |
| `SOPS_SECRETS` | contents of `test/secrets.enc.yaml` (SOPS-encrypted), for `deploy-test` |
| `SOPS_AGE_KEY` | private age key allowing `sops -d` to decrypt it, for `deploy-test` |

The job materializes them in the runner workspace on each run. Never
commit `test/secrets.enc.yaml`, the age key, or `tfvars`.

## Jobs

1. **build** — on every push to `master`: `nasctl` (`make ui`) and Go tests
   (`go test ./...`). **On tag only**:
   - building the image (`make pkgbase-image`) and the update image
     `*-slot.ufs.gz` + `.sha256`;
   - checking `tag == version`;
   - publishing the **generic Forgejo Package** `FreeBSDLeNAS/<version>` via
     `ci/publish-package.sh` (full image + `.sha256`, update image +
     `.sha256`);
   - publishing the **GitHub Release** via `ci/publish-github-release.sh`
     when `GH_RELEASE_REPOSITORY` is configured (full image + `.sha256`,
     update image + `.sha256`);
   - publishing the `nas-image` artifact (for `deploy-test`).
2. **deploy-test** — only on tag **and** `ENABLE_DEPLOY_TEST=true`:
   downloads the artifact, materializes the SOPS secrets, prepares the
   config partition via `test/scripts/prepare-image.sh`, deploys the **BIOS VM**
   with OpenTofu (`enable_uefi=false`, default ID `9201`), runs the smoke tests,
   destroys the VM even on failure (`if: always()`).

The Forgejo Package is visible in Forgejo → **Packages** (`FreeBSDLeNAS`) and
downloadable via the API
`GET /api/packages/{owner}/generic/FreeBSDLeNAS/{version}/{file}`.
The first published Package is `FreeBSDLeNAS/15.2-RELEASE-1` (CI run for the
2026-12-15 tag).

The official download location is the **GitHub Release** for the tag; GitHub
hosts the public source and releases while the FreeBSD runner performs the
build. See [`docs/GITHUB.md`](../docs/GITHUB.md) for the token, repository
variable, and first-publication checklist.

## Rules

- one step = one runner step, **synchronous**, never backgrounded (a
  backgrounded process is killed with the process group);
- rootfs wiped before image creation;
- the chain validates packages via the pkg signatures from the official
  FreeBSD repositories;
- no generated files committed (`work/`, `ui/nasctl`, `*.img`, OpenTofu state);
- artifacts via `actions/upload-artifact@v3` (v4 actions use
  `@actions/artifact` v2, unsupported by Forgejo's GHES API);
- the scripts run under `doas`: an `if: always()` step cleans root-owned
  files in `work/` (`chflags noschg`, `pkgbase/`, test images) so
  that the runner's post-cleanup does not hit permission errors;
- the artifact and the Package contain the full image (`*-pkgbase.img`), its
  `.sha256`, the update image (`*-slot.ufs.gz`) and its `.sha256`; the
  configuration lives on `gpt/nascfg` and is never in the image;
- updates to an installed NAS are done via `nasctl slot-update` (inactive
  slot) and rollback via `bootme`, not by reflashing the key (docs/UPDATE.md).
