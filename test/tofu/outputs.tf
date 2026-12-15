output "vm_bios" {
  description = "VM de test bootée en BIOS"
  value = {
    id        = proxmox_virtual_environment_vm.nas_bios.vm_id
    name      = proxmox_virtual_environment_vm.nas_bios.name
    ipv4      = proxmox_virtual_environment_vm.nas_bios.ipv4_addresses
  }
}

output "vm_uefi" {
  description = "VM de test bootée en UEFI (null si désactivée)"
  value = var.enable_uefi ? {
    id   = proxmox_virtual_environment_vm.nas_uefi[0].vm_id
    name = proxmox_virtual_environment_vm.nas_uefi[0].name
    ipv4 = proxmox_virtual_environment_vm.nas_uefi[0].ipv4_addresses
  } : null
}
