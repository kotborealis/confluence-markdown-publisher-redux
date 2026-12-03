# Go migration status

The repository's current publisher is a Go CLI. The migration includes the CLI,
Markdown/Canvas conversion, Confluence publishing, Kerberos authentication, and
Linux/macOS/Windows release binaries. Python package and PyPI release instructions
are historical and are not the current release target.

## Verification practices

- Run the Go suite with `go test ./...` (or a focused package test while developing).
- Check coverage with `go test -coverprofile=coverage.out ./...` and
  `go tool cover -func=coverage.out`.
- Build with `go build ./cmd/obsidian-publish-confluence` and verify dependencies
  with `go mod verify`.
- CI/unit tests do not prove a live Windows SSPI domain exchange; validate that on
  a domain-enabled Windows host.
