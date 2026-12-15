#!/bin/sh
# Déchiffre secrets.enc.yaml avec SOPS (CLI) et émet des exports shell pour
# OpenTofu. Le provider carlpett/sops n'a pas de build freebsd/amd64.
#
# Usage (depuis test/tofu) :
#   eval "$(sh ../scripts/proxmox-env.sh ../secrets.enc.yaml)"
set -eu

file=${1:-../secrets.enc.yaml}
[ -f "$file" ] || { echo "fichier SOPS absent: $file" >&2; exit 1; }

yaml=$(sops -d "$file")
u=$(printf '%s\n' "$yaml" | sed -n 's/^[[:space:]]*username:[[:space:]]*"\{0,1\}\([^"]*\)"\{0,1\}[[:space:]]*$/\1/p' | head -n 1)
p=$(printf '%s\n' "$yaml" | sed -n 's/^[[:space:]]*password:[[:space:]]*"\{0,1\}\([^"]*\)"\{0,1\}[[:space:]]*$/\1/p' | head -n 1)

if [ -z "$u" ] || [ -z "$p" ]; then
    echo "identifiants Proxmox introuvables dans $file" >&2
    exit 1
fi

esc() { printf '%s' "$1" | sed "s/'/'\\\\''/g"; }
printf "export TF_VAR_proxmox_username='%s'\n" "$(esc "$u")"
printf "export TF_VAR_proxmox_password='%s'\n" "$(esc "$p")"
