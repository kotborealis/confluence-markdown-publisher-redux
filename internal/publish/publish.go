package publish

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"math"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"obsidian-publish-confluence/internal/convert"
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

func (p *Publisher) upload(id string, attachments []convert.Attachment) error {
	if len(attachments) == 0 {
		return nil
	}
	p.say(fmt.Sprintf("Uploading %d attachment(s)...", len(attachments)))
	for _, a := range attachments {
		f, e := os.CreateTemp("", "opc-upload-*")
		if e != nil {
			return e
		}
		name := a.Name
		if _, e = f.Write(a.Data); e != nil {
			f.Close()
			os.Remove(f.Name())
			return e
		}
		f.Close()
		upload := func() (string, string, error) {
			args := []string{"-s", "-w", "\n%{http_code}", "--negotiate", "-u", ":", "-H", "X-Atlassian-Token: no-check", "-F", "file=@" + f.Name() + ";filename=" + name, p.apiURL() + "/content/" + id + "/child/attachment"}
			b, e := p.Run("curl", args, nil)
			if e != nil {
				return "", "", e
			}
			body, code, _ := strings.Cut(strings.TrimRight(string(b), "\n"), "\n")
			return code, strings.TrimSpace(body), nil
		}
		code, detail, e := upload()
		if e != nil {
			os.Remove(f.Name())
			return e
		}
		if code == "400" {
			enc := url.QueryEscape(name)
			res, ge := p.get("/content/" + id + "/child/attachment?filename=" + enc)
			if ge != nil {
				os.Remove(f.Name())
				return ge
			}
			arr, ok := res["results"].([]any)
			if !ok {
				os.Remove(f.Name())
				return errors.New("Confluence API returned invalid attachment results")
			}
			if len(arr) > 0 {
				aid, ok := num(obj(arr[0])["id"])
				if !ok {
					os.Remove(f.Name())
					return errors.New("Confluence API returned an invalid attachment ID")
				}
				_, deleteStatus, ge := p.request([]string{"-X", "DELETE", p.apiURL() + "/content/" + aid}, nil)
				if ge != nil {
					os.Remove(f.Name())
					return ge
				}
				if deleteStatus < 200 || deleteStatus >= 300 {
					os.Remove(f.Name())
					return fmt.Errorf("Failed to delete attachment %s (HTTP %d)", name, deleteStatus)
				}
				p.say("Attachment " + name + " already exists, replacing it...")
				code, detail, e = upload()
				if e != nil {
					os.Remove(f.Name())
					return e
				}
			}
		}
		os.Remove(f.Name())
		if code != "200" {
			suffix := ""
			if detail != "" {
				suffix = ": " + detail
			}
			return fmt.Errorf("Failed to upload attachment %s (HTTP %s)%s", name, code, suffix)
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
	return Config{os.Getenv(envPrefix + "_BASE_URL"), os.Getenv(envPrefix + "_SPACE"), os.Getenv(envPrefix + "_PARENT_ID")}
}

type Runner func(name string, args []string, stdin []byte) ([]byte, error)

type Publisher struct {
	Config Config
	Run    Runner
	Info   func(string)
}

func New(config Config) *Publisher {
	return &Publisher{Config: config, Run: runCommand, Info: func(s string) { fmt.Fprintln(os.Stderr, "  "+s) }}
}

func runCommand(name string, args []string, stdin []byte) ([]byte, error) {
	cmd := exec.Command(name, args...)
	cmd.Stdin = bytes.NewReader(stdin)
	cmd.Env = os.Environ()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if stderr.Len() > 0 {
			return nil, fmt.Errorf("%s", strings.TrimSpace(stderr.String()))
		}
		return nil, err
	}
	return out, nil
}

func (p *Publisher) say(s string) {
	if p.Info != nil {
		p.Info(s)
	}
}

func (p *Publisher) apiURL() string { return strings.TrimRight(p.Config.BaseURL, "/") + "/rest/api" }

func (p *Publisher) requireConfig() error {
	if p.Config.BaseURL == "" {
		return fmt.Errorf("Set %s_BASE_URL or pass --base-url", envPrefix)
	}
	if p.Config.Space == "" {
		return fmt.Errorf("Set %s_SPACE or pass --space", envPrefix)
	}
	if p.Config.ParentID == "" {
		return fmt.Errorf("Set %s_PARENT_ID or pass --parent-id", envPrefix)
	}
	parentID, err := strconv.ParseUint(p.Config.ParentID, 10, 64)
	if err != nil || parentID == 0 {
		return fmt.Errorf("Invalid parent ID %q: expected a positive integer", p.Config.ParentID)
	}
	return nil
}

func (p *Publisher) request(args []string, input []byte) ([]byte, int, error) {
	base := []string{"-s", "-w", "\n%{http_code}", "--negotiate", "-u", ":", "-H", "Content-Type: application/json"}
	result, err := p.Run("curl", append(base, args...), input)
	if err != nil {
		return nil, 0, err
	}
	body, status, ok := splitHTTPStatus(result)
	if !ok {
		return result, 0, nil
	}
	return append([]byte(nil), body...), status, nil
}

func splitHTTPStatus(result []byte) ([]byte, int, bool) {
	if len(result) < 4 || result[len(result)-4] != '\n' {
		return result, 0, false
	}
	code, err := strconv.Atoi(string(result[len(result)-3:]))
	if err != nil {
		return result, 0, false
	}
	return result[:len(result)-4], code, true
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
	b, status, e := p.request([]string{p.apiURL() + path}, nil)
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
	returnRaw, status, e := p.request([]string{"-X", method, p.apiURL() + path, "--data-binary", "@-"}, b)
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

func readMeta(path string) (string, bool, error) {
	b, e := os.ReadFile(path)
	if e != nil {
		return "", true, e
	}
	m := frontmatter.FindSubmatch(b)
	if m == nil {
		return "", true, nil
	}
	var page string
	notify := true
	for _, line := range strings.Split(string(m[1]), "\n") {
		s := strings.TrimSpace(line)
		if strings.HasPrefix(s, "confluence_url") {
			q := regexp.MustCompile(`^confluence_url\s*:\s*(.*?)\s*$`).FindStringSubmatch(s)
			if q == nil {
				return "", notify, errors.New("Invalid confluence_url in frontmatter")
			}
			page = strings.Trim(strings.TrimSpace(q[1]), "'\"")
			if page == "" {
				return "", notify, errors.New("Frontmatter confluence_url cannot be empty")
			}
		}
		if q := regexp.MustCompile(`^\s*notify_watchers\s*:\s*(.*?)\s*$`).FindStringSubmatch(line); q != nil {
			v := strings.ToLower(strings.Trim(strings.SplitN(q[1], "#", 2)[0], "'\" "))
			notify = v != "false"
		}
	}
	return page, notify, nil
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
	if e := p.requireConfig(); e != nil {
		return "", e
	}
	abs, e := filepath.Abs(path)
	if e != nil {
		return "", e
	}
	if title == "" {
		title = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}
	p.say("Title:       " + title)
	p.say("Space:       " + p.Config.Space)
	p.say("Parent ID:   " + p.Config.ParentID)
	p.say("Converting markdown...")
	result, e := convert.Convert(abs)
	if e != nil {
		return "", e
	}
	if result.Body == "" {
		return "", errors.New("Conversion produced empty body")
	}
	metaURL, notify, e := readMeta(abs)
	if e != nil {
		return "", e
	}
	if pageURL == "" {
		pageURL = metaURL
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
	if _, e := p.Run("klist", []string{"-s"}, nil); e != nil {
		return "", errors.New("No Kerberos ticket. Run: kinit <your-login>@REALM")
	}
	_, status, e := p.request([]string{"-o", "/dev/null", p.apiURL() + "/content/" + p.Config.ParentID}, nil)
	if e != nil {
		return "", e
	}
	if status != 200 {
		return "", fmt.Errorf("Cannot authenticate to Confluence (HTTP %d). Check Kerberos ticket and config.", status)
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
			r, e := p.send("PUT", notifyQuery("/content/"+id, notify), map[string]any{"id": id, "type": "page", "title": existingTitle, "version": map[string]int{"number": ver + 1}, "body": map[string]any{"storage": map[string]string{"value": updated, "representation": "storage"}}})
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
			pageURL = p.url(id)
			if e = p.saveURL(abs, pageURL); e != nil {
				return "", e
			}
			return pageURL, nil
		}
	}
	p.say("Creating new page under parent " + p.Config.ParentID + "...")
	r, e := p.send("POST", notifyQuery("/content", notify), map[string]any{"type": "page", "title": title, "space": map[string]string{"key": p.Config.Space}, "ancestors": []any{map[string]any{"id": integer(p.Config.ParentID)}}, "body": map[string]any{"storage": map[string]string{"value": result.Body, "representation": "storage"}}})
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
	pageURL = p.url(id)
	if e = p.saveURL(abs, pageURL); e != nil {
		return "", e
	}
	return pageURL, nil
}
