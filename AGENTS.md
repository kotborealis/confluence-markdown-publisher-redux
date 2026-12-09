# AGENTS.md

## Project purpose

`obsidian-publish-confluence` is a Go CLI that publishes Obsidian-flavored Markdown to Confluence Data Center and Server.

Main entrypoint:

- `cmd/obsidian-publish-confluence/main.go`

Core packages are under `internal/`.

## Local development

- Use Go 1.20 or newer.
- Run all Go tests with `go test ./...`; focused tests can target a package, for example `go test ./internal/convert`.
- For coverage, use `go test -coverprofile=coverage.out ./...` and inspect with `go tool cover -func=coverage.out`.
- Build the CLI with `go build ./cmd/obsidian-publish-confluence`.
- Verify module checksums with `go mod verify`.
- Do not use the historical Python packaging, pipx, Ruff, or ty instructions for current development.

## Release flow

- Historical releases use `v`-prefixed tags (for example, `v0.1.16`); shared releases use bare stable SemVer tags (for example, `0.1.17`), as required by the official Obsidian release-tag format. The release workflow rejects prefixed and prerelease tags and requires the root manifest version to equal the bare tag. Keep CLI binary asset filenames `v`-prefixed for compatibility. Keep the local manifest version at `0.1.18` for this prepared state; do not create a release as part of routine changes.
- GitHub Releases provide binaries for Linux, macOS, and Windows, with checksums for downloaded artifacts.
- Publishing a GitHub Release also publishes supported platform-specific wheels to PyPI through GitHub Actions Trusted Publishing; no API token is used. The one-time PyPI Trusted Publisher configuration must match this repository, `.github/workflows/publish.yml`, and the `pypi` environment.
- PyPI wheels contain the Go CLI binary and a minimal Python console launcher (Python >=3.10); Python is packaging glue only and Go remains the implementation. Wheels use `py3-none` with a platform tag, not a universal tag, and are supported for Linux amd64, macOS 13+ Intel amd64, macOS 13+ Apple Silicon arm64, and Windows amd64. Do not promise other targets or source installs.
- The release workflow builds and smoke-tests each wheel with its bundled CLI binary before publishing. For a local wheel build, set `OPC_BINARY` to an absolute path, `OPC_VERSION` to a PEP 440 version, and `OPC_PLATFORM_TAG` to a supported platform tag; then run `python -m build --wheel --outdir dist/wheels`. This produces wheels only, not an sdist.
- GitHub Releases' direct binaries and published SHA256 checksums remain an alternative installation route.

## Confluence behavior

- Supports Data Center/Server authentication modes `auto` (default), `sspi`, `ccache`, `basic` (username/password over HTTP Basic), and `pat` (Data Center personal access token using Bearer; Confluence 7.9+). Cloud is out of scope; do not imply support for Cloud API tokens. The CLI flag overrides `OBSIDIAN_PUBLISH_CONFLUENCE_AUTH_MODE`; there is no silent fallback.
- `auto` uses Windows SSPI with current logged-in domain credentials or a MIT FILE cache on Linux/macOS.
- Windows `sspi` uses the Kerberos SSP, not generic Negotiate with NTLM fallback. No `kinit` is needed for current-logon domain SSO, but a live exchange requires a domain-enabled Windows host.
- FILE-cache mode uses `KRB5CCNAME`; on Linux/macOS users obtain tickets externally with `kinit`. `KRB5_CONFIG` selects configuration, otherwise `/etc/krb5.conf` is used. Windows `ccache` requires both `KRB5CCNAME` and `KRB5_CONFIG` explicitly.
- HTTPS and ordinary TLS certificate verification are mandatory for every authentication mode. Windows SSPI does not validate AP_REP mutual authentication and relies on TLS endpoint authentication; Go `gokrb5` FILE-cache mode also relies on TLS endpoint authentication.
- Existing pages are updated only when `confluence_url` is in frontmatter or `--page-url` is provided. Without a page ID, create a new page rather than matching by title.
- Upload attachments on both create and update. Surface Confluence HTTP status and message for API errors.
- `--dry-run` must not call Confluence or require Kerberos, a cache, or network access.

## Obsidian behavior

- Image embeds and Canvas embeds are converted to attachments; numeric image suffixes map to Confluence widths.
- Non-image wiki links stay as text.
- `plantuml` / `puml` and `table-of-contents` fenced blocks convert to native Confluence macros.
- Attachment names are namespaced as `opc-<hash>-<basename>` to avoid collisions.

## Environment variables

- `OBSIDIAN_PUBLISH_CONFLUENCE_BASE_URL`
- `OBSIDIAN_PUBLISH_CONFLUENCE_SPACE`
- `OBSIDIAN_PUBLISH_CONFLUENCE_PARENT_ID`
- `OBSIDIAN_PUBLISH_CONFLUENCE_AUTH_MODE` (`auto`, `sspi`, `ccache`, `basic`, or `pat`)
- `OBSIDIAN_PUBLISH_CONFLUENCE_USERNAME`
- `OBSIDIAN_PUBLISH_CONFLUENCE_PASSWORD`
- `OBSIDIAN_PUBLISH_CONFLUENCE_API_TOKEN`

In the Obsidian plugin, credentials are stored with Obsidian SecretStorage; plugin data stores only the secret IDs, not plaintext passwords or tokens. Do not pass secrets as CLI arguments. The plugin requires Obsidian 1.11.4 or newer for SecretStorage.

## Things to avoid

- Do not reintroduce title-based page adoption or hardcode company-specific defaults.
- Do not reintroduce attachment-based PlantUML rendering.
- Page association belongs in Markdown frontmatter; preserve it there.
