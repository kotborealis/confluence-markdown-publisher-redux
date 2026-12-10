package publish

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"obsidian-publish-confluence/internal/convert"
)

type doerFunc func(*http.Request) (*http.Response, error)

func (f doerFunc) Do(r *http.Request) (*http.Response, error) { return f(r) }

func response(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}
}

func TestDryRunDoesNotInvokeHelpersOrWriteFrontmatter(t *testing.T) {
	dir := t.TempDir()
	note := filepath.Join(dir, "note.md")
	if err := os.WriteFile(note, []byte("# Hello\n"), 0600); err != nil {
		t.Fatal(err)
	}
	p := New(Config{BaseURL: "https://example.test", Space: "SYN", ParentID: "123"})
	p.Info = func(string) {}
	p.Client = doerFunc(func(*http.Request) (*http.Response, error) { t.Fatal("dry run made HTTP call"); return nil, nil })
	got, err := p.Publish(note, "", "", true)
	if err != nil {
		t.Fatal(err)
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

func TestPublishUsesFrontmatterDestinationOverrides(t *testing.T) {
	note := filepath.Join(t.TempDir(), "note.md")
	if err := os.WriteFile(note, []byte("---\nspace: 'NOTE'\nparent-id: \"456\"\nnotify_watchers: false\n---\n# Hello\n"), 0600); err != nil {
		t.Fatal(err)
	}
	p := New(Config{BaseURL: "https://example.test", Space: "DEFAULT", ParentID: "123", AuthMode: "basic", Username: "u", Password: "p"})
	p.Info = func(string) {}
	p.Client = doerFunc(func(req *http.Request) (*http.Response, error) {
		switch {
		case req.Method == http.MethodGet && req.URL.Path == "/rest/api/content/456":
			return response(200, `{}`), nil
		case req.Method == http.MethodPost && req.URL.Path == "/rest/api/content":
			if req.URL.Query().Get("notifyWatchers") != "false" {
				t.Fatalf("create query = %s; expected quiet publish", req.URL.RawQuery)
			}
			var body map[string]any
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if body["space"].(map[string]any)["key"] != "NOTE" {
				t.Fatalf("create space = %#v", body["space"])
			}
			if body["ancestors"].([]any)[0].(map[string]any)["id"] != float64(456) {
				t.Fatalf("create ancestors = %#v", body["ancestors"])
			}
			return response(200, `{"id":"789"}`), nil
		default:
			t.Fatalf("unexpected request %s %s", req.Method, req.URL)
			return nil, nil
		}
	})
	got, err := p.Publish(note, "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if want := "https://example.test/spaces/NOTE/pages/789"; got != want {
		t.Fatalf("Publish URL = %q, want %q", got, want)
	}
}

func TestPublishNoteDestinationCanSubstituteBlankDefaults(t *testing.T) {
	note := filepath.Join(t.TempDir(), "note.md")
	if err := os.WriteFile(note, []byte("---\nspace: NOTE\nparent-id: 456\n---\n# Hello\n"), 0600); err != nil {
		t.Fatal(err)
	}
	p := New(Config{BaseURL: "https://example.test", AuthMode: "basic", Username: "u", Password: "p"})
	p.Info = func(string) {}
	p.Client = doerFunc(func(req *http.Request) (*http.Response, error) {
		if req.Method == http.MethodGet && req.URL.Path == "/rest/api/content/456" {
			return response(200, `{}`), nil
		}
		if req.Method == http.MethodPost && req.URL.Path == "/rest/api/content" {
			return response(200, `{"id":"789"}`), nil
		}
		t.Fatalf("unexpected request %s %s", req.Method, req.URL)
		return nil, nil
	})
	got, err := p.Publish(note, "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if want := "https://example.test/spaces/NOTE/pages/789"; got != want {
		t.Fatalf("Publish URL = %q, want %q", got, want)
	}
}

func TestPublishFallsBackToConfiguredDestination(t *testing.T) {
	note := filepath.Join(t.TempDir(), "note.md")
	if err := os.WriteFile(note, []byte("# Hello\n"), 0600); err != nil {
		t.Fatal(err)
	}
	p := New(Config{BaseURL: "https://example.test", Space: "DEFAULT", ParentID: "123"})
	p.Info = func(string) {}
	p.Client = doerFunc(func(req *http.Request) (*http.Response, error) {
		if req.Method == http.MethodGet && req.URL.Path == "/rest/api/content/123" {
			return response(200, `{}`), nil
		}
		if req.Method == http.MethodPost && req.URL.Path == "/rest/api/content" {
			if req.URL.RawQuery != "" {
				t.Fatalf("default notify query = %s; expected no query", req.URL.RawQuery)
			}
			var body map[string]any
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if body["space"].(map[string]any)["key"] != "DEFAULT" {
				t.Fatalf("create space = %#v", body["space"])
			}
			if body["ancestors"].([]any)[0].(map[string]any)["id"] != float64(123) {
				t.Fatalf("create ancestors = %#v", body["ancestors"])
			}
			return response(200, `{"id":"789"}`), nil
		}
		t.Fatalf("unexpected request %s %s", req.Method, req.URL)
		return nil, nil
	})
	got, err := p.Publish(note, "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if want := "https://example.test/spaces/DEFAULT/pages/789"; got != want {
		t.Fatalf("Publish URL = %q, want %q", got, want)
	}
}

func TestConfigFromEnvAuthModeDefaultsAndReadsEnvironment(t *testing.T) {
	t.Setenv(envPrefix+"_AUTH_MODE", "")
	if got := ConfigFromEnv().AuthMode; got != "auto" {
		t.Fatalf("default auth mode = %q, want auto", got)
	}
	t.Setenv(envPrefix+"_AUTH_MODE", "ccache")
	if got := ConfigFromEnv().AuthMode; got != "ccache" {
		t.Fatalf("environment auth mode = %q, want ccache", got)
	}
}

func TestPublishRejectsInvalidAuthModeBeforeInitializingAuth(t *testing.T) {
	note := filepath.Join(t.TempDir(), "note.md")
	if err := os.WriteFile(note, []byte("# Hello\n"), 0600); err != nil {
		t.Fatal(err)
	}
	p := New(Config{BaseURL: "https://example.test", Space: "SYN", ParentID: "123", AuthMode: "invalid"})
	p.Info = func(string) {}
	if _, err := p.Publish(note, "", "", false); err == nil || !strings.Contains(err.Error(), "Invalid auth mode") {
		t.Fatalf("Publish error = %v, want invalid-auth-mode error", err)
	}
}

func TestDryRunDoesNotValidateOrInitializeAuthMode(t *testing.T) {
	note := filepath.Join(t.TempDir(), "note.md")
	if err := os.WriteFile(note, []byte("# Hello\n"), 0600); err != nil {
		t.Fatal(err)
	}
	p := New(Config{BaseURL: "https://example.test", Space: "SYN", ParentID: "123", AuthMode: "invalid"})
	p.Info = func(string) {}
	if _, err := p.Publish(note, "", "", true); err != nil {
		t.Fatalf("dry run with invalid auth mode = %v, want nil", err)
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
	p.Client = doerFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() != "https://example.test/rest/api/content?notifyWatchers=false" || req.Method != http.MethodPost {
			t.Fatalf("request = %s %s", req.Method, req.URL)
		}
		body, _ := io.ReadAll(req.Body)
		if !strings.Contains(string(body), `"type":"page"`) {
			t.Fatalf("unexpected request body: %s", body)
		}
		return response(200, `{"id":"456"}`), nil
	})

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
	p.Client = doerFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() != "https://example.test/endpoint" {
			t.Fatalf("URL = %s", req.URL)
		}
		return response(201, "{\"ok\":true}\n"), nil
	})
	body, status, err := p.request(http.MethodGet, "https://example.test/endpoint", nil, "", nil)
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
	p.Client = doerFunc(func(req *http.Request) (*http.Response, error) {
		target := req.URL.RequestURI()
		calls = append(calls, req.Method+" "+target)
		switch {
		case req.Method == http.MethodGet && strings.Contains(target, "?filename="):
			return response(200, `{"results":[{"id":"456"}]}`), nil
		case req.Method == http.MethodPost && strings.Contains(target, "/child/attachment"):
			if req.Header.Get("X-Atlassian-Token") != "no-check" {
				t.Fatal("missing X-Atlassian-Token")
			}
			mediaType, params, _ := mime.ParseMediaType(req.Header.Get("Content-Type"))
			if mediaType != "multipart/form-data" {
				t.Fatalf("Content-Type = %q", mediaType)
			}
			reader := multipart.NewReader(req.Body, params["boundary"])
			part, err := reader.NextPart()
			if err != nil {
				t.Fatal(err)
			}
			if part.FormName() != "file" || part.FileName() != "image.png" {
				t.Fatalf("multipart field/file = %q/%q", part.FormName(), part.FileName())
			}
			data, _ := io.ReadAll(part)
			if string(data) != "data" {
				t.Fatalf("attachment data = %q", data)
			}
			uploadCount := 0
			for _, call := range calls {
				if strings.HasPrefix(call, "POST ") {
					uploadCount++
				}
			}
			if uploadCount == 1 {
				return response(400, "already exists"), nil
			}
			return response(200, ""), nil
		case req.Method == http.MethodDelete && strings.HasSuffix(target, "/content/456"):
			return response(204, ""), nil
		default:
			t.Fatalf("unexpected request %s %s", req.Method, target)
			return nil, errors.New("unexpected request")
		}
	})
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
	p.Client = doerFunc(func(req *http.Request) (*http.Response, error) {
		if strings.Contains(req.URL.String(), "?filename=") {
			return response(500, `{"statusCode":500,"message":"lookup failed"}`), nil
		}
		return response(400, "bad request"), nil
	})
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
	p.Client = doerFunc(func(req *http.Request) (*http.Response, error) {
		target := req.URL.String()
		switch {
		case strings.HasSuffix(target, "/content/123"):
			return response(200, ""), nil // Parent-page authentication probe.
		case strings.Contains(target, "/content/999?expand=version"):
			return response(404, `{"statusCode":404,"message":"missing"}`), nil
		case strings.HasSuffix(target, "/rest/api/content"):
			return response(200, `{"id":"321"}`), nil
		default:
			t.Fatalf("unexpected request: %s", target)
			return nil, errors.New("unexpected request")
		}
	})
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

func TestPublishCreatesPageWithDoerAndSavesMapping(t *testing.T) {
	note := filepath.Join(t.TempDir(), "note.md")
	if err := os.WriteFile(note, []byte("---\nnotify_watchers: false\n---\n# Hello\n"), 0600); err != nil {
		t.Fatal(err)
	}
	p := New(Config{BaseURL: "https://example.test", Space: "SYN", ParentID: "123"})
	p.Info = func(string) {}
	p.Client = doerFunc(func(req *http.Request) (*http.Response, error) {
		switch {
		case req.Method == http.MethodGet && req.URL.RequestURI() == "/rest/api/content/123":
			return response(http.StatusOK, ""), nil
		case req.Method == http.MethodPost && req.URL.RequestURI() == "/rest/api/content?notifyWatchers=false":
			var payload map[string]any
			if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
				t.Fatal(err)
			}
			if payload["type"] != "page" || payload["title"] != "note" {
				t.Fatalf("create payload = %#v", payload)
			}
			if got := obj(payload["space"])["key"]; got != "SYN" {
				t.Errorf("space key = %#v, want SYN", got)
			}
			ancestors, ok := payload["ancestors"].([]any)
			if !ok || len(ancestors) != 1 || obj(ancestors[0])["id"] != float64(123) {
				t.Errorf("ancestors = %#v, want parent ID 123", payload["ancestors"])
			}
			storage := obj(obj(payload["body"])["storage"])
			if storage["representation"] != "storage" || !strings.Contains(storage["value"].(string), "Hello") {
				t.Errorf("create storage body = %#v", storage)
			}
			return response(http.StatusOK, `{"id":"456"}`), nil
		default:
			t.Fatalf("unexpected request: %s %s", req.Method, req.URL.RequestURI())
			return nil, errors.New("unexpected request")
		}
	})

	got, err := p.Publish(note, "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	wantURL := "https://example.test/spaces/SYN/pages/456"
	if got != wantURL {
		t.Fatalf("published URL = %q, want %q", got, wantURL)
	}
	saved, err := os.ReadFile(note)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(saved), `confluence_url: "`+wantURL+`"`) {
		t.Fatalf("created-page mapping not saved: %s", saved)
	}
}

func TestPublishUpdatesMappedPageWithDoerAndSavesMapping(t *testing.T) {
	note := filepath.Join(t.TempDir(), "note.md")
	if err := os.WriteFile(note, []byte("---\nconfluence_url: https://example.test/spaces/ORIGINAL/pages/999\nspace: OTHER\nnotify_watchers: false\n---\n# Updated\n"), 0600); err != nil {
		t.Fatal(err)
	}
	p := New(Config{BaseURL: "https://example.test", Space: "SYN", ParentID: "123"})
	p.Info = func(string) {}
	p.Client = doerFunc(func(req *http.Request) (*http.Response, error) {
		switch {
		case req.Method == http.MethodGet && req.URL.RequestURI() == "/rest/api/content/123":
			return response(http.StatusOK, ""), nil
		case req.Method == http.MethodGet && req.URL.RequestURI() == "/rest/api/content/999?expand=version":
			return response(http.StatusOK, `{"title":"Existing title","version":{"number":4}}`), nil
		case req.Method == http.MethodGet && req.URL.RequestURI() == "/rest/api/content/999?expand=body.storage":
			return response(http.StatusOK, `{"body":{"storage":{"value":"<p>Old</p>","representation":"storage"}}}`), nil
		case req.Method == http.MethodPut && req.URL.RequestURI() == "/rest/api/content/999?notifyWatchers=false":
			var payload map[string]any
			if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
				t.Fatal(err)
			}
			if payload["id"] != "999" || payload["type"] != "page" || payload["title"] != "Existing title" {
				t.Errorf("update payload identity = %#v", payload)
			}
			if got := obj(payload["version"])["number"]; got != float64(5) {
				t.Errorf("update version number = %#v, want 5", got)
			}
			storage := obj(obj(payload["body"])["storage"])
			if storage["representation"] != "storage" || !strings.Contains(storage["value"].(string), "Updated") {
				t.Errorf("update storage body = %#v", storage)
			}
			return response(http.StatusOK, `{"version":{"number":5}}`), nil
		default:
			t.Fatalf("unexpected request: %s %s", req.Method, req.URL.RequestURI())
			return nil, errors.New("unexpected request")
		}
	})

	got, err := p.Publish(note, "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	wantURL := "https://example.test/spaces/ORIGINAL/pages/999"
	if got != wantURL {
		t.Fatalf("published URL = %q, want %q", got, wantURL)
	}
	saved, err := os.ReadFile(note)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(saved), `confluence_url: "`+wantURL+`"`) {
		t.Fatalf("updated-page mapping not saved: %s", saved)
	}
}

func TestPublishDoesNotCreateOnNon404MappedPageError(t *testing.T) {
	note := filepath.Join(t.TempDir(), "note.md")
	if err := os.WriteFile(note, []byte("---\nconfluence_url: https://example.test/pages/999\n---\n# Hi\n"), 0600); err != nil {
		t.Fatal(err)
	}
	p := New(Config{BaseURL: "https://example.test", Space: "SYN", ParentID: "123"})
	p.Info = func(string) {}
	p.Client = doerFunc(func(req *http.Request) (*http.Response, error) {
		target := req.URL.String()
		if strings.Contains(target, "/content/999?expand=version") {
			return response(500, `{"statusCode":500,"message":"unavailable"}`), nil
		}
		if strings.HasSuffix(target, "/content/123") {
			return response(200, ""), nil
		}
		t.Fatalf("unexpected request (would create page): %s", target)
		return nil, errors.New("unexpected request")
	})
	_, err := p.Publish(note, "", "", false)
	if err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("Publish error = %v, want HTTP 500", err)
	}
}

func TestUpdateRequiresStorageBody(t *testing.T) {
	p := New(Config{BaseURL: "https://example.test", Space: "SYN", ParentID: "123"})
	p.Info = func(string) {}
	p.Client = doerFunc(func(req *http.Request) (*http.Response, error) {
		target := req.URL.String()
		if strings.HasSuffix(target, "/content/123") {
			return response(200, ""), nil
		}
		switch {
		case strings.Contains(target, "?expand=version"):
			return response(200, `{"title":"Existing","version":{"number":1}}`), nil
		case strings.Contains(target, "?expand=body.storage"):
			return response(200, `{"body":{"storage":{}}}`), nil
		default:
			return nil, errors.New("unexpected request")
		}
	})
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
