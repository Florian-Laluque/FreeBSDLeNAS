# MCP — controlling the appliance from an agent

**Scope**: all of `/api/v1`, **excluding S3/Garage**. S3 object operations
remain the responsibility of an S3 client or a separate S3 MCP; the NAS MCP can
create the Garage jail and return its endpoint, but does not proxy objects.

## Principle

The UI is already API-first (decision 38). The MCP is a **curated layer**:

```text
Agent / LLM
   │  MCP (stdio)
   ▼
nas-mcp
   │  HTTPS + admin session
   ▼
/api/v1
   │
   ▼
nasctl / zfs / pw / bastille / samba / pf
```

The MCP does not execute shell commands and does not write directly to `/etc`.
It calls the same endpoints as the UI. A generated OpenAPI client ensures the
schemas stay aligned; the MCP tools remain **manual and limited** so as not to
expose the 85 raw operations.

## Authentication

Phase 1: the MCP server connects with the admin password
(`NAS_PASSWORD` or `--password`), obtains the `nas_session` cookie and reuses
it. It logs in again once on `401`.

Later phase: dedicated API tokens (`POST /api/v1/tokens`, `read`/`write`/`admin`
scopes, hashed on `/conf`, revocable) to avoid storing the admin password in
the agent's environment.

The server accepts a self-signed certificate only with `--insecure`
(or via `NAS_INSECURE=1`).

## MCP tools

### Read

| Tool | Endpoint |
|---|---|
| `nas_status` | `GET /api/v1/status` |
| `nas_dashboard` | `GET /api/v1/dashboard` |
| `nas_disks` | `GET /api/v1/disks` |
| `nas_pools` | `GET /api/v1/pools` |
| `nas_pool_info` | `GET /api/v1/pools/info` |
| `nas_pool_status` | `GET /api/v1/pools/{name}/status` |
| `nas_network` | `GET /api/v1/network` |
| `nas_shares_smb` | `GET /api/v1/shares/smb` |
| `nas_shares_nfs` | `GET /api/v1/shares/nfs` |
| `nas_accounts` | `GET /api/v1/accounts` (hash masked) |
| `nas_bastille_jails` | `GET /api/v1/bastille/jails` |
| `nas_bastille_templates` | `GET /api/v1/bastille/templates` |
| `nas_job` | `GET /api/v1/bastille/jobs/{id}` |
| `nas_browse` | `GET /api/v1/files/browse?path=...` |
| `nas_config` | `GET /api/v1/config` (secrets masked) |

### Safe writes

| Tool | Endpoint |
|---|---|
| `nas_dataset_create` | `POST /api/v1/pools/{name}/datasets` |
| `nas_snapshot_create` | `POST /api/v1/snapshots` |
| `nas_smb_share_create` | `POST /api/v1/shares/smb` |
| `nas_nfs_export_create` | `POST /api/v1/shares/nfs` |
| `nas_account_create` | `POST /api/v1/accounts/users` |
| `nas_account_password` | `POST /api/v1/accounts/users/{name}/password` |
| `nas_jail_create` | `POST /api/v1/bastille/jails` |
| `nas_jail_action` | `POST /api/v1/bastille/jails/{name}/{start\|stop\|restart}` |
| `nas_template_apply` | `POST /api/v1/bastille/templates/apply` (returns a job) |
| `nas_network_save` | `PUT /api/v1/network` |
| `nas_network_apply` | `POST /api/v1/network/apply` |

### Destructive — mandatory two-step flow

| Tool | Endpoint |
|---|---|
| `nas_storage_preview` | `POST /api/v1/storage/preview` |
| `nas_storage_execute` | `POST /api/v1/storage/execute` |

`nas_storage_execute` requires the `token` returned by the preview, the exact
`confirmation`, and `confirm=true`. The MCP server never constructs `confirm`
from a model decision: the client must supply the value after human approval.

### Not exposed by default

- raw `PUT /api/v1/config` (bypasses curation and can write secrets);
- `GET /api/v1/config` without redaction;
- the jail WebSocket console (decision 55): no interactive terminal driven by
  an LLM; a future non-interactive `jail_exec` should be allowlisted and
  confirmed;
- any shell/exec, arbitrary upload, or S3 operation.

## Redaction

The MCP never returns:

- `system.admin_password_hash`;
- `accounts.users[].password_hash`;
- Samba/Garage secrets;
- cookies/tokens.

`nas_config` returns a copy with those fields replaced by `"***"`.

## Security

- `--read-only` mode: write and destructive tools are not registered.
- Destructive actions remain subject to the 5-minute token + NAS audit log.
- Tools are idempotent wherever the API is; long-running jobs return a `job_id`
  and `nas_job` provides progress tracking.
- Local logging of MCP calls (tool name, target, result), without secrets.
- No new network surface on the NAS in phase 1: the MCP binary runs on the
  admin's workstation and connects over HTTPS to `https://nas:8181`.

## Implementation

### Done

- `ui/cmd/nas-mcp`: Go binary, stdio transport.
- HTTP client: login, cookie, re-login on `401`, self-signed TLS via
  `--insecure`, JSON errors.
- **28 tools**: reads, safe writes, destructive preview/execute.
- `--read-only`: only read tools are registered.
- `--selftest`: connects and runs `GET /status`, useful for diagnostics.
- Redaction of `nas_config`, `nas_accounts`, and secrets in `nas_job`.
- Unit tests: login, 401/re-login, redaction, tool list, destructive guard.
- Real test on the VM: `nas_status`, `nas_config` (hashes masked),
  `nas_storage_execute` with `confirm=false` rejected.

### To do

- Dedicated API tokens (`read`/`write`/`admin`) so the admin password does not
  need to be stored in the agent's environment.
- Optional HTTP MCP transport.
- MCP resources/prompts (`nas://status`, `nas://config`, `nas://openapi.yaml`).
- Local MCP audit and token rotation policy.

## Files

```text
ui/cmd/nas-mcp/          MCP binary (stdio)
ui/internal/mcpnas/      NAS API client + tools
docs/MCP.md              this document
```

## Build and run

```sh
# From the repository root (binary in work/ui/nas-mcp)
make -C build mcp

NAS_URL=https://192.0.2.10:8181 \
NAS_PASSWORD='admin-password' \
work/ui/nas-mcp --insecure
```

Or directly: `cd ui && go build -o nas-mcp ./cmd/nas-mcp`.

Example MCP client configuration:

```json
{
  "mcpServers": {
    "freebsdlenas": {
      "command": "/usr/local/bin/nas-mcp",
      "args": ["--url", "https://nas:8181", "--insecure"],
      "env": {
        "NAS_PASSWORD": "admin-password"
      }
    }
  }
}
```

For a non-administrator agent, use `--read-only`:

```json
"args": ["--url", "https://nas:8181", "--insecure", "--read-only"]
```

## Tests

- `cd ui && go test ./...`: HTTP client, login/401, redaction, tools.
- `./nas-mcp --selftest`: checks the connection and displays `/status`.
- Destructive test: `nas_storage_preview` then `nas_storage_execute` with
  `confirm=false` must fail before any HTTP call; with `confirm=true` and the
  exact confirmation, the action goes through the NAS audit log.
