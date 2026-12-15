variable "proxmox_endpoint" {
  description = "URL de l'API Proxmox"
  type        = string
}

variable "proxmox_insecure" {
  description = "Ignorer les erreurs de certificat TLS"
  type        = bool
  default     = true
}

variable "proxmox_username" {
  description = "Utilisateur Proxmox (depuis secrets.enc.yaml via proxmox-env.sh)"
  type        = string
  sensitive   = true
}

variable "proxmox_password" {
  description = "Mot de passe Proxmox (depuis secrets.enc.yaml via proxmox-env.sh)"
  type        = string
  sensitive   = true
}

variable "node_name" {
  description = "Nom du nœud Proxmox cible (doit être celui où l'image est importée)"
  type        = string
}

variable "node_ssh_address" {
  description = "Adresse SSH du nœud cible (upload/import de l'image via file_id)"
  type        = string
}

variable "image_path" {
  description = "Image qcow2 préparée par test/scripts/prepare-image.sh"
  type        = string
  default     = "../../work/test.img.qcow2"
}

variable "image_file_id" {
  description = "ID de l'image déjà présente sur le datastore Proxmox"
  type        = string
  default     = "local:import/freenasle-nas-test.qcow2"
}

variable "disk_datastore_id" {
  description = "ID du datastore pour l'image et les disques VM"
  type        = string
  default     = "local"
}

variable "disk_size" {
  description = "Taille des disques scsi0 (Go)"
  type        = number
  default     = 4
}

variable "vm_id_bios" {
  description = "ID de la VM de test BIOS"
  type        = number
  default     = 9101
}

variable "vm_id_uefi" {
  description = "ID de la VM de test UEFI"
  type        = number
  default     = 9102
}

variable "vm_name_bios" {
  description = "Nom de la VM de test BIOS"
  type        = string
  default     = "nas-test-bios"
}

variable "vm_name_uefi" {
  description = "Nom de la VM de test UEFI"
  type        = string
  default     = "nas-test-uefi"
}

variable "vm_tags" {
  description = "Tags associés aux VM de test"
  type        = list(string)
  default     = []
}

variable "enable_uefi" {
  description = "Déployer aussi la VM de test UEFI (différé, décision 23)"
  type        = bool
  default     = false
}

variable "cpu_cores" {
  description = "Nombre de cœurs CPU"
  type        = number
  default     = 2
}

variable "memory_dedicated" {
  description = "RAM dédiée (Mo)"
  type        = number
  default     = 2048
}

variable "network_bridge" {
  description = "Bridge réseau Proxmox"
  type        = string
  default     = "vmbr0"
}
