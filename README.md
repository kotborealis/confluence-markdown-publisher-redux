# Confluence Markdown Publisher Redux

Publish the active Markdown note in Obsidian to a Confluence space using your organization’s Kerberos authentication. The Obsidian desktop plugin downloads and runs the matching publisher command-line tool for your computer.

This repository is a monorepo: it contains the Obsidian plugin and the Go-based publisher CLI. See [README-CLI.md](README-CLI.md) for standalone CLI installation, configuration, and usage.

## Features

- Publish the active note to Confluence, creating a page or updating one associated through `confluence_url` frontmatter.
- Convert Obsidian-flavored Markdown, local images, and Canvas embeds; upload attachments when creating or updating pages.
- Convert checkbox lists, code fences, PlantUML, and table-of-contents fences to Confluence content and macros.
- Keep the publisher executable outside your vault.

## Requirements

- Obsidian **desktop** (mobile is not supported).
- A Confluence base URL, destination Space key, and parent page ID. New pages are created beneath the configured parent.
- Kerberos access to Confluence. Authentication is Kerberos-only; there is no silent fallback.

Supported desktop systems:

| Operating system | Architecture |
| --- | --- |
| Linux | x64 |
| macOS | x64, arm64 (Apple silicon) |
| Windows | x64 |

Other operating systems and architectures are not supported.

## Install and publish

After approval for the Community plugins directory, install and enable **Confluence Markdown Publisher Redux** from Obsidian's **Community plugins** browser.

For local testing, run `npm ci` from the repository root, then run `npm run build`. Copy the complete generated plugin package into your vault's `.obsidian/plugins/confluence-markdown-publisher-redux/` folder:

```sh
mkdir -p "/path/to/vault/.obsidian/plugins/confluence-markdown-publisher-redux"
cp dist/plugin/* "/path/to/vault/.obsidian/plugins/confluence-markdown-publisher-redux/"
```

Then enable it under **Settings → Community plugins**. Restart Obsidian if needed.

1. Open **Settings → Community plugins → Confluence Markdown Publisher Redux**.
2. Set the Confluence connection details and authentication mode.
3. Open a Markdown note and run **Publish to Confluence** from the command palette.

## Settings

- **Authentication mode**: `auto`, `sspi`, or `ccache`.
  - `auto` selects the platform-appropriate Kerberos method.
  - `sspi` uses the current Windows domain login; it requires a domain-enabled Windows host for a live exchange.
  - `ccache` uses a Kerberos credential cache. On Linux and macOS, obtain tickets externally (commonly with `kinit`); Windows cache mode requires `KRB5CCNAME` and `KRB5_CONFIG`.
- **Base URL**: your Confluence HTTPS base URL.
- **Space key**: the destination Confluence space.
- **Parent page ID**: where newly created pages are placed.
- **Check for updates automatically**: enabled by default; checks for the latest stable publisher release when Obsidian starts. You can also use **Check now**.

The publisher inherits Obsidian's environment, including Kerberos-related variables. For ticket-cache setup, follow your organization's Kerberos instructions.

## Updates, privacy, and security

When checking or installing the publisher, the plugin contacts this project's GitHub Releases to check release information and, when needed, download the selected platform binary. It verifies the downloaded file's SHA-256 checksum against `SHA256SUMS` from that same release. This can detect corruption or a mismatched file, but is **not an independent publisher signature** and cannot protect against a compromised release or GitHub account.

An available install or update is not applied silently: you must explicitly choose **Install** or **Update**. Dismissing the prompt leaves the installed version unchanged. Checks and downloads require internet access to GitHub Releases.

When you publish, the plugin passes the active note's local file path to the CLI and makes Confluence API calls to publish its content and attachments. The CLI runs with your configured Confluence settings and inherited environment, which can include Kerberos configuration and credentials. The executable is stored in Obsidian's per-user application data area, outside your vault. Avoid sharing logs or diagnostic information that may expose sensitive details.

Publishing requires HTTPS with normal TLS certificate verification. The macOS publisher binary is unsigned; Gatekeeper may block it, and the plugin does not remove quarantine attributes or bypass macOS security controls.

## Troubleshooting

- **Publisher missing or publishing says it is not installed:** Open plugin settings and select **Check now**. If prompted, choose **Install**. Confirm that Obsidian can reach GitHub Releases.
- **Platform unsupported:** Only Linux x64, macOS x64/arm64, and Windows x64 desktop are supported.
- **Kerberos authentication fails:** Check the selected mode and that Obsidian can access the required Windows login or Kerberos ticket cache. For cache mode, check the Kerberos environment and ticket with your organization's instructions.
- **macOS blocks the publisher:** Gatekeeper may block the unsigned download. The plugin does not bypass that protection; follow your organization's approved process.
- **Confluence rejects publishing:** Verify the base URL, Space key, parent ID, and Kerberos access.

For standalone CLI details, see [README-CLI.md](README-CLI.md).
