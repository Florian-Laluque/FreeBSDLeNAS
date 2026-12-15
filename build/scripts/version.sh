#!/bin/sh
# Calcule la version FreeBSDLeNAS : <base system>-<révision FLNAS>.
#   base       = version du paquet pkgbase installé dans work/pkgbase/root
#                (FreeBSD-kernel-generic, ex. 15.2 -> 15.2-RELEASE, 15.1p8 -> 15.1-RELEASE-p8)
#   révision   = contenu du fichier VERSION (incrémenté à chaque release :
#                patch base system ou correctif de sécurité ports)
# Sortie : ex. 15.2-RELEASE-1
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/../.." && pwd)
ROOTFS=${ROOTFS:-$ROOT/work/pkgbase/root}
BASE=${BASE_VERSION:-}

if [ -z "$BASE" ]; then
    if [ -d "$ROOTFS" ]; then
        if [ "$(id -u)" -eq 0 ]; then
            v=$(pkg -r "$ROOTFS" query '%v' FreeBSD-kernel-generic 2>/dev/null || true)
        else
            v=$(doas pkg -r "$ROOTFS" query '%v' FreeBSD-kernel-generic 2>/dev/null || true)
        fi
    fi
    [ -n "${v:-}" ] || v=$(freebsd-version -u 2>/dev/null || echo 15.2-RELEASE)
    case "$v" in
        *-RELEASE*) BASE=$v ;;
        *p*)         BASE="${v%p*}-RELEASE-p${v##*p}" ;;
        *)           BASE="$v-RELEASE" ;;
    esac
fi

REV=$(tr -d '[:space:]' < "$ROOT/VERSION" 2>/dev/null || echo 1)
case "$REV" in
    ''|*[!0-9]*) echo "VERSION invalide: $REV" >&2; exit 1 ;;
esac

echo "$BASE-$REV"
