#!/bin/sh
# Publish the FreeBSDLeNAS image and A/B update as a GitHub Release.
# Called from the Forgejo CI on a release tag; GitHub is only used to host
# the public repository and release downloads (the build stays on FreeBSD).
#
# Environment:
#   GH_RELEASE_TOKEN           required; fine-grained PAT with Contents: write
#   GH_RELEASE_REPOSITORY      required; owner/repo on GitHub
#                              (GITHUB_RELEASE_TOKEN / GITHUB_RELEASE_REPOSITORY accepted
#                              as local aliases; GITHUB_* CI variables are not used)
#   GH_API_URL                 GitHub API base (default https://api.github.com)
#   GH_RELEASE_TAG             tag name (default: computed VERSION)
#   VERSION                    version (default: build/scripts/version.sh)
#   WORK                       build directory (default: <repo>/work)
#   ARCH                       architecture (default: amd64)
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
WORK=${WORK:-$ROOT/work}
ARCH=${ARCH:-amd64}
API=${GH_API_URL:-https://api.github.com}
TOKEN=${GH_RELEASE_TOKEN:-${GITHUB_RELEASE_TOKEN:-}}
REPO=${GH_RELEASE_REPOSITORY:-${GITHUB_RELEASE_REPOSITORY:-}}
VERSION=${VERSION:-$(sh "$ROOT/build/scripts/version.sh")}
TAG=${GH_RELEASE_TAG:-${GITHUB_RELEASE_TAG:-$VERSION}}

[ -n "$TOKEN" ] || { echo "GH_RELEASE_TOKEN (or GITHUB_RELEASE_TOKEN) is required" >&2; exit 1; }
[ -n "$REPO" ] || { echo "GH_RELEASE_REPOSITORY (or GITHUB_RELEASE_REPOSITORY) is required" >&2; exit 1; }
case "$VERSION" in
    *[!A-Za-z0-9._-]*) echo "invalid version: $VERSION" >&2; exit 1 ;;
esac
case "$TAG" in
    *[!A-Za-z0-9._-]*) echo "invalid tag: $TAG" >&2; exit 1 ;;
esac

prefix="$WORK/FreeBSDLeNAS-$VERSION-$ARCH-pkgbase"
files="$prefix.img $prefix.img.sha256 $prefix-slot.ufs.gz $prefix-slot.ufs.gz.sha256"
for f in $files; do
    [ -f "$f" ] || { echo "missing release asset: $f" >&2; exit 1; }
done

api="$API/repos/$REPO"

TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT INT TERM

# Check whether a release for this tag already exists (idempotent retries).
code=$(curl -sS -o "$TMP/release.json" -w '%{http_code}' \
    -H "Authorization: Bearer $TOKEN" \
    -H "Accept: application/vnd.github+json" \
    -H "X-GitHub-Api-Version: 2022-11-28" \
    "$api/releases/tags/$TAG")

if [ "$code" = "200" ]; then
    echo "GitHub release $TAG already exists for $REPO; reusing it"
elif [ "$code" = "404" ]; then
    # Build release notes safely as JSON (escape backslashes, quotes, newlines).
    printf 'FreeBSDLeNAS %s\n\n' "$VERSION" > "$TMP/body.txt"
    printf 'Full installation image (A/B slots) and slot update image, with SHA-256 checksums.\n' >> "$TMP/body.txt"
    printf 'See docs/UPDATE.md for upgrade and rollback instructions.\n' >> "$TMP/body.txt"
    awk 'BEGIN{ORS=""} {gsub(/\\/,"\\\\"); gsub(/"/,"\\\""); gsub(/\r/,""); if (NR>1) printf "\\n"; printf "%s", $0}' \
        "$TMP/body.txt" > "$TMP/body.json"
    cat > "$TMP/release-request.json" <<EOF
{"tag_name":"$TAG","name":"FreeBSDLeNAS $VERSION","body":"$(cat "$TMP/body.json")","draft":false,"prerelease":false}
EOF
    code=$(curl -sS -o "$TMP/release.json" -w '%{http_code}' \
        -X POST \
        -H "Authorization: Bearer $TOKEN" \
        -H "Accept: application/vnd.github+json" \
        -H "X-GitHub-Api-Version: 2022-11-28" \
        -H "Content-Type: application/json" \
        --data-binary "@$TMP/release-request.json" \
        "$api/releases")
    if [ "$code" != "201" ]; then
        echo "GitHub release creation failed (HTTP $code):" >&2
        cat "$TMP/release.json" >&2
        exit 1
    fi
    echo "Created GitHub release $TAG for $REPO"
else
    echo "GitHub release lookup failed (HTTP $code):" >&2
    cat "$TMP/release.json" >&2
    exit 1
fi

release_id=$(grep -o '"id"[[:space:]]*:[[:space:]]*[0-9][0-9]*' "$TMP/release.json" | head -n 1 | sed 's/.*://; s/[[:space:]]//g')
[ -n "$release_id" ] || { echo "unable to parse GitHub release id" >&2; cat "$TMP/release.json" >&2; exit 1; }

upload_url=$(sed -n 's/.*"upload_url"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' "$TMP/release.json" | head -n 1)
[ -n "$upload_url" ] || { echo "unable to parse GitHub upload_url" >&2; cat "$TMP/release.json" >&2; exit 1; }
upload_url=${upload_url%%\{*}

for f in $files; do
    base=$(basename "$f")
    size=$(wc -c < "$f" | tr -d '[:space:]')
    echo "Uploading $base ($size bytes) to GitHub release $TAG..."
    code=$(curl -sS -o "$TMP/upload.json" -w '%{http_code}' \
        -X POST \
        -H "Authorization: Bearer $TOKEN" \
        -H "Accept: application/vnd.github+json" \
        -H "X-GitHub-Api-Version: 2022-11-28" \
        -H "Content-Type: application/octet-stream" \
        --upload-file "$f" \
        "$upload_url?name=$base")
    if [ "$code" = "201" ]; then
        echo "  $base uploaded"
    elif [ "$code" = "422" ] && grep -q 'already_exists' "$TMP/upload.json"; then
        echo "  $base already exists on the release; skipping"
    else
        echo "  upload of $base failed (HTTP $code):" >&2
        cat "$TMP/upload.json" >&2
        exit 1
    fi
done

echo "GitHub release published: https://github.com/$REPO/releases/tag/$TAG"
