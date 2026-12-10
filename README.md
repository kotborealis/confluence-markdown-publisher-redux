# Confluence Markdown Publisher Redux

<img src="assets/logo.png" alt="Confluence Markdown Publisher Redux" width="180">

Publish the active Markdown note in Obsidian to a Confluence Data Center or Server space. The Obsidian desktop plugin downloads and runs the matching publisher for your computer.

## Features

- Publish the active note to Confluence, creating a page or updating one associated through `confluence_url` frontmatter.
- Authenticate with Kerberos (automatic, Windows domain login, or credential cache), username and password, or a Confluence Data Center personal access token.
- Convert Obsidian-flavored Markdown, local images, and Canvas embeds; upload attachments when creating or updating pages.
- Convert checkbox lists, code fences, PlantUML, and table-of-contents fences to Confluence content and macros.
- Preserve existing inline comments when updating an associated page.

## How content appears in Confluence

- Local image embeds are uploaded and shown on the page.
- Canvas embeds appear as an image linked to the original Canvas.
- Put PlantUML diagrams in a `plantuml` or `puml` fenced block.
- Add a table of contents with a `table-of-contents` fenced block.
- Markdown checkboxes (`[ ]` and `[x]`) become incomplete and complete tasks.

When updating an associated page, existing inline comments are preserved. Comments are not copied when creating a new page.

### Before and after

| Obsidian source | Published in Confluence |
| --- | --- |
| <img src="assets/source.jpg" alt="Source image in an Obsidian note" width="320"> | <img src="assets/published-result.jpg" alt="Image published on a Confluence page" width="320"> |

## Requirements

- Obsidian **desktop** (mobile is not supported).
- A Confluence base URL, destination Space key, and parent page ID. New pages are created beneath the configured parent.
- A Confluence Data Center or Server instance and one of the supported authentication methods below. Confluence Cloud is out of scope.
- Obsidian 1.11.4 or newer (required for SecretStorage).

Supported desktop systems:

| Operating system | Architecture |
| --- | --- |
| Linux | x64 |
| macOS | x64, arm64 (Apple silicon) |
| Windows | x64 |

Other operating systems and architectures are not supported.

## Settings

![Obsidian plugin settings](assets/settings.jpg)

- **Authentication mode**: `auto`, `sspi`, `ccache`, `basic`, or `pat`.
  - `auto` (default) selects the platform-appropriate Kerberos method.
  - `sspi` uses the current Windows domain login; it requires a domain-enabled Windows host for a live exchange.
  - `ccache` uses a Kerberos credential cache. On Linux and macOS, obtain tickets externally (commonly with `kinit`); Windows cache mode requires `KRB5CCNAME` and `KRB5_CONFIG`.
- `basic` uses a username and password with HTTP Basic authentication.
- `pat` uses a Confluence Data Center personal access token with Bearer authentication (Confluence 7.9+).
- **Base URL**: your Confluence HTTPS base URL.
- **Space key**: the destination Confluence space.
- **Parent page ID**: where newly created pages are placed.
- **Offer publisher install at startup**: enabled by default; when the publisher matching this plugin version is missing, Obsidian offers to install it. You can also use **Install matching version** in settings.

The publisher inherits Obsidian's environment, including authentication-related variables. HTTPS with normal TLS certificate verification is required; insecure TLS is not supported. Authentication does not silently fall back to another mode. In the plugin, passwords and tokens are saved through Obsidian SecretStorage; only their secret IDs are stored in plugin settings data. Do not store credentials as plaintext settings.

## Note frontmatter

You can set publishing metadata in a note's YAML frontmatter:

```yaml
---
confluence_url: "https://confluence.example.com/pages/viewpage.action?pageId=12345"
space: TEAM
parent-id: "67890"
notify_watchers: false
---
```

- **`confluence_url`** associates the note with an existing Confluence page. Publishing updates that page instead of creating a new one. Without an associated page URL, publishing creates a new page.
- **`space`** and **`parent-id`** choose the destination for a new page. When set in the note, each value overrides the corresponding space key or parent page ID configured in the plugin or CLI. If omitted, the configured value is used. These fields do not change the destination of an existing page associated through `confluence_url`.
- **`notify_watchers`** controls watcher notifications. Set it to the YAML boolean `false` for quiet publication; it defaults to `true` when omitted.

## Publisher installation, privacy, and security

When installing the publisher, the plugin downloads the platform binary for the exact version of the installed plugin from this project's GitHub Releases. Its SHA-256 is embedded in the plugin bundle and checked before installation and execution; the plugin does not look up a latest release or download a checksum manifest. This detects a mismatched or modified binary, but is **not an independent publisher signature** and relies on the integrity of the plugin bundle distribution.

Installation is never silent: you must explicitly approve downloading the matching publisher binary. Dismissing the prompt leaves installed files untouched. Downloads require internet access to GitHub Releases.

When you publish, the plugin's publisher component receives the active note's local file path and makes Confluence API calls to publish its content and attachments. The plugin removes inherited Confluence username, password, and token variables, then passes only the credential for the selected mode to the publisher through its environment; other environment variables, including Kerberos configuration, are inherited. The publisher is stored in Obsidian's per-user application data area, outside your vault. Avoid sharing logs or diagnostic information that may expose sensitive details.

Publishing requires HTTPS with normal TLS certificate verification. The macOS publisher binary is unsigned; Gatekeeper may block it, and the plugin does not remove quarantine attributes or bypass macOS security controls.

## Troubleshooting

- **Publisher missing or publishing says it is not installed:** Open plugin settings and select **Install matching version**. Confirm that Obsidian can reach GitHub Releases.
- **Platform unsupported:** Only Linux x64, macOS x64/arm64, and Windows x64 desktop are supported.
- **Authentication fails:** Check the selected mode and its required credentials. For Kerberos cache mode, check the Kerberos environment and ticket with your organization's instructions.
- **macOS blocks the publisher:** Gatekeeper may block the unsigned download. The plugin does not bypass that protection; follow your organization's approved process.
- **Confluence rejects publishing:** Verify the HTTPS base URL, Space key, parent ID, and credentials for the selected mode.

## Install & publish

After approval for the Community plugins directory, install and enable **Confluence Markdown Publisher Redux** from Obsidian's **Community plugins** browser.

For local testing, run `npm ci` from the repository root, then run `npm run build`. The build embeds the four publisher SHA-256 values from `obsidian-plugin/binary-hashes.json` when that committed map exists. `OPC_BINARY_HASHES_FILE` can explicitly select a validated map; without a committed map, local candidate builds embed no hashes and cannot install publisher binaries. Copy the complete generated plugin package into your vault's `.obsidian/plugins/confluence-markdown-publisher-redux/` folder:

```sh
mkdir -p "/path/to/vault/.obsidian/plugins/confluence-markdown-publisher-redux"
cp dist/plugin/* "/path/to/vault/.obsidian/plugins/confluence-markdown-publisher-redux/"
```

Then enable it under **Settings → Community plugins**. Restart Obsidian if needed.

1. Open **Settings → Community plugins → Confluence Markdown Publisher Redux**.
2. Set the Confluence connection details and authentication mode.
3. Open a Markdown note and run **Publish to Confluence** from the command palette.
