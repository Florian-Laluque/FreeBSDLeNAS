#!/bin/sh
# Prépare l'image pkgbase pour le test Proxmox :
#   - écrit config.json dans la partition gpt/nascfg (p5) ;
#   - réapplique le bootcode BIOS sur p2 ;
#   - convertit l'image en qcow2 pour Proxmox.
# À exécuter sur le runner FreeBSD (gpt/mdconfig/newfs disponibles).
#
# Variables : TEST_IMAGE (image source), TEST_CONFIG (config.json à écrire),
# NO_CONFIG=1 (premier boot sans configuration), TEST_IPV4 (défaut
# 192.168.1.210 pour l'image de référence).
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/../.." && pwd)
WORK=${WORK:-$ROOT/work}
SRC=${TEST_IMAGE:-$(find "$WORK" -maxdepth 1 -name 'FreeBSDLeNAS-*-pkgbase.img' | head -n 1)}
if [ -z "$SRC" ]; then
    SRC=$(find "$WORK" -maxdepth 1 -name 'FreeBSDLeNAS-*.img' | head -n 1)
fi
[ -n "$SRC" ] || { echo "image introuvable dans $WORK" >&2; exit 1; }
[ -f "$SRC" ] || { echo "image introuvable: $SRC" >&2; exit 1; }

IMG="$WORK/test.img"
cp "$SRC" "$IMG"

unit=$(mdconfig -a -t vnode -f "$IMG")
trap 'umount "$WORK/mnt-cfg" >/dev/null 2>&1 || true; mdconfig -d -u "$unit" >/dev/null 2>&1 || true' EXIT INT TERM

if ! gpart list "$unit" 2>/dev/null | grep -q 'label: nascfg'; then
    echo "partition nascfg absente : image pkgbase attendue ($SRC)" >&2
    exit 1
fi

# Bootcode BIOS : la partition freebsd-boot est l'index 2.
gpart bootcode -b /boot/pmbr -p /boot/gptboot -i 2 "/dev/$unit"

mkdir -p "$WORK/mnt-cfg"
mount /dev/gpt/nascfg "$WORK/mnt-cfg"
if [ "${NO_CONFIG:-0}" = "1" ]; then
    # Premier démarrage : aucune config.json sur gpt/nascfg.
    echo "Image de test SANS configuration (premier boot)."
elif [ -n "${TEST_CONFIG:-}" ]; then
    # Configuration prête à l'emploi (IP et mot de passe fixes).
    cp "$TEST_CONFIG" "$WORK/mnt-cfg/config.json"
else
    # Sur la VM de test, la carte est vtnet0 (virtio) et on utilise une IP
    # statique dédiée (pas de serveur DHCP garanti sur ce réseau).
    sed -e 's/"interface": "igb0"/"interface": "vtnet0"/' \
        -e "s#\"ipv4\": \"192.168.1.10/24\"#\"ipv4\": \"${TEST_IPV4:-192.168.1.210}/24\"#" \
        "$ROOT/config/example.json" > "$WORK/mnt-cfg/config.json"
fi
umount "$WORK/mnt-cfg"
mdconfig -d -u "$unit"
trap - EXIT INT TERM

qemu-img convert -O qcow2 "$IMG" "$WORK/test.img.qcow2"
echo "Image de test prête: $WORK/test.img.qcow2"
