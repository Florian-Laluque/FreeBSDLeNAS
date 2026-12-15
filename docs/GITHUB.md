# GitHub publication

This document covers the public GitHub repository, the release publishing
workflow, and the public-readiness checks.

## Security audit (2026-12-15)

The working tree and the full Git history (134 commits) were audited before
publication:

- no private keys, API tokens, real passwords, SOPS files, or tfvars were
  committed; `.gitignore` excludes secrets, keys, tfvars, OpenTofu state,
  build images, and generated binaries;
- internal hostnames, domains, production topology details, and personal paths
  were removed from the tracked documentation and scripts (generic
  `example.lan` / `192.0.2.x` placeholders are used for examples);
- test fixtures only contain dummy test passwords and generated-at-build TLS
  keys never enter the repository.

Keep it that way: never commit `test/secrets.enc.yaml`, `SOPS_AGE_KEY`,
`GH_RELEASE_TOKEN`, tfvars, or generated images.

## Release workflow: source and releases on GitHub, build on FreeBSD

GitHub Actions has no official FreeBSD runner, so image builds stay on the
self-hosted FreeBSD/Forgejo Actions runner. GitHub hosts the public source
repository and the official release downloads.

```text
Developer push/tag ──► Forgejo repository (build CI)
                         │
                         ├─ make -C build all (FreeBSD runner)
                         ├─ tests + tag == computed version
                         ├─ Forgejo Package (optional)
                         └─ ci/publish-github-release.sh
                                  │ GitHub REST API
                                  ▼
                         GitHub Releases (assets)
```

1. **Public repository**: create `github.com/Florian-Laluque/FreeBSDLeNAS`
   (public) and push the repository and tags. Keep the Forgejo repository as
   the development/build forge, or mirror GitHub → Forgejo (push mirror from
   Forgejo to GitHub is simplest: code and tags are mirrored, while the
   Forgejo tag event triggers the FreeBSD build).
2. **GitHub token**: create a fine-grained personal access token restricted to
   the GitHub repository with **Contents: Read and write**. Store it only as a
   Forgejo Actions secret named `GH_RELEASE_TOKEN` (Forgejo rejects names
   starting with `GITHUB_`, `FORGEJO_`, `GITEA_`, or named `CI`).
3. **Forgejo configuration**: add repository/environment variable
   `GH_RELEASE_REPOSITORY=Florian-Laluque/FreeBSDLeNAS`. For the optional
   Forgejo Package, also add `PKG_FORGEJO_URL=<base URL of the Forgejo
   instance>` and the `PKG_TOKEN` secret.
4. **Release**: bump `VERSION`, commit, create the matching tag
   (`<pkgbase>-<VERSION>`, e.g. `15.2-RELEASE-2`), and push the tag to
   Forgejo. On a tag, CI runs:
   - `make -C build pkgbase-image` (image + update slot + checksums);
   - tag/version verification;
   - `ci/publish-package.sh` (Forgejo Package, if `PKG_TOKEN` is configured);
   - `ci/publish-github-release.sh` (GitHub Release, if
     `GH_RELEASE_REPOSITORY` is configured and the token secret is set).
5. **Assets uploaded to GitHub Releases**:
   - `FreeBSDLeNAS-<version>-amd64-pkgbase.img` (1.5 GB, under GitHub's 2 GiB
     per-file asset limit);
   - `FreeBSDLeNAS-<version>-amd64-pkgbase.img.sha256`;
   - `FreeBSDLeNAS-<version>-amd64-pkgbase-slot.ufs.gz` (~283 MB);
   - `FreeBSDLeNAS-<version>-amd64-pkgbase-slot.ufs.gz.sha256`.
6. **Re-runs**: the script is idempotent; an existing release/tag is reused
   and already-uploaded assets are skipped.

Manual/local invocation (for example from a build host) uses the same script:

```sh
GH_RELEASE_TOKEN=... \
GH_RELEASE_REPOSITORY=Florian-Laluque/FreeBSDLeNAS \
  sh ci/publish-github-release.sh
```

GitHub Packages is not a generic file registry, so the install image and A/B
update are published as **GitHub Release assets**, not as a GitHub Package.
GitHub Actions is not needed for the build or the release publication.

## First publication checklist

1. ~~Choose the license and add a `LICENSE` file.~~ Done: BSD-2-Clause
   ([`LICENSE`](../LICENSE)) and third-party notices
   ([`THIRD-PARTY.md`](../THIRD-PARTY.md)).
2. Create the public GitHub repository.
3. Push `master` and tags (or enable a push mirror from Forgejo). The
   current tree is sanitized, but old commits in the existing history still
   contain pre-sanitization internal hostnames/topology details (no
   credentials or private keys). If those must not be public, rewrite the
   history or start from a fresh initial commit before the first push.
4. Create the fine-grained token and configure `GH_RELEASE_TOKEN` +
   `GH_RELEASE_REPOSITORY` in Forgejo (these prefixes are required because
   Forgejo rejects names starting with `GITHUB_`).
5. Push a test tag or manually run `ci/publish-github-release.sh` against an
   existing version to validate the GitHub Release assets.
6. Enable GitHub secret scanning and private vulnerability reporting.
7. Check that the README GitHub Releases link and documentation links resolve.

## Documentation task (completed)

The newcomer README, anonymized screenshots (`docs/images/`), and English
translation of the project documentation are now in the repository. Keep new
docs and comments in English so the public project stays consistent. The admin
UI is bilingual English/French through gettext `.po` catalogs
(`ui/internal/i18n/locales/{en,fr}.po`).
