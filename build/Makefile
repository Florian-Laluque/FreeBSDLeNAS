# FreeBSDLeNAS — orchestration du build.
#
# Règle : une étape = un runner step, tout est synchrone. Ne jamais backgroundé.
# Usage typique (runner FreeBSD, doas sans mot de passe) :
#   make -C build all
#
# Variables surchargeables : WORK, VERSION, RELEASE, ARCH, PKG_BASE_URL, PKG_PORTS_URL.

SHELL := /bin/sh
# make -C build place le cwd dans build/ : `..` est la racine du dépôt.
# CURDIR n'existe pas dans bmake (FreeBSD), seulement .CURDIR.
ROOT := ..

.PHONY: all ui mcp pkgbase-root pkgbase-image version flash clean

# Chaîne pkgbase : rootfs minimal + image GPT (docs/BUILD-PKGBASE.md).
all: ui pkgbase-image

ui:
	mkdir -p "$(ROOT)/work/ui"
	cd "$(ROOT)/ui" && CGO_ENABLED=0 GOOS=freebsd GOARCH=amd64 \
		go build -trimpath -o "$(ROOT)/work/ui/nasctl" .

# `pkgbase-image` construit le rootfs s'il manque, et embarque le binaire
# produit par `ui`.
pkgbase-root:
	sh scripts/pkgbase-rootfs.sh

pkgbase-image:
	sh scripts/pkgbase-image.sh

version:
	sh scripts/version.sh

# Binaire MCP pour le poste de l'admin (Linux/FreeBSD/macOS). Il n'est pas
# copié dans l'image : c'est un client de l'API, pas un service du NAS.
mcp:
	mkdir -p "$(ROOT)/work/ui"
	cd "$(ROOT)/ui" && CGO_ENABLED=0 \
		go build -trimpath -o "$(ROOT)/work/ui/nas-mcp" ./cmd/nas-mcp

flash:
	sh scripts/flash.sh

clean:
	rm -rf -- "$(ROOT)/work"
