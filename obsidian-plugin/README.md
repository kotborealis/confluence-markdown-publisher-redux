# Confluence Markdown Publisher Redux

Publish the active Markdown note in Obsidian to a Confluence Data Center or Server space. The plugin downloads and runs the matching publisher command-line tool for your computer.

## Requirements

- Obsidian **desktop**. Mobile devices are not supported.
- Obsidian **1.11.4 or newer**, required for the SecretStorage API.
- A Confluence base URL, destination Space key, and parent page ID. The parent page is where new notes are created.
- Confluence Data Center or Server. Confluence Cloud is out of scope; Cloud API tokens are not supported.
- Choose an authentication mode:
  - **Automatic (`auto`, default)** — selects the available platform-appropriate Kerberos method.
  - **Windows SSO (`sspi`)** — uses your current Windows domain login.
  - **Kerberos ticket cache (`ccache`)** — uses a Kerberos credential cache.
  - **Username and password (`basic`)** — uses HTTP Basic authentication.
  - **Personal access token (`pat`)** — uses a Data Center PAT with Bearer authentication (Confluence 7.9+).

Use HTTPS with normal TLS certificate verification. There is no silent fallback to another authentication mode. The publisher inherits the environment of Obsidian, including relevant authentication variables. For ticket-cache setup, follow your organization’s Kerberos instructions.

Supported desktop systems:

| Operating system | Architecture |
| --- | --- |
| Linux | x64 |
| macOS | x64, arm64 (Apple silicon) |
| Windows | x64 |

Other operating systems and architectures are not supported.

## Install and publish

1. Install and enable **Confluence Markdown Publisher Redux** in Obsidian.
2. Open **Settings → Community plugins → Confluence Markdown Publisher Redux**.
3. Enter your Confluence base URL, Space key, and parent page ID. Select the authentication mode for your setup.
4. Open a Markdown note, then run **Publish to Confluence** from Obsidian’s command palette.

The plugin checks for the latest stable publisher release automatically when Obsidian starts, if **Check for updates automatically** is enabled (the default). When an install or update is available, choose **Install** or **Update** to proceed; dismissing the prompt leaves the installed version unchanged. Use **Check now** in plugin settings to check manually. Update checks and downloads require internet access to GitHub Releases.

## Security and privacy

To install the publisher, the plugin contacts this project’s GitHub Releases, downloads the selected platform binary, and verifies its SHA-256 checksum against `SHA256SUMS` from that same release. This check can detect corruption or a mismatched file; it is **not an independent publisher signature** and cannot protect against a compromised release or GitHub account.

Passwords and personal access tokens use Obsidian SecretStorage; plugin data stores only their SecretStorage IDs, not plaintext credentials. Do not place secrets in plaintext settings or CLI arguments. The executable is stored outside your vault, in the per-user application-data area used by Obsidian. When publishing, the plugin removes inherited Confluence username/password/token variables and passes only the credential for the selected mode to the CLI through its environment. Other environment variables, including Kerberos configuration, are inherited. Do not share logs or diagnostic information that may expose sensitive details.

The macOS binary is unsigned. Gatekeeper behavior can vary, and the plugin cannot guarantee that macOS will allow it to run. The plugin does not remove quarantine attributes or bypass macOS security controls.

## Troubleshooting

- **Publisher missing or publish reports it is not installed:** Open plugin settings and select **Check now**. If prompted, choose **Install**. Confirm that Obsidian can reach GitHub Releases.
- **Your platform is unsupported:** The publisher is available only for Linux x64, macOS x64/arm64, and Windows x64 desktop. Mobile and other architectures are not supported.
- **Authentication fails:** Confirm the selected mode and its required credentials. For Kerberos cache mode, check the Kerberos environment and ticket with your organization’s instructions.
- **macOS blocks the publisher:** macOS Gatekeeper may block the unsigned download. The plugin does not bypass that protection. Follow your organization’s approved process; do not disable security controls unless your administrator directs you to.
