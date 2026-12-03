# obsidian-publish-confluence

[![PyPI](https://img.shields.io/pypi/v/obsidian-publish-confluence)](https://pypi.org/project/obsidian-publish-confluence/)
[![Python](https://img.shields.io/badge/python-%3E%3D3.10-blue.svg)](https://pypi.org/project/obsidian-publish-confluence/)
[![Build](https://github.com/kotborealis/obsidian-publish-confluence/actions/workflows/build.yml/badge.svg)](https://github.com/kotborealis/obsidian-publish-confluence/actions/workflows/build.yml)
[![License: WTFPL](https://img.shields.io/badge/license-WTFPL-brightgreen.svg)](LICENSE)

Publish Obsidian-flavored Markdown to Confluence over Kerberos.

Versioning is derived from Git tags for releases.

## Features

- Create or update Confluence pages from Markdown.
- Store the Confluence page URL in note frontmatter.
- Upload attachments on both page create and update.
- Convert Obsidian image embeds like `![[image.png]]` and `![[image.png|400]]`.
- Convert Obsidian Canvas embeds like `![[board.canvas]]` to SVG attachments while preserving node coordinates and multiline labels.
- Convert Markdown checkbox lists into Confluence tasks, including nested unordered and ordered lists.
- Convert fenced code blocks to Confluence code macros.
- Convert PlantUML blocks to the native Confluence `plantuml` macro.
- Convert `table-of-contents` fenced blocks to the native Confluence TOC macro.
- Support `--dry-run` to inspect conversion and publish actions without changing Confluence.

## Requirements

- A Confluence instance that accepts Kerberos authentication.
- On Windows, SSPI domain authentication requires a domain-enabled Windows host.

The authentication modes below describe the Go publisher. The Python package and its installation instructions remain separate; these Go runtime details do not imply that the Python publisher has been migrated.

## Installation

```bash
# Install the Python package
pip install obsidian-publish-confluence
```

For local development:

```bash
python -m pip install -e .
```

## Configuration

Set these environment variables:

- `OBSIDIAN_PUBLISH_CONFLUENCE_BASE_URL`
- `OBSIDIAN_PUBLISH_CONFLUENCE_SPACE`
- `OBSIDIAN_PUBLISH_CONFLUENCE_PARENT_ID`

## Usage

```bash
export OBSIDIAN_PUBLISH_CONFLUENCE_BASE_URL="https://confluence.example.com"
export OBSIDIAN_PUBLISH_CONFLUENCE_SPACE="DOCS"
export OBSIDIAN_PUBLISH_CONFLUENCE_PARENT_ID="123456"

obsidian-publish-confluence note.md
obsidian-publish-confluence note.md --title "Custom title"
obsidian-publish-confluence note.md --page-url "https://confluence.example.com/spaces/DOCS/pages/123456"
obsidian-publish-confluence note.md --space DEV --parent-id 987654
obsidian-publish-confluence note.md --dry-run
```

`--dry-run` converts the note, prints the intended action and attachment list, and requires no Kerberos ticket, cache, or network access.

The Confluence page URL is stored in the note frontmatter as `confluence_url`. An explicit `--page-url` takes precedence and is saved to the note after a successful publish.

Watcher notifications are enabled by default. To suppress them for a specific note, set `notify_watchers: false` in its YAML frontmatter:

```yaml
---
notify_watchers: false
---
```

## Kerberos

The Go publisher supports `auto`, `sspi`, and `ccache` authentication modes. Select a mode with `--auth-mode` or `OBSIDIAN_PUBLISH_CONFLUENCE_AUTH_MODE`; the command-line flag overrides the environment variable. There is no silent fallback if the selected mode cannot authenticate.

- `auto` is the default. On Windows it uses SSPI with the current logged-in domain credentials. On non-Windows systems it uses a MIT FILE credential cache.
- `sspi` explicitly uses the Windows Kerberos Security Support Provider (SSP), not generic Negotiate with NTLM fallback. No `kinit` or `klist` is needed for Windows domain SSO.
- `ccache` uses a MIT FILE credential cache. On Windows this mode requires both `KRB5CCNAME` and `KRB5_CONFIG` to be set explicitly. On Linux, FILE-cache authentication (including `auto`) uses `KRB5CCNAME` for the cache path (default `/tmp/krb5cc_<uid>` if unset); acquire or refresh the ticket externally with `kinit`.

Kerberos configuration for FILE-cache mode is read from `KRB5_CONFIG` when set, otherwise `/etc/krb5.conf` (except that Windows `ccache` mode requires it explicitly). Publishing requires HTTPS and normal TLS certificate verification; insecure TLS is not enabled. Windows SSPI validates Kerberos AP_REP mutual authentication. The Go `gokrb5` FILE-cache mode does not validate AP_REP and relies on TLS endpoint authentication.

An actual SSPI domain exchange can only be verified on a domain-enabled Windows host. Ordinary CI runs can verify builds and unit tests, but do not prove a live SSPI domain exchange.

## PlantUML

PlantUML fenced blocks are converted to the native Confluence `plantuml` macro.

This requires a Confluence instance with a compatible `plantuml` macro installed.

## Table of contents

A `table-of-contents` fenced block is converted to the native Confluence TOC macro:

````markdown
```table-of-contents
```
````

## Release versioning

The package version comes from the Git tag used for the release.
For PyPI releases, create a tag like `v0.1.0` before publishing a GitHub Release. The release workflow verifies that the tag and built package version match.

## Limitations

- Image and Canvas Obsidian embeds are converted to Confluence attachments; local images are resolved relative to the note and recursively in the vault.
- Canvas embeds are rendered as SVG with text, file, link, group, and edge data; embedded files and multiline labels are shown as labels.
- Checkbox task status is stored in Confluence task macros; nested tasks become nested task lists.
- Attachment names are namespaced automatically to avoid collisions between files with the same basename.
- Numeric Obsidian image suffixes like `![[image.png|640]]` become Confluence image widths.
- Non-image wiki links stay plain text.
- PDF embeds are not converted.
- Auth mode is Kerberos-only.
- If a note has no `confluence_url` and `--page-url` is not provided, a new Confluence page is created.
- PlantUML publishing depends on the Confluence-side `plantuml` macro being available.

## Publishing

This repository includes GitHub Actions for:

- building distributions on push and pull request
- publishing to PyPI on GitHub Release `published`

PyPI publishing is configured for Trusted Publishing.
