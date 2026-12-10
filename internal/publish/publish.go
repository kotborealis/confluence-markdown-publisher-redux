package publish

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"obsidian-publish-confluence/internal/convert"
	"obsidian-publish-confluence/internal/kerberos"
)

const envPrefix = "OBSIDIAN_PUBLISH_CONFLUENCE"

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

type Config struct {
	BaseURL  string
	Space    string
	ParentID string
	AuthMode string
	Username string
	Password string
	APIToken string
}

func validAuthMode(mode string) bool {
	switch mode {
	case "auto", "sspi", "ccache", "basic", "pat":
		return true
	default:
		return false
	}
}

func integer(s string) any {
	n, e := strconv.ParseInt(s, 10, 64)
	if e != nil {
		return s
	}
	return n
}
func notifyQuery(path string, notify bool) string {
	if notify {
		return path
	}
	return path + "?notifyWatchers=false"
}
func (p *Publisher) url(id string) string {
	return strings.TrimRight(p.Config.BaseURL, "/") + "/spaces/" + p.Config.Space + "/pages/" + id
}
func (p *Publisher) urlFor(space, id string) string {
	return strings.TrimRight(p.Config.BaseURL, "/") + "/spaces/" + space + "/pages/" + id
}

func (p *Publisher) upload(id string, attachments []convert.Attachment) error {
	if len(attachments) == 0 {
		return nil
	}
	p.say(fmt.Sprintf("Uploading %d attachment(s)...", len(attachments)))
	for _, a := range attachments {
		name := a.Name
		upload := func() (int, string, error) {
			var body bytes.Buffer
			writer := multipart.NewWriter(&body)
			part, err := writer.CreateFormFile("file", name)
			if err != nil {
				return 0, "", err
			}
			if _, err = part.Write(a.Data); err != nil {
				return 0, "", err
			}
			if err = writer.Close(); err != nil {
				return 0, "", err
			}
			respBody, status, err := p.request(http.MethodPost, p.apiURL()+"/content/"+id+"/child/attachment", body.Bytes(), writer.FormDataContentType(), http.Header{"X-Atlassian-Token": []string{"no-check"}})
			return status, strings.TrimSpace(string(respBody)), err
		}
		code, detail, e := upload()
		if e != nil {
			return e
		}
		if code == http.StatusBadRequest {
			enc := url.QueryEscape(name)
			res, ge := p.get("/content/" + id + "/child/attachment?filename=" + enc)
			if ge != nil {
				return ge
			}
			arr, ok := res["results"].([]any)
			if !ok {
				return errors.New("Confluence API returned invalid attachment results")
			}
			if len(arr) > 0 {
				aid, ok := num(obj(arr[0])["id"])
				if !ok {
					return errors.New("Confluence API returned an invalid attachment ID")
				}
				_, deleteStatus, ge := p.request(http.MethodDelete, p.apiURL()+"/content/"+aid, nil, "", nil)
				if ge != nil {
					return ge
				}
				if deleteStatus < 200 || deleteStatus >= 300 {
					return fmt.Errorf("Failed to delete attachment %s (HTTP %d)", name, deleteStatus)
				}
				p.say("Attachment " + name + " already exists, replacing it...")
				code, detail, e = upload()
				if e != nil {
					return e
				}
			}
		}
		if code != http.StatusOK {
			suffix := ""
			if detail != "" {
				suffix = ": " + detail
			}
			return fmt.Errorf("Failed to upload attachment %s (HTTP %d)%s", name, code, suffix)
		}
		p.say("Uploaded: " + name)
	}
	return nil
}

var inlineMarker = regexp.MustCompile(`(?is)<ac:inline-comment-marker\b([^>]*)>(.*?)</ac:inline-comment-marker\s*>`)
var inlineOpen = regexp.MustCompile(`(?is)<ac:inline-comment-marker\b([^>]*)>`)
var refMarker = regexp.MustCompile(`(?i)\bac:ref\s*=\s*["']([^"']*)["']`)

type textRun struct {
	text    string
	offsets [][2]int
}

// htmlTextRuns keeps decoded characters associated with their storage-format
// byte offsets. Markup boundaries intentionally split runs, as Python's
// HTMLParser-based implementation does.
func htmlTextRuns(body string) []textRun {
	var runs []textRun
	var current strings.Builder
	var offsets [][2]int
	flush := func() {
		if len(offsets) != 0 {
			runs = append(runs, textRun{current.String(), append([][2]int(nil), offsets...)})
			current.Reset()
			offsets = nil
		}
	}
	for i := 0; i < len(body); {
		if body[i] == '<' {
			if end := strings.IndexByte(body[i:], '>'); end >= 0 {
				flush()
				i += end + 1
				continue
			}
		}
		if body[i] == '&' {
			if end := strings.IndexByte(body[i:], ';'); end > 1 && end < 40 {
				token := body[i : i+end+1]
				decoded := html.UnescapeString(token)
				if decoded != token {
					for _, r := range decoded {
						current.WriteRune(r)
						offsets = append(offsets, [2]int{i, i + len(token)})
					}
					i += len(token)
					continue
				}
			}
		}
		r, size := utf8.DecodeRuneInString(body[i:])
		current.WriteRune(r)
		offsets = append(offsets, [2]int{i, i + size})
		i += size
	}
	flush()
	return runs
}

func preserveComments(old, body string, info func(string)) string {
	type comment struct {
		ref, text string
		position  int
	}
	type insertion struct {
		start, end int
		ref        string
		fallback   *string
	}
	type anchorRange struct {
		start, end int
		refs       []insertion
	}
	var comments []comment
	openings := inlineOpen.FindAllStringSubmatchIndex(old, -1)
	for i, m := range openings {
		ref := refMarker.FindStringSubmatch(old[m[2]:m[3]])
		if ref == nil {
			continue
		}
		next := len(old)
		if i+1 < len(openings) {
			next = openings[i+1][0]
		}
		closeRel := regexp.MustCompile(`(?i)</ac:inline-comment-marker\s*>`).FindStringIndex(old[m[1]:next])
		end := next
		if closeRel != nil {
			end = m[1] + closeRel[0]
		}
		text := regexp.MustCompile(`<[^>]*>`).ReplaceAllString(old[m[1]:end], "")
		comments = append(comments, comment{ref[1], html.UnescapeString(text), m[0]})
	}
	var inserts []insertion
	fallbackCount := 0
	runs := htmlTextRuns(body)
	for _, c := range comments {
		type match struct{ start, end int }
		var matches []match
		if c.text != "" {
			for _, run := range runs {
				for from := 0; from <= len(run.text)-len(c.text); {
					found := strings.Index(run.text[from:], c.text)
					if found < 0 {
						break
					}
					found += from
					endByte := found + len(c.text)
					start := utf8.RuneCountInString(run.text[:found])
					end := utf8.RuneCountInString(run.text[:endByte])
					if found < len(run.offsets) && end <= len(run.offsets) {
						matches = append(matches, match{run.offsets[start][0], run.offsets[end-1][1]})
					}
					from = endByte
				}
			}
		}
		if len(matches) == 1 {
			inserts = append(inserts, insertion{start: matches[0].start, end: matches[0].end, ref: c.ref})
			continue
		}
		desired := float64(c.position) / float64(maxInt(len(old), 1)) * float64(len(body))
		bestDistance, bestStart, bestEnd := math.Inf(1), 0, 0
		for _, run := range runs {
			runes := []rune(run.text)
			for wi := 0; wi < len(runes); {
				for wi < len(runes) && unicode.IsSpace(runes[wi]) {
					wi++
				}
				ws := wi
				for wi < len(runes) && !unicode.IsSpace(runes[wi]) {
					wi++
				}
				if ws == wi {
					continue
				}
				start, end := run.offsets[ws][0], run.offsets[wi-1][1]
				distance := math.Abs(float64(start+end)/2 - desired)
				if distance < bestDistance {
					bestDistance, bestStart, bestEnd = distance, start, end
				}
			}
		}
		if !math.IsInf(bestDistance, 1) {
			word := html.UnescapeString(body[bestStart:bestEnd])
			fallbackCount++
			info(fmt.Sprintf("Warning: inline comment %s could not be matched exactly; reattached to nearby text %q.", c.ref, word))
			inserts = append(inserts, insertion{start: bestStart, end: bestEnd, ref: c.ref})
		} else if c.text != "" {
			fallbackCount++
			info(fmt.Sprintf("Warning: inline comment %s has no surviving text; preserved its original marked text in a fallback paragraph.", c.ref))
			text := c.text
			inserts = append(inserts, insertion{start: len(body), end: len(body), ref: c.ref, fallback: &text})
		} else {
			fallbackCount++
			info(fmt.Sprintf("Warning: inline comment %s has no surviving text or anchor text; preserved its ref in an empty fallback marker.", c.ref))
			inserts = append(inserts, insertion{start: len(body), end: len(body), ref: c.ref})
		}
	}
	sort.Slice(inserts, func(i, j int) bool {
		if inserts[i].start == inserts[j].start {
			if inserts[i].end == inserts[j].end {
				return inserts[i].ref < inserts[j].ref
			}
			return inserts[i].end < inserts[j].end
		}
		return inserts[i].start < inserts[j].start
	})
	var ranges []anchorRange
	for _, in := range inserts {
		if len(ranges) > 0 && (in.start < ranges[len(ranges)-1].end || (in.start == ranges[len(ranges)-1].start && in.end == ranges[len(ranges)-1].end && in.start < in.end)) {
			r := &ranges[len(ranges)-1]
			if in.end > r.end {
				r.end = in.end
			}
			r.refs = append(r.refs, in)
		} else {
			ranges = append(ranges, anchorRange{in.start, in.end, []insertion{in}})
		}
	}
	for i := len(ranges) - 1; i >= 0; i-- {
		r := ranges[i]
		segment := body[r.start:r.end]
		wrapped := segment
		for _, in := range r.refs {
			if in.fallback != nil {
				wrapped = html.EscapeString(*in.fallback)
			}
		}
		for _, in := range r.refs {
			wrapped = `<ac:inline-comment-marker ac:ref="` + html.EscapeString(in.ref) + `">` + wrapped + `</ac:inline-comment-marker>`
		}
		if r.start == r.end && r.refs[0].fallback != nil {
			wrapped = "<p>" + wrapped + "</p>"
		}
		body = body[:r.start] + wrapped + body[r.end:]
	}
	if fallbackCount > 0 {
		info(fmt.Sprintf("Preserved %d inline comment marker(s) using fallback anchors.", fallbackCount))
	}
	return body
}

func ConfigFromEnv() Config {
	authMode := os.Getenv(envPrefix + "_AUTH_MODE")
	if authMode == "" {
		authMode = "auto"
	}
	return Config{
		BaseURL:  os.Getenv(envPrefix + "_BASE_URL"),
		Space:    os.Getenv(envPrefix + "_SPACE"),
		ParentID: os.Getenv(envPrefix + "_PARENT_ID"),
		AuthMode: authMode,
		Username: os.Getenv(envPrefix + "_USERNAME"),
		Password: os.Getenv(envPrefix + "_PASSWORD"),
		APIToken: os.Getenv(envPrefix + "_API_TOKEN"),
	}
}

type Doer interface {
	Do(*http.Request) (*http.Response, error)
}

type Publisher struct {
	Config Config
	Client Doer
	Info   func(string)
}

func sameOrigin(a, b *url.URL) bool {
	return strings.EqualFold(a.Scheme, b.Scheme) && strings.EqualFold(a.Host, b.Host)
}

func New(config Config) *Publisher {
	if config.AuthMode == "" {
		config.AuthMode = "auto"
	}
	return &Publisher{Config: config, Info: func(s string) { fmt.Fprintln(os.Stderr, "  "+s) }}
}

func (p *Publisher) say(s string) {
	if p.Info != nil {
		p.Info(s)
	}
}

func (p *Publisher) apiURL() string { return strings.TrimRight(p.Config.BaseURL, "/") + "/rest/api" }

func (p *Publisher) requireConfig() error {
	return requireConfig(p.Config.BaseURL, p.Config.Space, p.Config.ParentID)
}

func requireConfig(baseURL, space, parentID string) error {
	if baseURL == "" {
		return fmt.Errorf("Set %s_BASE_URL or pass --base-url", envPrefix)
	}
	if space == "" {
		return fmt.Errorf("Set %s_SPACE or pass --space", envPrefix)
	}
	if parentID == "" {
		return fmt.Errorf("Set %s_PARENT_ID or pass --parent-id", envPrefix)
	}
	parsedParentID, err := strconv.ParseUint(parentID, 10, 64)
	if err != nil || parsedParentID == 0 {
		return fmt.Errorf("Invalid parent ID %q: expected a positive integer", parentID)
	}
	return nil
}

func (p *Publisher) request(method, target string, input []byte, contentType string, headers http.Header) ([]byte, int, error) {
	req, err := http.NewRequest(method, target, bytes.NewReader(input))
	if err != nil {
		return nil, 0, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for key, values := range headers {
		for _, value := range values {
			req.Header.Add(key, value)
		}
	}
	switch p.Config.AuthMode {
	case "basic":
		req.SetBasicAuth(p.Config.Username, p.Config.Password)
	case "pat":
		req.Header.Set("Authorization", "Bearer "+p.Config.APIToken)
	}
	resp, err := p.Client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	return body, resp.StatusCode, err
}

type apiError struct {
	StatusCode int    `json:"statusCode"`
	Message    string `json:"message"`
	Reason     string `json:"reason"`
}

func parseResponse(data []byte, httpStatus ...int) (map[string]any, error) {
	status := 0
	if len(httpStatus) > 0 {
		status = httpStatus[0]
	}
	statusDetail := ""
	if status != 0 {
		statusDetail = fmt.Sprintf(" (HTTP %d)", status)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, fmt.Errorf("Confluence API returned an empty response%s", statusDetail)
	}
	var obj map[string]any
	if err := json.Unmarshal(data, &obj); err != nil {
		s := strings.TrimSpace(string(data))
		if len(s) > 500 {
			s = s[:500]
		}
		return nil, fmt.Errorf("Confluence API returned non-JSON response%s: %s", statusDetail, s)
	}
	if obj == nil {
		return nil, errors.New("Confluence API response is not an object")
	}
	var e apiError
	_ = json.Unmarshal(data, &e)
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(data, &fields)
	if raw, ok := fields["statusCode"]; ok {
		var status int
		if err := json.Unmarshal(raw, &status); err != nil {
			return nil, errors.New("Confluence API returned an invalid status code")
		}
	}
	if e.StatusCode != 0 && e.StatusCode != 200 {
		parts := []string{fmt.Sprintf("HTTP %d", e.StatusCode)}
		if e.Message != "" {
			parts = append(parts, e.Message)
		}
		if e.Reason != "" {
			parts = append(parts, "reason="+e.Reason)
		}
		return nil, errors.New(strings.Join(parts, "; "))
	}
	if status >= 400 {
		parts := []string{fmt.Sprintf("HTTP %d", status)}
		if e.Message != "" {
			parts = append(parts, e.Message)
		}
		if e.Reason != "" {
			parts = append(parts, "reason="+e.Reason)
		}
		return nil, errors.New(strings.Join(parts, "; "))
	}
	return obj, nil
}

func (p *Publisher) get(path string) (map[string]any, error) {
	b, status, e := p.request(http.MethodGet, p.apiURL()+path, nil, "", nil)
	if e != nil {
		return nil, e
	}
	return parseResponse(b, status)
}
func (p *Publisher) send(method, path string, payload any) (map[string]any, error) {
	b, e := json.Marshal(payload)
	if e != nil {
		return nil, e
	}
	returnRaw, status, e := p.request(method, p.apiURL()+path, b, "application/json", nil)
	if e != nil {
		return nil, e
	}
	return parseResponse(returnRaw, status)
}

func num(v any) (string, bool) {
	switch n := v.(type) {
	case string:
		if n != "" {
			if _, e := strconv.ParseUint(n, 10, 64); e == nil {
				return n, true
			}
		}
	case float64:
		if n >= 0 && n == float64(uint64(n)) {
			return strconv.FormatUint(uint64(n), 10), true
		}
	}
	return "", false
}
func obj(v any) map[string]any { m, _ := v.(map[string]any); return m }

var frontmatter = regexp.MustCompile(`(?s)\A(?:\x{feff})?---[ \t]*\r?\n(.*?)\r?\n---[ \t]*(?:\r?\n|\z)`)

type noteMetadata struct {
	pageURL        string
	space          string
	parentID       string
	notifyWatchers bool
}

func readMetadata(path string) (noteMetadata, error) {
	b, e := os.ReadFile(path)
	if e != nil {
		return noteMetadata{}, e
	}
	meta := noteMetadata{notifyWatchers: true}
	m := frontmatter.FindSubmatch(b)
	if m == nil {
		return meta, nil
	}
	for _, line := range strings.Split(string(m[1]), "\n") {
		s := strings.TrimSpace(line)
		if strings.HasPrefix(s, "confluence_url") {
			q := regexp.MustCompile(`^confluence_url\s*:\s*(.*?)\s*$`).FindStringSubmatch(s)
			if q == nil {
				return noteMetadata{}, errors.New("Invalid confluence_url in frontmatter")
			}
			meta.pageURL = strings.Trim(strings.TrimSpace(q[1]), "'\"")
			if meta.pageURL == "" {
				return noteMetadata{}, errors.New("Frontmatter confluence_url cannot be empty")
			}
		}
		if q := regexp.MustCompile(`^\s*notify_watchers\s*:\s*(.*?)\s*$`).FindStringSubmatch(line); q != nil {
			v := strings.ToLower(strings.Trim(strings.SplitN(q[1], "#", 2)[0], "'\" "))
			meta.notifyWatchers = v != "false"
		}
		if q := regexp.MustCompile(`^\s*["']?space["']?\s*:\s*(.*?)\s*(?:#.*)?$`).FindStringSubmatch(line); q != nil {
			meta.space = strings.Trim(strings.TrimSpace(q[1]), "'\"")
		}
		if q := regexp.MustCompile(`^\s*["']?parent-id["']?\s*:\s*(.*?)\s*(?:#.*)?$`).FindStringSubmatch(line); q != nil {
			meta.parentID = strings.Trim(strings.TrimSpace(q[1]), "'\"")
		}
	}
	return meta, nil
}

func readMeta(path string) (string, bool, error) {
	meta, err := readMetadata(path)
	return meta.pageURL, meta.notifyWatchers, err
}
func pageID(link string) (string, error) {
	u, e := url.Parse(link)
	if e == nil && u != nil {
		if x := u.Query().Get("pageId"); x != "" {
			if _, ok := num(x); ok {
				return x, nil
			}
			return "", fmt.Errorf("Invalid Confluence page ID in URL: %s", link)
		}
	}
	if e != nil || u == nil {
		return "", fmt.Errorf("Cannot extract Confluence page ID from URL: %s", link)
	}
	r := regexp.MustCompile(`/pages/([0-9]+)(?:/|$)`).FindStringSubmatch(u.Path)
	if r == nil {
		return "", fmt.Errorf("Cannot extract Confluence page ID from URL: %s", link)
	}
	return r[1], nil
}
func (p *Publisher) saveURL(path, value string) error {
	b, e := os.ReadFile(path)
	if e != nil {
		return e
	}
	s := string(b)
	line := `confluence_url: "` + value + `"`
	m := frontmatter.FindStringSubmatchIndex(s)
	if m == nil {
		s = "---\n" + line + "\n---\n" + s
	} else {
		bodyStart, bodyEnd := m[2], m[3]
		body := s[bodyStart:bodyEnd]
		re := regexp.MustCompile(`(?m)^confluence_url\s*:.*$`)
		if re.MatchString(body) {
			body = re.ReplaceAllString(body, line)
		} else {
			body = line + "\n" + body
		}
		s = s[:bodyStart] + body + s[bodyEnd:]
	}
	return os.WriteFile(path, []byte(s), 0644)
}

func (p *Publisher) Publish(path, title, pageURL string, dry bool) (string, error) {
	abs, e := filepath.Abs(path)
	if e != nil {
		return "", e
	}
	meta, e := readMetadata(abs)
	if e != nil {
		return "", e
	}
	space, parentID := p.Config.Space, p.Config.ParentID
	if meta.space != "" {
		space = meta.space
	}
	if meta.parentID != "" {
		parentID = meta.parentID
	}
	if e := requireConfig(p.Config.BaseURL, space, parentID); e != nil {
		return "", e
	}
	if title == "" {
		title = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}
	p.say("Title:       " + title)
	p.say("Space:       " + space)
	p.say("Parent ID:   " + parentID)
	p.say("Converting markdown...")
	result, e := convert.Convert(abs)
	if e != nil {
		return "", e
	}
	if result.Body == "" {
		return "", errors.New("Conversion produced empty body")
	}
	if pageURL == "" {
		pageURL = meta.pageURL
	}
	id := ""
	if pageURL != "" {
		id, e = pageID(pageURL)
		if e != nil {
			return "", e
		}
	}
	if dry {
		action := "create"
		if id != "" {
			action = "update"
		}
		p.say("Dry run:     " + action)
		p.say(fmt.Sprintf("Attachments: %d", len(result.Attachments)))
		for _, a := range result.Attachments {
			p.say("  - " + a.Name)
		}
		p.say(fmt.Sprintf("PlantUML:    %d macro(s)", result.PlantUMLCount))
		return "DRY-RUN", nil
	}
	if !validAuthMode(p.Config.AuthMode) {
		return "", fmt.Errorf("Invalid auth mode %q: expected auto, sspi, ccache, basic, or pat", p.Config.AuthMode)
	}
	if p.Config.AuthMode == "basic" || p.Config.AuthMode == "pat" {
		base, err := url.Parse(p.Config.BaseURL)
		if err != nil || base.Scheme != "https" || base.Host == "" {
			return "", errors.New("Credential authentication requires an HTTPS base URL")
		}
		if p.Config.AuthMode == "basic" {
			if strings.TrimSpace(p.Config.Username) == "" || strings.Contains(p.Config.Username, ":") || p.Config.Password == "" {
				return "", fmt.Errorf("Set valid %s_USERNAME and %s_PASSWORD for basic authentication", envPrefix, envPrefix)
			}
		} else if strings.TrimSpace(p.Config.APIToken) == "" {
			return "", fmt.Errorf("Set %s_API_TOKEN for PAT authentication", envPrefix)
		}
	}
	if p.Client == nil {
		switch p.Config.AuthMode {
		case "basic", "pat":
			p.Client = &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) > 0 && !sameOrigin(via[0].URL, req.URL) {
					return errors.New("Cross-origin redirects are not allowed with credential authentication")
				}
				return nil
			}}
		default:
			client, err := kerberos.NewClient(p.Config.BaseURL, p.Config.AuthMode)
			if err != nil {
				return "", err
			}
			p.Client = client
		}
	}
	_, status, e := p.request(http.MethodGet, p.apiURL()+"/content/"+parentID, nil, "", nil)
	if e != nil {
		return "", e
	}
	if status != 200 {
		return "", fmt.Errorf("Cannot authenticate to Confluence with auth mode %q (HTTP %d). Check credentials and configuration.", p.Config.AuthMode, status)
	}
	if id != "" {
		p.say("Found existing page ID: " + id + " (updating...)")
		d, e := p.get("/content/" + id + "?expand=version")
		if e != nil && strings.Contains(e.Error(), "HTTP 404") {
			p.say(fmt.Sprintf("Stored page ID %s is stale (%s); creating a new page...", id, e))
			id = ""
		} else if e != nil {
			return "", e
		} else {
			v, ok := num(obj(d["version"])["number"])
			if !ok {
				return "", errors.New("Confluence API response does not include valid version info")
			}
			existingTitle, _ := d["title"].(string)
			if existingTitle == "" {
				return "", fmt.Errorf("Confluence API response for page %s does not include title info", id)
			}
			bodyResp, e := p.get("/content/" + id + "?expand=body.storage")
			if e != nil {
				return "", e
			}
			storage := obj(obj(bodyResp["body"])["storage"])
			old, ok := storage["value"].(string)
			if !ok {
				return "", errors.New("Confluence API response does not include storage body")
			}
			updated := preserveComments(old, result.Body, p.say)
			ver, _ := strconv.Atoi(v)
			r, e := p.send("PUT", notifyQuery("/content/"+id, meta.notifyWatchers), map[string]any{"id": id, "type": "page", "title": existingTitle, "version": map[string]int{"number": ver + 1}, "body": map[string]any{"storage": map[string]string{"value": updated, "representation": "storage"}}})
			if e != nil {
				return "", e
			}
			vn, ok := num(obj(r["version"])["number"])
			if !ok {
				return "", errors.New("Confluence API response does not include a valid version")
			}
			p.say("Updated to version: " + vn)
			if e = p.upload(id, result.Attachments); e != nil {
				return "", e
			}
			if e = p.saveURL(abs, pageURL); e != nil {
				return "", e
			}
			return pageURL, nil
		}
	}
	p.say("Creating new page under parent " + parentID + "...")
	r, e := p.send("POST", notifyQuery("/content", meta.notifyWatchers), map[string]any{"type": "page", "title": title, "space": map[string]string{"key": space}, "ancestors": []any{map[string]any{"id": integer(parentID)}}, "body": map[string]any{"storage": map[string]string{"value": result.Body, "representation": "storage"}}})
	if e != nil {
		return "", e
	}
	id, ok := num(r["id"])
	if !ok {
		return "", errors.New("Confluence API response does not include a valid page ID")
	}
	p.say("Created page ID: " + id)
	if e = p.upload(id, result.Attachments); e != nil {
		return "", e
	}
	pageURL = p.urlFor(space, id)
	if e = p.saveURL(abs, pageURL); e != nil {
		return "", e
	}
	return pageURL, nil
}
