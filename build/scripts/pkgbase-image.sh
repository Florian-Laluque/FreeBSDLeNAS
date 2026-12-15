#!/bin/sh
# Assemble une image USB read-only A/B depuis le rootfs pkgbase.
#
# Layout (prévu pour une clé de 2 Go, marge ~500 Mo hors partitions) :
#   p1 efi          64m  (FAT16, gptboot.efi pour UEFI : suit bootme)
#   p2 freebsd-boot 64k  (bootcode BIOS gptboot : suit bootme)
#   p3 freebsd-ufs  640m label nasos_a : slot système A
#   p4 freebsd-ufs  640m label nasos_b : slot système B
#   p5 freebsd-ufs  128m label nascfg  : config.json
#
# Chaque slot contient /boot complet + mfsroot.gz + mdlocal.uzip + VERSION.
# L'attribut GPT `bootme` désigne le slot actif (BIOS et UEFI). L'image
# d'update est l'image UFS d'un slot compressée (`*-slot.ufs.gz` + sha256),
# à écrire sur le slot inactif par `nasctl slot-update`.
set -eu

ROOT=$(CDPATH= cd -- "$(dirname "$0")/../.." && pwd)
WORK=${WORK:-$ROOT/work}
BASE_DIR="$WORK/pkgbase"
ROOTFS="$BASE_DIR/root"
# Version = <base system>-<révision FLNAS>, calculée par version.sh après
# installation du rootfs (ex. 15.2-RELEASE-1). Surchargeable par VERSION.
ARCH=${ARCH:-amd64}
P1_SIZE=${P1_SIZE:-64m}
P2_SIZE=${P2_SIZE:-64k}
SLOT_SIZE=${SLOT_SIZE:-640m}
CFG_SIZE=${CFG_SIZE:-128m}
IMG_SIZE=${IMG_SIZE:-1500m}
CONSOLE=${CONSOLE:-comconsole}
NO_CONFIG=${NO_CONFIG:-0}
CONFIG_SOURCE=${TEST_CONFIG:-$ROOT/config/example.json}

if [ "$(id -u)" -eq 0 ]; then
    DOAS=""
else
    DOAS=${DOAS:-doas}
fi

say() { printf '==> %s\n' "$*"; }

[ -d "$ROOTFS" ] || {
    say "rootfs absent : lancement de pkgbase-rootfs.sh"
    sh "$ROOT/build/scripts/pkgbase-rootfs.sh"
}

VERSION=${VERSION:-$(sh "$ROOT/build/scripts/version.sh")}
IMAGENAME=${IMAGENAME:-FreeBSDLeNAS-$VERSION-$ARCH-pkgbase}
IMG="$WORK/$IMAGENAME.img"
UPDATE_GZ="$WORK/$IMAGENAME-slot.ufs.gz"
say "version FreeBSDLeNAS : $VERSION"

say "mise à jour de l'overlay + nasctl"
$DOAS cp -R "$ROOT/overlay/." "$ROOTFS/"
if [ -f "$WORK/ui/nasctl" ]; then
    $DOAS mkdir -p "$ROOTFS/usr/local/bin"
    $DOAS cp "$WORK/ui/nasctl" "$ROOTFS/usr/local/bin/nasctl"
fi

say "fstab + symlinks des fichiers générés"
$DOAS sh -c "test -f '$ROOTFS/etc/fstab' || : > '$ROOTFS/etc/fstab'"
# /usr/local est monté RO depuis l'uzip : les fichiers générés par
# apply-config doivent pointer vers /etc (root RAM) pour rester inscriptibles.
$DOAS mkdir -p "$ROOTFS/usr/local/etc"
for f in smb4.conf nas-accounts.conf; do
    $DOAS ln -sf "/etc/$f" "$ROOTFS/usr/local/etc/$f"
done

say "TLS + clé root de test"
$DOAS mkdir -p "$ROOTFS/var/db/nas/tls" "$ROOTFS/root/.ssh"
if [ ! -f "$ROOTFS/var/db/nas/tls/tls.crt" ]; then
    $DOAS openssl req -x509 -newkey rsa:2048 -nodes -days 3650 \
        -subj "/CN=nas.local" \
        -keyout "$ROOTFS/var/db/nas/tls/tls.key" \
        -out "$ROOTFS/var/db/nas/tls/tls.crt" >/dev/null 2>&1
    $DOAS chmod 600 "$ROOTFS/var/db/nas/tls/tls.key"
fi
root_pub=${ROOT_SSH_PUB:-${HOME:-/root}/.ssh/id_rsa.pub}
if [ -f "$root_pub" ]; then
    $DOAS sh -c "cat '$root_pub' >> '$ROOTFS/root/.ssh/authorized_keys'"
    $DOAS chmod 700 "$ROOTFS/root/.ssh"
    $DOAS chmod 600 "$ROOTFS/root/.ssh/authorized_keys"
fi

say "uzip de /usr/local"
$DOAS rm -f "$BASE_DIR/local.ufs" "$BASE_DIR/mdlocal.uzip"
$DOAS makefs -B little -o label=local -o softupdates=1 -s 700m \
    "$BASE_DIR/local.ufs" "$ROOTFS/usr/local"
$DOAS mkuzip -o "$BASE_DIR/mdlocal.uzip" "$BASE_DIR/local.ufs"
$DOAS rm -f "$BASE_DIR/local.ufs"

say "mfsroot : /usr/local et modules hors RAM"
# Garantie : un pkg install tardif (ajout de paquet à la main sur le rootfs)
# recrée les catalogues de dépôts, qui coûteraient 107 Mo de RAM.
$DOAS rm -rf "$ROOTFS/var/cache/pkg" "$ROOTFS/var/db/pkg/repos"
# Des tmpfs montés sur /usr/local et /boot masquent ces arborescences pendant
# le makefs : ni copie de 280 Mo, ni mv risqué, et les flags schg du rootfs
# restent intacts.
mfs_unmount() {
    $DOAS umount "$ROOTFS/usr/local" 2>/dev/null || true
    $DOAS umount "$ROOTFS/boot" 2>/dev/null || true
}
$DOAS rm -rf "$BASE_DIR/mods"
$DOAS mkdir -p "$BASE_DIR/mods"
# Modules lus depuis le slot (le kernel et le loader ne sont jamais lus dans
# le mfsroot) ; seuls ceux chargeables à chaud sont dupliqués en RAM. Le reste
# reste disponible via le nullfs de /boot sur le slot.
for m in ${MFSROOT_MODULES:-geom_uzip tmpfs pf pflog zfs opensolaris ctl nullfs \
    if_vtnet virtio_pci virtio_blk virtio_scsi virtio_console virtio_balloon \
    virtio_random hv_vmbus hv_netvsc hv_storvsc hv_utils mpr mps mpt smartpqi \
    isp ahci siis coretemp amdtemp ipmi}; do
    if [ -f "$ROOTFS/boot/kernel/$m.ko" ]; then
        $DOAS cp -p "$ROOTFS/boot/kernel/$m.ko" "$BASE_DIR/mods/"
    fi
done
$DOAS mount -t tmpfs tmpfs "$ROOTFS/usr/local"
$DOAS mount -t tmpfs tmpfs "$ROOTFS/boot"
trap 'mfs_unmount' EXIT INT TERM
$DOAS mkdir -p "$ROOTFS/boot/kernel"
$DOAS cp -Rp "$BASE_DIR/mods/." "$ROOTFS/boot/kernel/"
$DOAS rm -rf "$BASE_DIR/mods"
$DOAS rm -f "$BASE_DIR/mfsroot.ufs" "$BASE_DIR/mfsroot.gz"
# Dimensionner l'image sur le contenu réel : tout l'espace de l'image UFS est
# matérialisé en RAM au boot, pas seulement les blocs utilisés. La taille est
# arrondie au bloc de 64 Ko attendu par makefs.
used_kb=$($DOAS du -sk "$ROOTFS" | awk '{print $1}')
mfs_kb=$(( (used_kb * 12 / 10 + 16384 + 63) / 64 * 64 ))
say "mfsroot : ${mfs_kb} Ko pour ${used_kb} Ko utilisés"
$DOAS makefs -B little -o label=nasroot -o softupdates=1 -s "${mfs_kb}k" \
    "$BASE_DIR/mfsroot.ufs" "$ROOTFS"
gzip -c "$BASE_DIR/mfsroot.ufs" > "$BASE_DIR/mfsroot.gz"
$DOAS rm -f "$BASE_DIR/mfsroot.ufs"
mfs_unmount
trap - EXIT INT TERM

say "image du slot système (A/B)"
# Un slot = /boot complet + mfsroot.gz + mdlocal.uzip + VERSION. La même image
# UFS est écrite dans les deux slots au flash ; le slot actif est désigné par
# l'attribut GPT bootme (et non par le contenu).
$DOAS rm -rf "$BASE_DIR/slot"
$DOAS mkdir -p "$BASE_DIR/slot/boot"
$DOAS cp -a "$ROOTFS/boot/." "$BASE_DIR/slot/boot/"
$DOAS cp "$BASE_DIR/mfsroot.gz" "$BASE_DIR/slot/mfsroot.gz"
$DOAS cp "$BASE_DIR/mdlocal.uzip" "$BASE_DIR/slot/mdlocal.uzip"
$DOAS sh -c "printf '%s\n' '$VERSION' > '$BASE_DIR/slot/VERSION'"
$DOAS sh -c "cat > '$BASE_DIR/slot/boot/loader.conf'" <<EOF
tmpfs_load="YES"
mfs_load="YES"
mfs_type="mfs_root"
mfs_name="/mfsroot"
vfs.root.mountfrom="ufs:/dev/ufs/nasroot"
geom_uzip_load="YES"
opensolaris_load="YES"
zfs_load="YES"
pf_load="YES"
pflog_load="YES"
ctl_load="YES"
nullfs_load="YES"
console="$CONSOLE"
EOF
slot_mb=${SLOT_SIZE%[mM]}
slot_kb=$((slot_mb * 1024))
slot_used_kb=$($DOAS du -sk "$BASE_DIR/slot" | awk '{print $1}')
if [ "$slot_used_kb" -ge "$slot_kb" ]; then
    echo "ERREUR: contenu du slot (${slot_used_kb} Ko) >= SLOT_SIZE (${slot_kb} Ko)" >&2
    exit 1
fi
say "slot : ${slot_used_kb} Ko utilisés sur ${slot_kb} Ko"
$DOAS rm -f "$BASE_DIR/slot.ufs"
$DOAS makefs -B little -o label=nasos -o softupdates=1 -s "$SLOT_SIZE" \
    "$BASE_DIR/slot.ufs" "$BASE_DIR/slot"
$DOAS rm -rf "$BASE_DIR/slot"

say "image d'update (slot UFS compressé)"
$DOAS rm -f "$UPDATE_GZ" "$UPDATE_GZ.sha256"
gzip -9 -c "$BASE_DIR/slot.ufs" > "$UPDATE_GZ"
sha256 -q "$UPDATE_GZ" > "$UPDATE_GZ.sha256"
say "update : $(du -h "$UPDATE_GZ" | awk '{print $1}') (sha256 $(cat "$UPDATE_GZ.sha256"))"

say "création de l'image GPT"
$DOAS rm -f "$IMG"
$DOAS truncate -s "$IMG_SIZE" "$IMG"
unit=$($DOAS mdconfig -a -t vnode -f "$IMG")
boot_mnt="$BASE_DIR/mnt-boot"
cfg_mnt="$BASE_DIR/mnt-cfg"
cleanup() {
    $DOAS umount "$boot_mnt" 2>/dev/null || true
    $DOAS umount "$cfg_mnt" 2>/dev/null || true
    [ -n "${unit:-}" ] && $DOAS mdconfig -d -u "$unit" 2>/dev/null || true
}
trap cleanup EXIT INT TERM
$DOAS mkdir -p "$boot_mnt" "$cfg_mnt"

$DOAS gpart create -s gpt "$unit"
$DOAS gpart add -t efi -s "$P1_SIZE" -l efi "$unit"
$DOAS gpart add -t freebsd-boot -s "$P2_SIZE" -l nasboot "$unit"
$DOAS gpart add -t freebsd-ufs -s "$SLOT_SIZE" -l nasos_a "$unit"
$DOAS gpart add -t freebsd-ufs -s "$SLOT_SIZE" -l nasos_b "$unit"
$DOAS gpart add -t freebsd-ufs -s "$CFG_SIZE" -l nascfg "$unit"
$DOAS gpart bootcode -b /boot/pmbr -p /boot/gptboot -i 2 "$unit"
# Slot A actif au premier flash.
$DOAS gpart set -a bootme -i 3 "$unit"

say "p1 EFI (gptboot.efi : suit bootme puis /boot/loader.efi du slot)"
# FAT16 : un ESP de 64 Mo est trop petit pour le nombre minimal de clusters
# FAT32, et UEFI lit FAT16 sans problème.
$DOAS newfs_msdos -F 16 -L EFI "/dev/${unit}p1"
$DOAS mount -t msdosfs "/dev/${unit}p1" "$boot_mnt"
$DOAS mkdir -p "$boot_mnt/EFI/BOOT"
if [ ! -f "$ROOTFS/boot/gptboot.efi" ]; then
    echo "ERREUR: /boot/gptboot.efi absent du rootfs (FreeBSD-bootloader)" >&2
    exit 1
fi
$DOAS cp "$ROOTFS/boot/gptboot.efi" "$boot_mnt/EFI/BOOT/BOOTX64.EFI"
$DOAS umount "$boot_mnt"

say "p3/p4 slots nasos_a / nasos_b"
$DOAS dd if="$BASE_DIR/slot.ufs" of="/dev/${unit}p3" bs=1m 2>/dev/null
$DOAS dd if="$BASE_DIR/slot.ufs" of="/dev/${unit}p4" bs=1m 2>/dev/null

say "p5 configuration"
$DOAS newfs -U -L nascfg "/dev/${unit}p5"
if [ "$NO_CONFIG" != "1" ]; then
    $DOAS mount "/dev/${unit}p5" "$cfg_mnt"
    sed -e 's/"interface": "igb0"/"interface": "vtnet0"/' \
        -e 's#"ipv4": "192.168.1.10/24"#"ipv4": "192.168.1.210/24"#' \
        "$CONFIG_SOURCE" | $DOAS tee "$cfg_mnt/config.json" >/dev/null
    $DOAS umount "$cfg_mnt"
fi

$DOAS mdconfig -d -u "$unit"
unit=""
trap - EXIT INT TERM
$DOAS rmdir "$boot_mnt" "$cfg_mnt" 2>/dev/null || true
$DOAS rm -f "$BASE_DIR/slot.ufs"

sha256 -q "$IMG" > "$IMG.sha256"

say "résultat"
ls -lh "$IMG" "$IMG.sha256" "$UPDATE_GZ" "$UPDATE_GZ.sha256" "$BASE_DIR/mfsroot.gz" "$BASE_DIR/mdlocal.uzip"
echo "Image prête : $IMG"
echo "Image d'update : $UPDATE_GZ (écrire sur le slot inactif via nasctl slot-update)"
