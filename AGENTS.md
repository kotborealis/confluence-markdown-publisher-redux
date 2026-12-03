# AGENTS.md

## Project purpose

`obsidian-publish-confluence` is a Go CLI that publishes Obsidian-flavored Markdown to Confluence over Kerberos.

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

- Versioning is derived from Git tags such as `v0.1.0`.
- GitHub Releases provide binaries for Linux, macOS, and Windows, with checksums for downloaded artifacts.

## Confluence behavior

- Authentication is Kerberos-only; supported modes are `auto`, `sspi`, and `ccache`. The CLI flag overrides `OBSIDIAN_PUBLISH_CONFLUENCE_AUTH_MODE`; there is no silent fallback.
- `auto` uses Windows SSPI with current logged-in domain credentials or a MIT FILE cache on Linux/macOS.
- Windows `sspi` uses the Kerberos SSP, not generic Negotiate with NTLM fallback. No `kinit` is needed for current-logon domain SSO, but a live exchange requires a domain-enabled Windows host.
- FILE-cache mode uses `KRB5CCNAME`; on Linux/macOS users obtain tickets externally with `kinit`. `KRB5_CONFIG` selects configuration, otherwise `/etc/krb5.conf` is used. Windows `ccache` requires both `KRB5CCNAME` and `KRB5_CONFIG` explicitly.
- HTTPS and ordinary TLS certificate verification are mandatory. SSPI validates AP_REP mutual authentication; Go `gokrb5` FILE-cache mode does not and relies on TLS endpoint authentication.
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
- `OBSIDIAN_PUBLISH_CONFLUENCE_AUTH_MODE` (`auto`, `sspi`, or `ccache`)

## Things to avoid

- Do not reintroduce title-based page adoption or hardcode company-specific defaults.
- Do not reintroduce attachment-based PlantUML rendering.
- Page association belongs in Markdown frontmatter; preserve it there.
