# AGENTS.md

## Project purpose

`obsidian-publish-confluence` publishes Obsidian-flavored Markdown to Confluence over Kerberos.

Main entrypoints:

- `src/obsidian_publish_confluence/cli.py`
- `src/obsidian_publish_confluence/publish.py`
- `src/obsidian_publish_confluence/convert.py`

## Local development

- Use Python 3.10+.
- Install locally with `pipx install --force .` or `python -m pip install -e .`.
- After every code change, reinstall the local CLI with `pipx install --force .` before finishing so the locally installed `obsidian-publish-confluence` command runs the updated code. Verify the installed command when practical.
- Build with `python -m build`.
- Run tests and report project-level coverage, including CLI subprocesses, with `PYTHONPATH=src coverage run -m unittest discover -s tests`, `coverage combine`, and `coverage report --show-missing`.
- Run lint with `ruff check .`.
- Run format check with `ruff format --check .`.
- Run type checks with `ty check --python .venv` or `ty check --python <your-venv>`.

## Release flow

- Package version is derived from Git tags via `setuptools-scm`.
- Release tags must look like `v0.1.0`, `v0.1.1`, etc.
- GitHub Release `published` triggers `.github/workflows/publish.yml`.
- PyPI publishing uses Trusted Publishing.

## Confluence behavior

- Auth mode is Kerberos-only.
- The Go publisher supports `auto`, `sspi`, and `ccache`. `auto` is the default: Windows uses SSPI with the current logged-in domain credentials; non-Windows uses a MIT FILE credential cache.
- `--auth-mode` and `OBSIDIAN_PUBLISH_CONFLUENCE_AUTH_MODE` select the Go publisher's mode; the CLI flag overrides the environment variable. There is no silent fallback.
- Windows `sspi` uses the Windows Kerberos SSP, not generic Negotiate with NTLM fallback, and requires a domain-enabled Windows host for a live domain exchange. SSPI uses the current logged-in domain credentials; no `kinit` or `klist` is required for domain SSO.
- `ccache` mode uses MIT FILE credential caches. On Windows, `KRB5CCNAME` and `KRB5_CONFIG` must both be explicitly set. On Linux, `KRB5CCNAME` selects the cache, defaulting to `/tmp/krb5cc_<uid>`; users acquire or refresh tickets externally with `kinit`. `KRB5_CONFIG` selects the Kerberos configuration, otherwise `/etc/krb5.conf` is used.
- HTTPS and ordinary TLS certificate verification are mandatory; do not enable insecure TLS. SSPI validates Kerberos AP_REP mutual authentication. The Go `gokrb5` FILE-cache mode does not validate AP_REP and relies on TLS endpoint authentication.
- A live SSPI domain exchange can only be verified on a domain-enabled Windows host; ordinary CI proves builds and unit tests, not the domain exchange.
- The Python package's installation instructions are separate from the Go publisher's runtime/authentication behavior; do not imply that the Python publisher has been migrated.
- Existing pages are updated only when `confluence_url` is in frontmatter or `--page-url` is provided.
- If there is no page ID, the tool creates a new page instead of matching by title.
- Attachments must be uploaded on both create and update.
- API errors should surface Confluence HTTP status and message instead of generic key errors.
- `--dry-run` must not call Confluence or require Kerberos, a credential cache, or network access.

## Obsidian behavior

- Image embeds like `![[image.png]]` and `![[image.png|400]]` are converted to Confluence attachments.
- Numeric Obsidian image suffixes are mapped to Confluence image widths.
- Non-image wiki links stay as text.
- `plantuml` / `puml` fenced blocks are converted directly to the native Confluence `plantuml` macro.
- `table-of-contents` fenced blocks are converted directly to the native Confluence TOC macro.
- Attachment names are automatically namespaced as `opc-<hash>-<basename>` to avoid collisions.

## Environment variables

- `OBSIDIAN_PUBLISH_CONFLUENCE_BASE_URL`
- `OBSIDIAN_PUBLISH_CONFLUENCE_SPACE`
- `OBSIDIAN_PUBLISH_CONFLUENCE_PARENT_ID`
- `OBSIDIAN_PUBLISH_CONFLUENCE_AUTH_MODE` (Go publisher: `auto`, `sspi`, or `ccache`)

## Things to avoid

- Do not reintroduce title-based page adoption.
- Do not hardcode company-specific defaults into the published package.
- Do not reintroduce attachment-based PlantUML rendering.
- Page association is stored in Markdown frontmatter; do not reintroduce title-based page adoption.
