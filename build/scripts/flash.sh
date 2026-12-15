#!/bin/sh
# Flash initial d'une image A/B sur une clé.
# Layout : p1 efi, p2 nasboot, p3 nasos_a, p4 nasos_b, p5 nascfg.
# Le flash initial écrit l'image complète (les deux slots) ; les mises à jour
# d'un NAS installé passent par `nasctl slot-update` sur le slot inactif et ne
# touchent jamais `nascfg`.
#
# SÉCURITÉ : script volontairement non opérationnel dans le squelette.
# Il sera complété avec les offsets lus via `gpart show` sur les labels
# efi/nasboot/nasos_a/nasos_b/nascfg (jamais de numéros de partition en dur).
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/../.." && pwd)
WORK="${WORK:-$ROOT/work}"
: "${DISK:?DISK requis, ex. DISK=da0 — utilisez un label GPT, jamais /dev/ada0p3}"

echo "REFUS: flash non implémenté dans le squelette (DISK=$DISK, work=$WORK)." >&2
echo "Flash initial : dd de l'image complète sur la clé ; mises à jour : nasctl slot-update." >&2
exit 1
