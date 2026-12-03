package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRunAcceptsDryRunAfterFile(t *testing.T) {
	dir := t.TempDir()
	note := filepath.Join(dir, "note.md")
	if err := os.WriteFile(note, []byte("# Hello\n"), 0600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("OBSIDIAN_PUBLISH_CONFLUENCE_BASE_URL", "https://example.test")
	t.Setenv("OBSIDIAN_PUBLISH_CONFLUENCE_SPACE", "SYN")
	t.Setenv("OBSIDIAN_PUBLISH_CONFLUENCE_PARENT_ID", "123")
	t.Setenv("PATH", dir)

	if got := run([]string{note, "--dry-run"}); got != 0 {
		t.Fatalf("run(file, --dry-run) exit code = %d, want 0", got)
	}
}
