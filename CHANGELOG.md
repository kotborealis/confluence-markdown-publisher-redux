# Changelog

## 0.1.12 - 2026-11-02

- Add per-note `notify_watchers` frontmatter support to suppress watcher notifications.

## 0.1.11 - 2026-09-22

- Fail safely when a Confluence page lookup or attachment upload returns an unexpected error.
- Escape CDATA terminators in code and PlantUML macros.
- Convert ordered checkbox lists into Confluence tasks.
- Resolve local images recursively and namespace their attachment names.
- Validate Confluence API responses, page IDs, and frontmatter page URLs.
- Render multiline Canvas group and edge labels.
- Test supported Python versions in CI and verify release tags before publishing.
