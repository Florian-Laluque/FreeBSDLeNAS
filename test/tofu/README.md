# Test deployment on Proxmox (OpenTofu)

Two VMs are created from the same image: one booting in **BIOS** mode (`sea`) and
one booting in **UEFI** mode (`ovmf`). This pair validates decision 10 (universal
boot). The configuration follows the existing IaC conventions: `bpg/proxmox`
provider `~> 0.80`, **SOPS** secrets, SSH access to the node hosting the VM for
importing the image via `file_id`, `virtio-scsi-single` controller and serial
console.

## Prerequisites

- image produced by `make -C build all` then `sh test/scripts/prepare-image.sh`
  (writes `config.json` to p5 partition `nascfg`, reapplies the BIOS bootcode,
  and converts to qcow2);
- `tofu` >= 1.7 (`ephemeral` blocks) on the FreeBSD runner;
- `test/secrets.enc.yaml` encrypted with your SOPS key, containing:

```yaml
Proxmox:
  username: "root@pam!tofu"
  password: "..."
```

- environment variables or `terraform.tfvars`:

```
proxmox_endpoint  = "https://proxmox.example.com:8006/"
proxmox_insecure  = true
node_name         = "proxmox-node"
node_ssh_address  = "192.0.2.20"
```

The encrypted file and the `tfvars` are not committed (see `.gitignore`).

## Local usage

```
cd test/tofu
tofu init
tofu apply
tofu output
tofu destroy
```

The VMs do not start on node boot (`on_boot = false`) and are destroyed
at the end of the test (`stop_on_destroy = true`).

## Useful variables

| Variable | Default | Role |
|---|---|---|
| `node_name` / `node_ssh_address` | — | API node / SSH node for image import |
| `disk_datastore_id` | `local` | image and disk storage |
| `disk_size` | `4` | scsi0 disk size (GB) |
| `vm_id_bios` / `vm_id_uefi` | `9101` / `9102` | test VM IDs |
| `network_bridge` | `vmbr0` | network bridge |

The storage must allow the `iso` content type (used to upload the
disk image). Adjust if necessary.

The IP addresses reported by the Proxmox agent (`outputs`) feed
`NAS_TEST_HOSTS` for the smoke tests.

## pkgbase image (15.2, A/B slots)

The `pkgbase` image already has its five partitions (p1 ESP, p2 BIOS boot, p3
`nasos_a`, p4 `nasos_b`, p5 `nascfg`); `prepare-image.sh` detects `nascfg`,
rewrites `config.json` and the BIOS bootcode, then converts to qcow2:

```sh
TEST_IMAGE=$PWD/work/FreeBSDLeNAS-15.2-RELEASE-1-amd64-pkgbase.img \
TEST_CONFIG=/path/config.json \
  doas sh test/scripts/prepare-image.sh

NODE_SSH_ADDRESS=pve1.proxmox.example.lan sh test/scripts/upload-image.sh

cd test/tofu
eval "$(sh ../scripts/proxmox-env.sh ../secrets.enc.yaml)"
export TF_VAR_proxmox_endpoint="https://proxmox-node.proxmox.example.lan:8006" \
       TF_VAR_node_name=pve1 \
       TF_VAR_node_ssh_address=pve1.proxmox.example.lan \
       TF_VAR_vm_id_bios=9103 TF_VAR_vm_name_bios=nas-pkgbase-bios
tofu apply
```

VMs 9101/9102 may already exist (from previous tests): choose a free
`vm_id_bios` rather than destroying a running VM.

For the UEFI variant (same image, `bios = "ovmf"` + `efi_disk`):

```sh
tofu apply -var enable_uefi=true -var vm_id_uefi=9104 \
           -target=proxmox_virtual_environment_vm.nas_uefi
```

Verify in the VM: `sysctl -n machdep.bootmethod` must return `UEFI`.
The stock `loader.efi` is sufficient as long as compressed `mfsroot.gz` stays under
`EFI_STAGING_SIZE` (48 MB; ~44 MB in 15.2). Each slot contains its own
`/boot`; the active slot is the one carrying the GPT `bootme` attribute. On a
disk larger than the image (2 GB vs 1.5 GB), `gpart` reports the secondary GPT
as `[CORRUPT]`; `nasctl slot-switch`/`slot-rollback`/`slot-update`
automatically run `gpart recover` before modifying `bootme`.

A/B validation:

```sh
nasctl slot-status
nasctl slot-switch b && reboot         # BIOS or UEFI: must boot on nasos_b
nasctl slot-rollback && reboot          # returns to nasos_a
```
