package publish

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"obsidian-publish-confluence/internal/convert"
)

func curlTarget(args []string) string {
	for _, arg := range args {
		if strings.HasPrefix(arg, "http") {
			return arg
		}
	}
	return ""
}

func TestDryRunDoesNotInvokeHelpersOrWriteFrontmatter(t *testing.T) {
	dir := t.TempDir()
	note := filepath.Join(dir, "note.md")
	if err := os.WriteFile(note, []byte("# Hello\n"), 0600); err != nil {
		t.Fatal(err)
	}
	p := New(Config{BaseURL: "https://example.test", Space: "SYN", ParentID: "123"})
	var calls []string
	p.Run = func(string, []string, []byte) ([]byte, error) {
		calls = append(calls, "helper")
		return nil, nil
	}
	p.Info = func(string) {}
	got, err := p.Publish(note, "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != 0 {
		t.Fatalf("dry run invoked external helpers: %v", calls)
	}
	if got != "DRY-RUN" {
		t.Fatalf("got %q", got)
	}
	content, err := os.ReadFile(note)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "# Hello\n" {
		t.Fatalf("dry run modified note: %q", content)
	}
}

func TestRunCommandCarriesEnvironmentAndStdin(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "helper")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nprintf '%s:' \"$TEST_VALUE\"\ncat\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEST_VALUE", "present")
	out, err := runCommand(script, nil, []byte("payload"))
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != "present:payload" {
		t.Fatalf("got %q", out)
	}
}

func TestPageIDParsesBothURLForms(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"https://example.test/spaces/SYN/pages/456/title", "456"},
		{"https://example.test/pages/viewpage.action?pageId=789", "789"},
	} {
		got, err := pageID(tc.input)
		if err != nil || got != tc.want {
			t.Fatalf("pageID(%q) = %q, %v", tc.input, got, err)
		}
	}
	if _, err := pageID("https://example.test/no-id"); err == nil {
		t.Fatal("expected invalid page URL error")
	}
}

func TestSendUsesSingleContentPathAndNotifyQuery(t *testing.T) {
	p := New(Config{BaseURL: "https://example.test", Space: "SYN", ParentID: "123"})
	p.Run = func(name string, args []string, input []byte) ([]byte, error) {
		if name != "curl" {
			t.Fatalf("helper = %q, want curl", name)
		}
		var target string
		for _, arg := range args {
			if strings.HasPrefix(arg, "https://") {
				target = arg
			}
		}
		if target != "https://example.test/rest/api/content?notifyWatchers=false" {
			t.Fatalf("request URL = %q", target)
		}
		if len(input) == 0 || !strings.Contains(string(input), `"type":"page"`) {
			t.Fatalf("unexpected request body: %s", input)
		}
		return []byte(`{"id":"456"}`), nil
	}

	if _, err := p.send("POST", notifyQuery("/content", false), map[string]string{"type": "page"}); err != nil {
		t.Fatal(err)
	}
}

func TestParseResponseSurfacesAPI400(t *testing.T) {
	_, err := parseResponse([]byte(`{"statusCode":400,"message":"synthetic rejection","reason":"Bad Request"}`))
	if err == nil || !strings.Contains(err.Error(), "HTTP 400") || !strings.Contains(err.Error(), "synthetic rejection") {
		t.Fatalf("parseResponse error = %v", err)
	}
}

func TestRequestCapturesHTTPStatusWithoutChangingBody(t *testing.T) {
	p := New(Config{BaseURL: "https://example.test"})
	p.Run = func(name string, args []string, input []byte) ([]byte, error) {
		if name != "curl" || len(input) != 0 {
			t.Fatalf("Run(%q, ..., %q)", name, input)
		}
		joined := strings.Join(args, " ")
		for _, want := range []string{"-w \n%{http_code}", "--negotiate", "-u :", "https://example.test/endpoint"} {
			if !strings.Contains(joined, want) {
				t.Errorf("curl args %q missing %q", joined, want)
			}
		}
		return []byte("{\"ok\":true}\n\n201"), nil
	}
	body, status, err := p.request([]string{"https://example.test/endpoint"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "{\"ok\":true}\n" || status != 201 {
		t.Fatalf("request = (%q, %d), want original body and HTTP 201", body, status)
	}
}

func TestParseResponseReportsHTTPStatusForEmptyAndWhitespaceBodies(t *testing.T) {
	for _, tc := range []struct {
		name   string
		body   string
		status int
	}{
		{"empty server error", "", 500},
		{"whitespace server error", " \t\r\n", 502},
		{"empty successful creation", "", 201},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseResponse([]byte(tc.body), tc.status)
			if err == nil || !strings.Contains(err.Error(), "empty response") ||
				!strings.Contains(err.Error(), "HTTP "+strconv.Itoa(tc.status)) {
				t.Fatalf("parseResponse error = %v, want empty-response diagnostic with HTTP %d", err, tc.status)
			}
		})
	}
}

func TestParseResponseIncludesHTTPStatusForNonJSON(t *testing.T) {
	_, err := parseResponse([]byte("gateway unavailable"), 502)
	if err == nil || !strings.Contains(err.Error(), "non-JSON response") || !strings.Contains(err.Error(), "HTTP 502") {
		t.Fatalf("parseResponse error = %v, want non-JSON HTTP 502 diagnostic", err)
	}
}

func TestParseResponseRejectsInvalidStatusAndNonObject(t *testing.T) {
	for _, response := range []string{`[]`, `null`, `{"statusCode":"500"}`} {
		if _, err := parseResponse([]byte(response)); err == nil {
			t.Errorf("parseResponse(%q) unexpectedly succeeded", response)
		}
	}
}

func TestUploadReplacesExistingAttachmentAfter400(t *testing.T) {
	p := New(Config{BaseURL: "https://example.test", Space: "SYN", ParentID: "123"})
	p.Info = func(string) {}
	var calls []string
	p.Run = func(name string, args []string, _ []byte) ([]byte, error) {
		if name == "klist" {
			return nil, nil
		}
		target := curlTarget(args)
		calls = append(calls, target)
		switch {
		case strings.Contains(target, "/child/attachment?filename="):
			return []byte(`{"results":[{"id":"456"}]}`), nil
		case strings.Contains(target, "/child/attachment"):
			if strings.Contains(target, "?filename=") {
				t.Fatalf("unexpected upload query: %s", target)
			}
			uploadCount := 0
			for _, call := range calls {
				if strings.Contains(call, "/child/attachment") && !strings.Contains(call, "?filename=") {
					uploadCount++
				}
			}
			if uploadCount == 1 {
				return []byte("already exists\n400"), nil
			}
			return []byte("\n200"), nil
		case strings.Contains(target, "/content/456"):
			return []byte("\n204"), nil
		default:
			t.Fatalf("unexpected curl target %q", target)
			return nil, nil
		}
	}
	if err := p.upload("123", []convert.Attachment{{Name: "image.png", Data: []byte("data")}}); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 4 {
		t.Fatalf("calls = %v, want initial upload, lookup, delete, retry", calls)
	}
}

func TestUploadPropagatesAttachmentLookupError(t *testing.T) {
	p := New(Config{BaseURL: "https://example.test", Space: "SYN", ParentID: "123"})
	p.Info = func(string) {}
	p.Run = func(_ string, args []string, _ []byte) ([]byte, error) {
		if strings.Contains(args[len(args)-1], "?filename=") {
			return []byte(`{"statusCode":500,"message":"lookup failed"}`), nil
		}
		return []byte("bad request\n400"), nil
	}
	err := p.upload("123", []convert.Attachment{{Name: "image.png", Data: []byte("data")}})
	if err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("upload error = %v, want lookup HTTP 500", err)
	}
}

func TestRequireConfigRejectsInvalidParentID(t *testing.T) {
	p := New(Config{BaseURL: "https://example.test", Space: "SYN", ParentID: "abc"})
	if err := p.requireConfig(); err == nil || !strings.Contains(err.Error(), "Invalid parent ID") {
		t.Fatalf("requireConfig error = %v", err)
	}
}

func TestReadMetaRejectsMalformedAndEmptyPageURL(t *testing.T) {
	for _, front := range []string{"---\nconfluence_url\n---\n", "---\nconfluence_url: ''\n---\n"} {
		path := filepath.Join(t.TempDir(), "note.md")
		if err := os.WriteFile(path, []byte(front), 0600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := readMeta(path); err == nil {
			t.Errorf("readMeta(%q) unexpectedly succeeded", front)
		}
	}
}

func TestPublishStaleMappedPageCreatesReplacementAndSavesMapping(t *testing.T) {
	note := filepath.Join(t.TempDir(), "note.md")
	if err := os.WriteFile(note, []byte("---\nconfluence_url: https://example.test/pages/999\n---\n# Hi\n"), 0600); err != nil {
		t.Fatal(err)
	}
	p := New(Config{BaseURL: "https://example.test", Space: "SYN", ParentID: "123"})
	p.Info = func(string) {}
	p.Run = func(name string, args []string, _ []byte) ([]byte, error) {
		if name == "klist" {
			return nil, nil
		}
		target := curlTarget(args)
		switch {
		case strings.HasSuffix(target, "/content/123"):
			return []byte("\n200"), nil // Parent-page authentication probe.
		case strings.Contains(target, "/content/999?expand=version"):
			return []byte(`{"statusCode":404,"message":"missing"}`), nil
		case strings.HasSuffix(target, "/rest/api/content"):
			return []byte(`{"id":"321"}`), nil
		default:
			t.Fatalf("unexpected curl args: %v", args)
			return nil, nil
		}
	}
	got, err := p.Publish(note, "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(got, "/pages/321") {
		t.Fatalf("published URL = %q", got)
	}
	saved, err := os.ReadFile(note)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(saved), "confluence_url: \"https://example.test/spaces/SYN/pages/321\"") {
		t.Fatalf("replacement mapping not saved: %s", saved)
	}
}

func TestPublishDoesNotCreateOnNon404MappedPageError(t *testing.T) {
	note := filepath.Join(t.TempDir(), "note.md")
	if err := os.WriteFile(note, []byte("---\nconfluence_url: https://example.test/pages/999\n---\n# Hi\n"), 0600); err != nil {
		t.Fatal(err)
	}
	p := New(Config{BaseURL: "https://example.test", Space: "SYN", ParentID: "123"})
	p.Info = func(string) {}
	p.Run = func(name string, args []string, _ []byte) ([]byte, error) {
		if name == "klist" {
			return nil, nil
		}
		target := curlTarget(args)
		if strings.Contains(target, "/content/999?expand=version") {
			return []byte(`{"statusCode":500,"message":"unavailable"}`), nil
		}
		if strings.HasSuffix(target, "/content/123") {
			return []byte("\n200"), nil
		}
		t.Fatalf("unexpected request (would create page): %v", args)
		return nil, nil
	}
	_, err := p.Publish(note, "", "", false)
	if err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("Publish error = %v, want HTTP 500", err)
	}
}

func TestUpdateRequiresStorageBody(t *testing.T) {
	p := New(Config{BaseURL: "https://example.test", Space: "SYN", ParentID: "123"})
	p.Info = func(string) {}
	p.Run = func(name string, args []string, _ []byte) ([]byte, error) {
		if name == "klist" {
			return nil, nil
		}
		target := curlTarget(args)
		if strings.HasSuffix(target, "/content/123") {
			return []byte("\n200"), nil
		}
		switch {
		case strings.Contains(target, "?expand=version"):
			return []byte(`{"title":"Existing","version":{"number":1}}`), nil
		case strings.Contains(target, "?expand=body.storage"):
			return []byte(`{"body":{"storage":{}}}`), nil
		default:
			return nil, errors.New("unexpected request")
		}
	}
	note := filepath.Join(t.TempDir(), "note.md")
	if err := os.WriteFile(note, []byte("---\nconfluence_url: https://example.test/pages/999\n---\n# Hi\n"), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := p.Publish(note, "", "", false)
	if err == nil || !strings.Contains(err.Error(), "storage body") {
		t.Fatalf("Publish error = %v, want storage-body error", err)
	}
}

func TestPreserveCommentsExactSemanticAndMultipleMarkers(t *testing.T) {
	old := `<p><ac:inline-comment-marker ac:ref="one">A &amp; B</ac:inline-comment-marker> and <ac:inline-comment-marker ac:ref="two">tail</ac:inline-comment-marker></p>`
	got := preserveComments(old, `<p>A &amp; B and tail</p>`, func(string) {})
	want := `<p><ac:inline-comment-marker ac:ref="one">A &amp; B</ac:inline-comment-marker> and <ac:inline-comment-marker ac:ref="two">tail</ac:inline-comment-marker></p>`
	if got != want {
		t.Fatalf("preserveComments() = %q, want %q", got, want)
	}
}

func TestPreserveCommentsUsesNearestTextForAmbiguousOrUnmatched(t *testing.T) {
	for _, tc := range []struct{ old, body string }{
		{`<p><ac:inline-comment-marker ac:ref="r">same</ac:inline-comment-marker></p>`, `<p>same</p><p>same</p>`},
		{`<p><ac:inline-comment-marker ac:ref="r">old</ac:inline-comment-marker></p>`, `<p>changed</p>`},
	} {
		var warnings []string
		got := preserveComments(tc.old, tc.body, func(s string) { warnings = append(warnings, s) })
		if !strings.Contains(got, `ac:ref="r"`) || len(warnings) != 2 || !strings.Contains(warnings[0], "reattached to nearby text") {
			t.Fatalf("got %q, warnings %v", got, warnings)
		}
	}
}

func TestPreserveCommentsEmptyFallbackRetainsMarkerTextAndWarns(t *testing.T) {
	var warnings []string
	got := preserveComments(`<p><ac:inline-comment-marker ac:ref="r">gone</ac:inline-comment-marker></p>`, `<p></p>`, func(s string) { warnings = append(warnings, s) })
	want := `<p></p><p><ac:inline-comment-marker ac:ref="r">gone</ac:inline-comment-marker></p>`
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if len(warnings) != 2 || !strings.Contains(warnings[0], "fallback paragraph") {
		t.Fatalf("warnings = %v", warnings)
	}
}
