# obsidian-publish-confluence

[![Build](https://github.com/kotborealis/confluence-markdown-publisher-redux/actions/workflows/build.yml/badge.svg)](https://github.com/kotborealis/confluence-markdown-publisher-redux/actions/workflows/build.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-brightgreen.svg)](LICENSE)

A Go CLI for publishing Obsidian-flavored Markdown to Confluence Data Center and Server.
Release binaries are available for Linux, macOS, and Windows.

## Features

- Create pages or update pages associated through `confluence_url` frontmatter or `--page-url`; pages are not adopted by title.
- Convert Markdown and Obsidian Canvas embeds to Confluence content. Canvas boards are rendered as SVG attachments.
- Upload local image and Canvas attachments on both page creation and update; numeric image suffixes set image width.
- Convert checkbox lists to Confluence tasks, code fences to code macros, PlantUML fences to the native `plantuml` macro, and `table-of-contents` fences to the native TOC macro.
- `--dry-run` displays the conversion and intended publish actions without Confluence, Kerberos, or network access.

## Install

Install from PyPI with Python 3.10 or newer:

```bash
python -m pip install obsidian-publish-confluence
```

The package installs a platform-specific wheel containing the Go CLI binary and a minimal Python console launcher. The Python wrapper is packaging glue only; publishing logic remains in Go. Wheels are provided for Linux amd64, macOS 13+ Intel amd64, macOS 13+ Apple Silicon arm64, and Windows amd64. These are `py3-none` wheels with a platform tag, not universal wheels. Other targets and source installs are not promised.

Download the binary for your operating system and architecture from the project's [GitHub Releases](https://github.com/kotborealis/confluence-markdown-publisher-redux/releases). Verify it against the `SHA256SUMS` file published with that release before running it.

To build or install from source (Go 1.20 or newer):

```bash
git clone https://github.com/kotborealis/confluence-markdown-publisher-redux.git
cd confluence-markdown-publisher-redux
go build -o obsidian-publish-confluence ./cmd/obsidian-publish-confluence
# Or install into the Go bin directory:
go install ./cmd/obsidian-publish-confluence
```

Run the test suite with `go test ./...`. CI runs it on Linux, macOS, and Windows; Linux CI also reports aggregate statement coverage and enforces an 80% minimum.

## Configuration and usage

Set the required Confluence details:

```bash
export OBSIDIAN_PUBLISH_CONFLUENCE_BASE_URL="https://confluence.example.com"
export OBSIDIAN_PUBLISH_CONFLUENCE_SPACE="DOCS"
export OBSIDIAN_PUBLISH_CONFLUENCE_PARENT_ID="123456"
# Select auto (default), sspi, ccache, basic, or pat as appropriate:
export OBSIDIAN_PUBLISH_CONFLUENCE_AUTH_MODE="auto"

obsidian-publish-confluence note.md
obsidian-publish-confluence note.md --title "Custom title"
obsidian-publish-confluence note.md --page-url "https://confluence.example.com/spaces/DOCS/pages/123456"
obsidian-publish-confluence note.md --space DEV --parent-id 987654
obsidian-publish-confluence note.md --dry-run
```

The Confluence page URL is stored in note frontmatter as `confluence_url`. An explicit `--page-url` takes precedence and is saved after a successful publish. Watcher notifications are enabled by default; set `notify_watchers: false` in YAML frontmatter to suppress them.

## Authentication and transport security

This CLI supports Confluence Data Center and Server; Confluence Cloud is out of scope. Choose `auto` (default), `sspi`, `ccache`, `basic`, or `pat` using `--auth-mode` or `OBSIDIAN_PUBLISH_CONFLUENCE_AUTH_MODE`; the command-line option takes precedence. There is no silent fallback.

- `auto` is the default: Windows uses SSPI with the current logged-in domain credentials; Linux and macOS use a MIT FILE credential cache.
- `sspi` uses the Windows Kerberos Security Support Provider (SSP), not generic Negotiate and no NTLM fallback. Windows domain SSO uses the current logon credentials, so no `kinit` is needed. A live exchange requires a domain-enabled Windows host.
- `ccache` uses a MIT FILE cache. On Linux and macOS, `KRB5CCNAME` selects the cache (Linux defaults to `/tmp/krb5cc_<uid>`); obtain or refresh tickets externally with `kinit`. Kerberos configuration comes from `KRB5_CONFIG`, otherwise `/etc/krb5.conf`.
- On Windows, `ccache` requires both `KRB5CCNAME` and `KRB5_CONFIG` to be set explicitly.
- `basic` sends `OBSIDIAN_PUBLISH_CONFLUENCE_USERNAME` and `OBSIDIAN_PUBLISH_CONFLUENCE_PASSWORD` using HTTP Basic authentication.
- `pat` sends `OBSIDIAN_PUBLISH_CONFLUENCE_API_TOKEN` as a Data Center personal access token using Bearer authentication (Confluence 7.9+).

Required connection environment variables are `OBSIDIAN_PUBLISH_CONFLUENCE_BASE_URL`, `OBSIDIAN_PUBLISH_CONFLUENCE_SPACE`, and `OBSIDIAN_PUBLISH_CONFLUENCE_PARENT_ID`. HTTPS with normal TLS certificate verification is mandatory for every mode; insecure TLS is not supported. Do not put secrets in CLI arguments. Windows SSPI relies on TLS endpoint authentication; it does not validate Kerberos AP_REP mutual authentication. Go `gokrb5` FILE-cache mode likewise relies on TLS endpoint authentication. CI builds and unit tests do not validate a live SSPI exchange; that requires testing on a domain-enabled Windows host.

## Notes

- Local images are resolved relative to the note and recursively in the vault. Attachment names are namespaced to avoid basename collisions.
- Non-image wiki links remain plain text; PDF embeds are not converted.
- PlantUML requires a compatible Confluence `plantuml` macro.
- If neither `confluence_url` nor `--page-url` identifies a page, a new page is created.

## Releases

Historical releases use `v`-prefixed tags (for example, `v0.1.16`). Shared releases use bare stable SemVer tags (for example, `0.1.17`), as required by the official Obsidian release-tag format; the workflow rejects `v` prefixes and prereleases, and requires the root manifest version to exactly match the tag. CLI binary asset names retain their `v` prefix for compatibility. Publishing a GitHub Release also uploads the supported platform-specific wheels to PyPI using GitHub Actions Trusted Publishing; no PyPI API token is used. The one-time PyPI Trusted Publisher configuration must match this repository, the workflow filename `.github/workflows/publish.yml`, and the `pypi` environment.

GitHub Releases continue to provide downloadable Linux, macOS, and Windows binaries and checksums. Direct binary download with SHA256 verification is an alternative to installing from PyPI.

## Obsidian desktop plugin

The `obsidian-plugin/` directory contains the mechanics for an Obsidian desktop plugin. It installs verified release binaries outside the vault and can publish the active note through the CLI while inheriting the user's environment. It requires Obsidian 1.11.4 or newer for SecretStorage; passwords and tokens are stored there and only secret IDs are saved in plugin data. It supports Linux x64, macOS x64/arm64, and Windows x64 only. The release checksum is published alongside its binary and is not an independent signature; macOS Gatekeeper behavior for the downloaded unsigned binary is not guaranteed. See [`obsidian-plugin/README.md`](obsidian-plugin/README.md) for the plugin interface and security details.
