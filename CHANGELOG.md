# Changelog

The current CLI and release artifacts are Go-based. Earlier entries record historical
project changes; Python package publishing is not the current release target.

## 0.1.24 - 2026-12-30

- Fix XHTML serialization of void tags.

## 0.1.14 - 2026-12-02

- Convert `table-of-contents` fenced blocks to the native Confluence TOC macro.

## 0.1.13 - 2026-12-02

- Preserve inline comment anchors when updating existing Confluence pages.
- Keep comments on nearby text when the original anchor text no longer matches.

## 0.1.12 - 2026-11-02

- Add per-note `notify_watchers` frontmatter support to suppress watcher notifications.

## 0.1.11 - 2026-09-22

- Fail safely when a Confluence page lookup or attachment upload returns an unexpected error.
- Escape CDATA terminators in code and PlantUML macros.
- Convert ordered checkbox lists into Confluence tasks.
- Resolve local images recursively and namespace their attachment names.
- Validate Confluence API responses, page IDs, and frontmatter page URLs.
- Render multiline Canvas group and edge labels.
- Historically, CI tested supported Python versions and verified release tags before publishing.
