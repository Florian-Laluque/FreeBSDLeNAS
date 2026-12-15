#!/bin/sh
# Provisionnement Garage single-node dans une jail Bastille.
# Ce script est idempotent : les secrets, le layout et la clé par défaut ne
# sont créés qu'une fois. Les données vivent sous /var/db/garage (dataset jail).
set -eu

CFG=/usr/local/etc/garage.toml
STATE=/var/db/garage
MARKER="$STATE/.nas-provisioned"
CREDS="$STATE/.nas-s3-credentials"

mkdir -p "$STATE"
chown garage:garage "$STATE"
chmod 700 "$STATE"

if ! grep -q 'Managed by FreeBSDLeNAS' "$CFG" 2>/dev/null; then
    RPC_SECRET=$(openssl rand -hex 32)
    ADMIN_TOKEN=$(openssl rand -base64 32 | tr -d '\n')
    METRICS_TOKEN=$(openssl rand -base64 32 | tr -d '\n')
    cat > "$CFG" <<EOF
# Managed by FreeBSDLeNAS Bastille template (www/garage).
metadata_dir = "$STATE/meta"
data_dir = "$STATE/data"
db_engine = "sqlite"

replication_factor = 1

rpc_bind_addr = "127.0.0.1:3901"
rpc_public_addr = "127.0.0.1:3901"
rpc_secret = "$RPC_SECRET"

[s3_api]
s3_region = "garage"
api_bind_addr = "0.0.0.0:3900"
root_domain = ".s3.garage.localhost"

[s3_web]
bind_addr = "127.0.0.1:3902"
root_domain = ".web.garage.localhost"
index = "index.html"

[admin]
api_bind_addr = "127.0.0.1:3903"
admin_token = "$ADMIN_TOKEN"
metrics_token = "$METRICS_TOKEN"
EOF
    chown garage:garage "$CFG"
    chmod 640 "$CFG"
fi

# Démarrage idempotent du service.
service garage onestart >/dev/null 2>&1 || service garage start >/dev/null 2>&1 || true

if [ ! -f "$MARKER" ]; then
    node=""
    i=0
    while [ "$i" -lt 30 ]; do
        node=$(/usr/local/bin/garage -c "$CFG" status 2>/dev/null |
            awk '$1 ~ /^[0-9a-f]+$/ && length($1) >= 16 {print $1; exit}')
        [ -n "$node" ] && break
        i=$((i + 1))
        sleep 1
    done
    if [ -z "$node" ]; then
        echo "Garage: nœud introuvable après démarrage" >&2
        tail -20 /var/log/garage.log 2>/dev/null >&2 || true
        exit 1
    fi
    /usr/local/bin/garage -c "$CFG" layout assign -z dc1 -c 10G "$node"
    /usr/local/bin/garage -c "$CFG" layout apply --version 1
    : > "$MARKER"
    chown garage:garage "$MARKER"
fi

if [ ! -f "$CREDS" ]; then
    /usr/local/bin/garage -c "$CFG" bucket create default 2>/dev/null || true
    keyout=$(/usr/local/bin/garage -c "$CFG" key create default 2>&1)
    /usr/local/bin/garage -c "$CFG" bucket allow --read --write --owner default --key default
    ip=$(ifconfig 2>/dev/null | awk '/inet / && $2 != "127.0.0.1" {print $2; exit}')
    [ -n "$ip" ] || ip=$(hostname)
    {
        echo "endpoint=http://$ip:3900"
        echo "region=garage"
        echo "$keyout"
    } > "$CREDS"
    chown garage:garage "$CREDS"
    chmod 600 "$CREDS"
fi

echo "=== Garage S3 ==="
cat "$CREDS"
