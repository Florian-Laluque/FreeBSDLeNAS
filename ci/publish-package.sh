#!/bin/sh
# Publie l'image et l'image d'update dans le registre de Packages Forgejo
# (package générique). Appelé par la CI uniquement sur un tag release.
#
# Variables :
#   PKG_FORGEJO_URL   Forgejo base URL (default https://forgejo.example.com;
#                     FORGEJO_URL is accepted as a local alias only, Forgejo
#                     rejects variable names starting with FORGEJO_)
#   FORGEJO_TOKEN     token with write:package scope (secret CI)
#   PACKAGE_OWNER     propriétaire (défaut flobb)
#   PACKAGE_NAME      nom du Package (défaut FreeBSDLeNAS)
#   VERSION           version (défaut : build/scripts/version.sh)
#   WORK              répertoire des artefacts (défaut <repo>/work)
#   ARCH              architecture (défaut amd64)
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
WORK=${WORK:-$ROOT/work}
ARCH=${ARCH:-amd64}
URL=${PKG_FORGEJO_URL:-${FORGEJO_URL:-https://forgejo.example.com}}
OWNER=${PACKAGE_OWNER:-flobb}
NAME=${PACKAGE_NAME:-FreeBSDLeNAS}
VERSION=${VERSION:-$(sh "$ROOT/build/scripts/version.sh")}
TOKEN=${FORGEJO_TOKEN:?FORGEJO_TOKEN requis (scope write:package)}

prefix="$WORK/FreeBSDLeNAS-$VERSION-$ARCH-pkgbase"
files="$prefix.img $prefix.img.sha256 $prefix-slot.ufs.gz $prefix-slot.ufs.gz.sha256"

for f in $files; do
    [ -f "$f" ] || { echo "artefact absent: $f" >&2; exit 1; }
done

for f in $files; do
    base=$(basename "$f")
    echo "Package $NAME/$VERSION : $base ($(du -h "$f" | awk '{print $1}'))"
    curl -fsS -X PUT \
        -H "Authorization: token $TOKEN" \
        --upload-file "$f" \
        "$URL/api/packages/$OWNER/generic/$NAME/$VERSION/$base"
    echo
done

echo "Package publié : $URL/$OWNER/-/packages/generic/$NAME/$VERSION"
