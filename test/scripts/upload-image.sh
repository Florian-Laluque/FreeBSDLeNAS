#!/bin/sh
# Copie l'image de test sur le nœud Proxmox via SSH.
# L'upload par l'API (proxmox_virtual_environment_file) échouait sur un fichier
# de plusieurs centaines de Mo avec "use of closed network connection".
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/../.." && pwd)
: "${NODE_SSH_ADDRESS:?NODE_SSH_ADDRESS required (e.g. proxmox.example.lan)}"

file="$ROOT/work/test.img.qcow2"
[ -f "$file" ] || { echo "missing image: $file" >&2; exit 1; }

scp -o BatchMode=yes "$file" \
    "root@$NODE_SSH_ADDRESS:/var/lib/vz/import/freenasle-nas-test.qcow2"
echo "Image uploaded to $NODE_SSH_ADDRESS"
