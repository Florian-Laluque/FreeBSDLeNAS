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

TMP=$(mktemp)
trap 'rm -f "$TMP"' EXIT INT TERM
published=0
for f in $files; do
    base=$(basename "$f")
    echo "Package $NAME/$VERSION : $base ($(du -h "$f" | awk '{print $1}'))"
    code=$(curl -sS -o "$TMP" -w '%{http_code}' -X PUT \
        -H "Authorization: token $TOKEN" \
        --upload-file "$f" \
        "$URL/api/packages/$OWNER/generic/$NAME/$VERSION/$base")
    case "$code" in
        200|201)
            published=1
            echo "  uploaded"
            ;;
        409)
            # The package version/asset already exists (e.g. re-running a tag).
            # Keep the existing Forgejo Package and let the job continue to the
            # official GitHub Release publication.
            echo "  already exists; skipping"
            ;;
        *)
            echo "  upload failed (HTTP $code):" >&2
            cat "$TMP" >&2
            exit 1
            ;;
    esac
done

if [ "$published" = "1" ]; then
    echo "Package published: $URL/$OWNER/-/packages/generic/$NAME/$VERSION"
else
    echo "Package already present: $URL/$OWNER/-/packages/generic/$NAME/$VERSION"
fi
