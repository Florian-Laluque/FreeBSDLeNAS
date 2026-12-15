#!/bin/sh
# EXPÉRIMENTAL : construit un rootfs FreeBSDLeNAS depuis pkgbase minimal +
# paquets de ports. C'est la chaîne de build par défaut (`make -C build all`).
#
# Sortie : work/pkgbase/root (rootfs complet) + mesures.
# L'assemblage GPT/mfsroot/uzip est l'étape suivante (docs/BUILD-PKGBASE.md).
set -eu

ROOT=$(CDPATH= cd -- "$(dirname "$0")/../.." && pwd)
WORK=${WORK:-$ROOT/work}
BASE_DIR="$WORK/pkgbase"
ROOTFS="$BASE_DIR/root"
REPOS="$BASE_DIR/repos"
RELEASE=${RELEASE:-15.2-RELEASE}
ARCH=${ARCH:-amd64}
# base_release_N correspond à la mineure 15.N (15.2 -> base_release_2).
BASE_REPO=${PKG_BASE_URL:-https://pkg.freebsd.org/FreeBSD:15:${ARCH}/base_release_2}
PORTS_REPO=${PKG_PORTS_URL:-https://pkg.freebsd.org/FreeBSD:15:${ARCH}/latest}
BASE_FP=${PKG_BASE_FINGERPRINTS:-/usr/share/keys/pkgbase-15}
PORTS_FP=${PKG_PORTS_FINGERPRINTS:-/usr/share/keys/pkg}

if [ "$(id -u)" -eq 0 ]; then
    DOAS=""
else
    DOAS=${DOAS:-doas}
fi

say() { printf '==> %s\n' "$*"; }

say "nettoyage $BASE_DIR"
# Les fichiers système installés par pkg portent le flag schg (immuable) :
# sans chflags, un rebuild sur un rootfs existant échoue.
$DOAS chflags -R noschg "$BASE_DIR" 2>/dev/null || true
$DOAS rm -rf "$BASE_DIR"
mkdir -p "$REPOS" "$ROOTFS/etc/pkg" "$ROOTFS/var/db/pkg"

$DOAS chown -R 0:0 "$ROOTFS"

cat > "$REPOS/FreeBSD.conf" <<EOF
FreeBSD-base: {
  url: "pkg+${BASE_REPO}",
  mirror_type: "srv",
  signature_type: "fingerprints",
  fingerprints: "${BASE_FP}",
  enabled: yes
}
FreeBSD-ports: {
  url: "pkg+${PORTS_REPO}",
  mirror_type: "srv",
  signature_type: "fingerprints",
  fingerprints: "${PORTS_FP}",
  enabled: yes
}
EOF

say "installation pkgbase minimal"
# shellcheck disable=SC2046
$DOAS pkg -R "$REPOS" -r "$ROOTFS" install -y $(cat "$ROOT/build/packages/pkgbase.txt")

say "installation des ports"
# Liste unique dans build/packages/ports.txt (validée par une CI propre).
# git-lite : même besoin que git pour Bastille, sans le poids de git complet.
PORTS=$(grep -v '^[[:space:]]*#' "$ROOT/build/packages/ports.txt" | tr '\n' ' ')
# shellcheck disable=SC2086
$DOAS pkg -R "$REPOS" -r "$ROOTFS" install -y $PORTS

say "overlay + nasctl"
$DOAS cp -R "$ROOT/overlay/." "$ROOTFS/"
if [ -f "$WORK/ui/nasctl" ]; then
    $DOAS mkdir -p "$ROOTFS/usr/local/bin"
    $DOAS cp "$WORK/ui/nasctl" "$ROOTFS/usr/local/bin/nasctl"
fi

say "licences et notices tierces"
$DOAS mkdir -p "$ROOTFS/usr/local/share/FreeBSDLeNAS/licenses"
$DOAS cp "$ROOT/LICENSE" "$ROOT/THIRD-PARTY.md" "$ROOTFS/usr/local/share/FreeBSDLeNAS/"
$DOAS cp -R "$ROOT/third_party/licenses/." "$ROOTFS/usr/local/share/FreeBSDLeNAS/licenses/"
$DOAS cp "$ROOT/ui/internal/web/static/xterm/LICENSE-xterm" \
    "$ROOTFS/usr/local/share/FreeBSDLeNAS/LICENSE-xterm"
$DOAS cp "$ROOT/ui/internal/web/static/xterm/LICENSE-addon-fit" \
    "$ROOTFS/usr/local/share/FreeBSDLeNAS/LICENSE-addon-fit"

say "élagage docs/man/includes/static"
$DOAS rm -rf \
    "$ROOTFS/usr/share/man" "$ROOTFS/usr/share/doc" \
    "$ROOTFS/usr/share/examples" "$ROOTFS/usr/share/games" \
    "$ROOTFS/usr/tests" "$ROOTFS/usr/include" \
    "$ROOTFS/usr/local/share/man" "$ROOTFS/usr/local/share/doc" \
    "$ROOTFS/usr/local/include"
# Les bibliothèques statiques ne servent pas au runtime.
$DOAS find "$ROOTFS/usr/local/lib" -name '*.a' -delete 2>/dev/null || true

# Le root est monté en RAM : tout ce qui y est stocké coûte de la mémoire pour
# toute la durée de vie de la machine. On retire donc ce qui n'est pas du
# runtime strict.
say "élagage runtime (root RAM)"
# Cache des paquets téléchargés et catalogues de dépôts : pkg les re-télécharge
# au besoin. local.sqlite reste (pkg info/local).
$DOAS rm -rf "$ROOTFS/var/cache/pkg" "$ROOTFS/var/db/pkg/repos"
# Sources de localedef et catalogues de messages : l'anglais suffit.
$DOAS rm -rf "$ROOTFS/usr/share/i18n" "$ROOTFS/usr/share/dict"
$DOAS sh -c "find '$ROOTFS/usr/share/locale' -mindepth 1 -maxdepth 1 \
    ! -name 'en_US.UTF-8' -exec rm -rf {} +" 2>/dev/null || true
# Base magic de file(1) : file -s est utilisé par le classifieur de disques
# (décision 44) pour distinguer EMPTY d'un disque étranger. On garde la base
# compilée (magic.mgc), pas les sources.
$DOAS rm -f "$ROOTFS/usr/share/misc/magic"

say "mesures"
$DOAS du -sh "$ROOTFS"
$DOAS du -sh "$ROOTFS/usr" "$ROOTFS/usr/local" "$ROOTFS/boot" 2>/dev/null || true
$DOAS du -sh "$ROOTFS/usr/local/libexec/git-core" 2>/dev/null || true
$DOAS pkg -r "$ROOTFS" info 2>/dev/null | wc -l | sed 's/^/paquets installés : /'

echo
echo "Rootfs prêt : $ROOTFS"
echo "Prochaine étape : makefs/mkuzip + GPT (docs/BUILD-PKGBASE.md)."
