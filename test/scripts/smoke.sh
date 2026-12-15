#!/bin/sh
# Smoke tests après déploiement : UI HTTPS et port SSH sur chaque VM.
set -eu

: "${NAS_TEST_HOSTS:?NAS_TEST_HOSTS requis (hôtes séparés par des espaces)}"

for host in $NAS_TEST_HOSTS; do
    echo "--- $host ---"
    curl -skf --max-time 20 "https://$host:8181/" >/dev/null || {
        echo "UI HTTPS inaccessible sur $host" >&2
        exit 1
    }
    nc -z -w 5 "$host" 22 || {
        echo "SSH inaccessible sur $host" >&2
        exit 1
    }
done
echo "Smoke tests OK"
