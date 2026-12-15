# Third-party notices

FreeBSDLeNAS itself is distributed under the **BSD 2-Clause License** (see
[`LICENSE`](LICENSE)). The repository and the generated image include or
depend on third-party components with their own licenses. Those licenses apply
to the respective components and are not changed by the project license.

## Vendored in this repository

| Component | Location | License | Notice |
|---|---|---|---|
| xterm.js | `ui/internal/web/static/xterm/xterm.js`, `xterm.css` | MIT | `ui/internal/web/static/xterm/LICENSE-xterm` |
| xterm-addon-fit | `ui/internal/web/static/xterm/addon-fit.js` | MIT | `ui/internal/web/static/xterm/LICENSE-addon-fit` |

Keep the existing license files and copyright notices when redistributing the
UI assets.

## Go modules used by `nasctl` / `nas-mcp`

The Go binaries are statically compiled with the following modules (see
`ui/go.mod` / `ui/go.sum` for the authoritative versions):

| Module | License |
|---|---|
| Go standard library | BSD-3-Clause |
| `github.com/coder/websocket` | ISC |
| `github.com/creack/pty` | MIT |
| `github.com/modelcontextprotocol/go-sdk` | MIT / Apache-2.0 (see module `LICENSE` for the transition terms) |
| `github.com/google/jsonschema-go` | MIT |
| `github.com/segmentio/asm` | MIT |
| `github.com/segmentio/encoding` | MIT |
| `github.com/yosida95/uritemplate/v3` | BSD-3-Clause |
| `golang.org/x/oauth2` | BSD-3-Clause |
| `golang.org/x/sys` | BSD-3-Clause |

The full license texts are available in the respective module source
repositories and in the Go module cache; the `LICENSE` and
`THIRD-PARTY.md` files (plus xterm.js notices) are copied into the image at
`/usr/local/share/FreeBSDLeNAS/`.

## Components included in the generated FreeBSD image

The image is assembled at build time from official signed FreeBSD
repositories, not from source vendored in this repository:

- **FreeBSD pkgbase** (`FreeBSD-set-minimal`, kernel, bootloader, ssh, NFS,
  jail, pf, bhyve, geom, ctld, ZFS, etc.): predominantly BSD-2-Clause and
  BSD-3-Clause, with other permissive licenses included in the FreeBSD base
  system. See the FreeBSD source tree `COPYRIGHT` and package metadata.
- **FreeBSD ports packages** (`ports.txt`: Bastille, git-lite, samba425,
  smartmontools, vm-bhyve, bhyve-firmware): licenses vary by package (for
  example BSD-style for Bastille/vm-bhyve, GPL-2.0 for git/smartmontools, and
  GPL-3.0 for Samba). Package metadata and license texts installed by each
  package remain authoritative.
- **Templates applied inside jails** (BastilleBSD templates, Garage, etc.) are
  installed by Bastille at deployment time and retain their own upstream
  licenses.

When redistributing a built image, comply with each included package's license.
For copyleft components such as Samba, ensure recipients can obtain the
corresponding sources (for example via the official FreeBSD package/ports
repositories or a written offer), and preserve license notices installed by
the packages. The FreeBSDLeNAS source repository itself does not relicense
those components.

## Trademarks

FreeBSD is a registered trademark of The FreeBSD Foundation. FreeBSDLeNAS is an
independent project and is not affiliated with or endorsed by The FreeBSD
Foundation.
