###############################################
# Provider Configuration
###############################################

terraform {
  required_version = ">= 1.7"

  required_providers {
    proxmox = {
      source  = "bpg/proxmox"
      version = "~> 0.80"
    }
  }
}

# Secrets déchiffrés par test/scripts/proxmox-env.sh (CLI sops), car le
# provider carlpett/sops n'a pas de build freebsd/amd64.
provider "proxmox" {
  endpoint = var.proxmox_endpoint
  insecure = var.proxmox_insecure
  username = var.proxmox_username
  password = var.proxmox_password

  ssh {
    # Pas d'agent SSH dans la session Forgejo : le provider utilise ~/.ssh.
    agent       = false
    username    = "root"
    private_key = file(pathexpand("~/.ssh/id_rsa"))

    # L'import de l'image par file_id et l'upload se font par SSH sur le nœud
    # qui héberge la VM (cf. guide bpg "Create a VM from a Cloud Image").
    node {
      name    = var.node_name
      address = var.node_ssh_address
      port    = 22
    }
  }
}

###############################################
# Image de test sur Proxmox
###############################################

# L'upload par l'API Proxmox échouait sur un fichier de plusieurs centaines de Mo
# ("use of closed network connection") : l'image est copiée par SSH/scp dans
# /var/lib/vz/import/ du nœud (voir test/scripts/upload-image.sh) et référencée
# directement par son ID de stockage.

###############################################
# VM de test BIOS
###############################################

resource "proxmox_virtual_environment_vm" "nas_bios" {
  name      = var.vm_name_bios
  node_name = var.node_name
  vm_id     = var.vm_id_bios
  tags      = var.vm_tags

  bios       = "seabios"
  machine    = "q35"
  boot_order = ["scsi0"]

  on_boot         = false
  started         = true
  stop_on_destroy = true

  # Pas de qemu-guest-agent dans l'image : le provider attendrait indéfiniment.
  agent {
    enabled = false
  }

  cpu {
    cores   = var.cpu_cores
    sockets = 1
    type    = "host"
  }

  memory {
    dedicated = var.memory_dedicated
    floating  = var.memory_dedicated
  }

  disk {
    datastore_id = var.disk_datastore_id
    interface    = "scsi0"
    file_id      = var.image_file_id
    file_format  = "qcow2"
    size         = var.disk_size
    iothread     = true
    discard      = "on"
  }

  # Requis pour que iothread s'applique aux disques scsi.
  scsi_hardware = "virtio-scsi-single"

  network_device {
    bridge = var.network_bridge
    model  = "virtio"
  }

  operating_system {
    type = "other"
  }

  serial_device {}

  vga {
    type = "serial0"
  }
}

###############################################
# VM de test UEFI
###############################################

# UEFI différé (décision 23) : désactivée par défaut, réactiver avec
# -var 'enable_uefi=true' quand la cible `full` sera validée.
resource "proxmox_virtual_environment_vm" "nas_uefi" {
  count = var.enable_uefi ? 1 : 0

  name      = var.vm_name_uefi
  node_name = var.node_name
  vm_id     = var.vm_id_uefi
  tags      = var.vm_tags

  bios       = "ovmf"
  machine    = "q35"
  boot_order = ["scsi0"]

  efi_disk {
    datastore_id = var.disk_datastore_id
    type         = "4m"
  }

  on_boot         = false
  started         = true
  stop_on_destroy = true

  # Pas de qemu-guest-agent dans l'image : le provider attendrait indéfiniment.
  agent {
    enabled = false
  }

  cpu {
    cores   = var.cpu_cores
    sockets = 1
    type    = "host"
  }

  memory {
    dedicated = var.memory_dedicated
    floating  = var.memory_dedicated
  }

  disk {
    datastore_id = var.disk_datastore_id
    interface    = "scsi0"
    file_id      = var.image_file_id
    file_format  = "qcow2"
    size         = var.disk_size
    iothread     = true
    discard      = "on"
  }

  # Requis pour que iothread s'applique aux disques scsi.
  scsi_hardware = "virtio-scsi-single"

  network_device {
    bridge = var.network_bridge
    model  = "virtio"
  }

  operating_system {
    type = "other"
  }

  serial_device {}

  vga {
    type = "serial0"
  }
}
