package tests

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCLIProcessIntegration(t *testing.T) {
	tempDir := t.TempDir()
	binaryName := "obsidian-publish-confluence"
	if runtime.GOOS == "windows" {
		binaryName += ".exe"
	}
	binaryPath := filepath.Join(tempDir, binaryName)

	build := exec.Command("go", "build", "-o", binaryPath, "./cmd/obsidian-publish-confluence")
	build.Dir = filepath.Clean("..")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build CLI: %v\n%s", err, output)
	}

	newNote := func(t *testing.T) (string, []byte) {
		t.Helper()
		note := filepath.Join(t.TempDir(), "note.md")
		content := []byte("# Process integration fixture\n\nOriginal note content.\n")
		if err := os.WriteFile(note, content, 0600); err != nil {
			t.Fatalf("write note fixture: %v", err)
		}
		return note, content
	}

	run := func(t *testing.T, note string, args []string, extraEnv map[string]string) (string, error) {
		t.Helper()
		cmd := exec.Command(binaryPath, append(args, note)...)
		cmd.Env = isolatedEnvironment(t, extraEnv)
		var output bytes.Buffer
		cmd.Stdout = &output
		cmd.Stderr = &output
		err := cmd.Run()
		return output.String(), err
	}

	t.Run("dry run ignores unusable Kerberos environment", func(t *testing.T) {
		note, before := newNote(t)
		output, err := run(t, note, []string{"--dry-run", "--base-url", "http://127.0.0.1:1", "--space", "TEST", "--parent-id", "1"}, map[string]string{
			"KRB5CCNAME":                            "UNSUPPORTED:/definitely/not/a/cache",
			"KRB5_CONFIG":                           filepath.Join(t.TempDir(), "missing-krb5.conf"),
			"OBSIDIAN_PUBLISH_CONFLUENCE_AUTH_MODE": "not-a-mode",
		})
		if err != nil {
			t.Fatalf("dry run failed: %v\n%s", err, output)
		}
		if !strings.Contains(output, "Done: dry run") {
			t.Fatalf("output does not report dry-run completion:\n%s", output)
		}
		assertNoteUnchanged(t, note, before)
	})

	t.Run("auth mode validation and explicit override", func(t *testing.T) {
		note, before := newNote(t)
		commonEnv := map[string]string{
			"OBSIDIAN_PUBLISH_CONFLUENCE_BASE_URL":  "https://127.0.0.1:1",
			"OBSIDIAN_PUBLISH_CONFLUENCE_SPACE":     "TEST",
			"OBSIDIAN_PUBLISH_CONFLUENCE_PARENT_ID": "1",
			"OBSIDIAN_PUBLISH_CONFLUENCE_AUTH_MODE": "not-a-mode",
			"KRB5CCNAME":                            "UNSUPPORTED:/synthetic/cache",
			"KRB5_CONFIG":                           filepath.Join(t.TempDir(), "missing-krb5.conf"),
		}
		output, err := run(t, note, nil, commonEnv)
		if err == nil || !strings.Contains(output, "Invalid auth mode") {
			t.Fatalf("invalid auth mode should fail with its diagnostic; err=%v\n%s", err, output)
		}
		assertNoteUnchanged(t, note, before)

		if runtime.GOOS == "windows" {
			t.Skip("Windows auto mode uses SSPI rather than the synthetic FILE-cache backend")
		}
		output, err = run(t, note, []string{"--auth-mode", "auto"}, commonEnv)
		if err == nil {
			t.Fatalf("explicit auto mode unexpectedly succeeded:\n%s", output)
		}
		if strings.Contains(output, "Invalid auth mode") {
			t.Fatalf("explicit --auth-mode auto did not override the invalid environment:\n%s", output)
		}
		if !strings.Contains(output, "unsupported KRB5CCNAME cache scheme") {
			t.Fatalf("expected synthetic cache failure during auth initialization, got:\n%s", output)
		}
		assertNoteUnchanged(t, note, before)
	})

	t.Run("missing FILE cache fails before network or note writes", func(t *testing.T) {
		note, before := newNote(t)
		configPath := filepath.Join(t.TempDir(), "krb5.conf")
		config := []byte("[libdefaults]\n default_realm = EXAMPLE.COM\n")
		if err := os.WriteFile(configPath, config, 0600); err != nil {
			t.Fatalf("write Kerberos config: %v", err)
		}
		missingCache := filepath.Join(t.TempDir(), "missing-cache")
		output, err := run(t, note, []string{"--auth-mode", "ccache"}, map[string]string{
			"OBSIDIAN_PUBLISH_CONFLUENCE_BASE_URL":  "https://127.0.0.1:1",
			"OBSIDIAN_PUBLISH_CONFLUENCE_SPACE":     "TEST",
			"OBSIDIAN_PUBLISH_CONFLUENCE_PARENT_ID": "1",
			"KRB5CCNAME":                            "FILE:" + missingCache,
			"KRB5_CONFIG":                           configPath,
		})
		if err == nil {
			t.Fatalf("missing cache unexpectedly succeeded:\n%s", output)
		}
		if !strings.Contains(output, "load Kerberos credential cache") {
			t.Fatalf("expected cache-loading diagnostic, got:\n%s", output)
		}
		assertNoteUnchanged(t, note, before)
	})
}

func isolatedEnvironment(t *testing.T, overrides map[string]string) []string {
	t.Helper()
	allowed := map[string]bool{
		"PATH": true, "SYSTEMROOT": true, "WINDIR": true,
		"TEMP": true, "TMP": true,
	}
	env := make([]string, 0, len(allowed)+len(overrides))
	for _, entry := range os.Environ() {
		key, _, ok := strings.Cut(entry, "=")
		if ok && allowed[strings.ToUpper(key)] {
			env = append(env, entry)
		}
	}
	for key, value := range overrides {
		env = append(env, key+"="+value)
	}
	return env
}

func assertNoteUnchanged(t *testing.T, path string, before []byte) {
	t.Helper()
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read note after command: %v", err)
	}
	if !bytes.Equal(after, before) {
		t.Fatalf("CLI modified note:\nbefore: %q\nafter:  %q", before, after)
	}
}
