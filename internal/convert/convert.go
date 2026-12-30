// Package convert converts Obsidian Markdown notes to Confluence storage format.
package convert

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	goldmarkhtml "github.com/yuin/goldmark/renderer/html"
)

// Attachment is a binary to upload. Path is the source file when applicable;
// generated Canvas SVGs have an empty source path.
type Attachment struct {
	Name string
	Data []byte
	Path string
}

// Result contains a Confluence storage body and the assets referenced by it.
type Result struct {
	Body          string
	Attachments   []Attachment
	PlantUMLCount int
}

var imageExt = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".svg": true, ".bmp": true}
var wikiEmbed = regexp.MustCompile(`!\[\[([^\]]+)\]\]`)
var fence = regexp.MustCompile("(?is)```(plantuml|puml)\\s*\\n(.*?)```")
var tocFence = regexp.MustCompile("(?is)```table-of-contents\\s*\\n.*?```")
var frontmatter = regexp.MustCompile(`(?s)\A(?:\x{feff})?---[ \t]*\r?\n.*?\r?\n---[ \t]*(?:\r?\n|\z)`)
var markdownImage = regexp.MustCompile(`<img\b[^>]*\bsrc="([^"]+)"[^>]*>`)

func cdataSafe(value string) string {
	return strings.ReplaceAll(value, "]]>", "]]]]><![CDATA[>")
}

func renderMarkdown(text string) string {
	var rendered bytes.Buffer
	markdown := goldmark.New(
		goldmark.WithExtensions(extension.GFM),
		goldmark.WithRendererOptions(goldmarkhtml.WithUnsafe(), goldmarkhtml.WithHardWraps(), goldmarkhtml.WithXHTML()),
	)
	if err := markdown.Convert([]byte(strings.ReplaceAll(text, "\r\n", "\n")), &rendered); err != nil {
		return ""
	}
	// Keep Goldmark's XHTML-style serialization of void elements. Raw HTML is
	// intentionally enabled, so removing the closing slash broadly would also
	// make raw and Markdown-generated void tags invalid in Confluence storage.
	body := rendered.String()
	// Goldmark separates a list item from its nested list with a source
	// newline. Python-Markdown serializes that list boundary without a tail.
	body = strings.ReplaceAll(body, "\n<ul>", "<ul>")
	body = strings.ReplaceAll(body, "\n<ol>", "<ol>")
	// Confluence's storage parser requires the compact XHTML-style <br/> spelling.
	body = strings.ReplaceAll(body, "<br>", "<br/>")
	body = strings.ReplaceAll(body, "<br />", "<br/>")
	body = transformTaskItems(body)
	return body
}

var markdownListMarker = regexp.MustCompile(`^(\s*)([-*+]|[0-9]+[.)])\s+(.*)$`)
var canvasShallowListIndent = regexp.MustCompile(`(?m)^ {1,3}([-*+]|[0-9]+[.)])(\s+.*)$`)
var canvasBareURL = regexp.MustCompile(`https?://[^\s<>()]+`)
var canvasHTMLToken = regexp.MustCompile(`(?s)<[^>]*>|[^<]+`)
var canvasHTMLAttr = regexp.MustCompile(`(?i)([a-z_:][-a-z0-9_:.]*)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)

func taskUUID(id int) string {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		sum := sha256.Sum256([]byte(strconv.Itoa(id)))
		copy(value[:], sum[:16])
	}
	value[6] = value[6]&0x0f | 0x40
	value[8] = value[8]&0x3f | 0x80
	encoded := hex.EncodeToString(value[:])
	return encoded[:8] + "-" + encoded[8:12] + "-" + encoded[12:16] + "-" + encoded[16:20] + "-" + encoded[20:]
}

type canvasTextLine struct {
	content string
	code    bool
}

type canvasTextPart struct {
	text                    string
	href                    string
	bold, italic, code, pre bool
}

func canvasHTMLAttrs(tag string) map[string]string {
	attrs := make(map[string]string)
	for _, match := range canvasHTMLAttr.FindAllStringSubmatch(tag, -1) {
		value := match[2]
		if value == "" {
			value = match[3]
		}
		if value == "" {
			value = match[4]
		}
		attrs[strings.ToLower(match[1])] = html.UnescapeString(value)
	}
	return attrs
}

func canvasMarkdownLines(text string) [][]canvasTextPart {
	// Match Python's Markdown extensions: fenced code, hard line breaks, sane
	// nested lists and bare URL autolinks.
	// Python-Markdown's sane_lists treats list markers indented by fewer than
	// four spaces as top-level siblings; Goldmark otherwise nests at two.
	text = canvasShallowListIndent.ReplaceAllString(text, "$1$2")
	matches := canvasBareURL.FindAllStringIndex(text, -1)
	if len(matches) > 0 {
		var prepared strings.Builder
		last := 0
		for _, match := range matches {
			prepared.WriteString(text[last:match[0]])
			url := text[match[0]:match[1]]
			alreadyLinked := match[0] > 0 && strings.ContainsRune(`[("'`, rune(text[match[0]-1]))
			if alreadyLinked {
				prepared.WriteString(url)
			} else {
				prepared.WriteByte('[')
				prepared.WriteString(url)
				prepared.WriteString("](")
				prepared.WriteString(url)
				prepared.WriteByte(')')
			}
			last = match[1]
		}
		prepared.WriteString(text[last:])
		text = prepared.String()
	}
	var rendered bytes.Buffer
	markdown := goldmark.New(
		goldmark.WithExtensions(extension.GFM),
		goldmark.WithRendererOptions(goldmarkhtml.WithUnsafe(), goldmarkhtml.WithHardWraps()),
	)
	if err := markdown.Convert([]byte(strings.ReplaceAll(text, "\r\n", "\n")), &rendered); err != nil {
		return [][]canvasTextPart{{}}
	}

	lines := [][]canvasTextPart{{}}
	bold, italic, code, pre := 0, 0, 0, 0
	href := ""
	type listState struct {
		kind  string
		count int
	}
	var lists []listState
	lineBreak := func() {
		if len(lines[len(lines)-1]) > 0 {
			lines = append(lines, []canvasTextPart{})
		}
	}
	appendText := func(value string, styled bool) {
		pieces := strings.Split(value, "\n")
		for i, piece := range pieces {
			if piece != "" {
				lines[len(lines)-1] = append(lines[len(lines)-1], canvasTextPart{
					text: piece, href: href, bold: styled && bold > 0,
					italic: styled && italic > 0, code: styled && code > 0,
					pre: styled && pre > 0,
				})
			} else if pre > 0 {
				lines[len(lines)-1] = append(lines[len(lines)-1], canvasTextPart{pre: true})
			}
			if i < len(pieces)-1 {
				lineBreak()
			}
		}
	}
	for _, token := range canvasHTMLToken.FindAllString(rendered.String(), -1) {
		if !strings.HasPrefix(token, "<") {
			appendText(html.UnescapeString(token), true)
			continue
		}
		lower := strings.ToLower(token)
		nameMatch := regexp.MustCompile(`^<\s*/?\s*([a-z0-9]+)`).FindStringSubmatch(lower)
		if len(nameMatch) < 2 {
			continue
		}
		tag := nameMatch[1]
		closing := strings.HasPrefix(lower, "</")
		attrs := canvasHTMLAttrs(token)
		switch {
		case !closing && (tag == "p" || tag == "div" || tag == "blockquote" || tag == "pre" || strings.HasPrefix(tag, "h") && len(tag) == 2):
			lineBreak()
			if tag == "blockquote" {
				appendText("> ", false)
			}
			if tag == "pre" {
				code++
				pre++
			}
			if strings.HasPrefix(tag, "h") && len(tag) == 2 {
				bold++
			}
		case !closing && (tag == "strong" || tag == "b"):
			bold++
		case closing && (tag == "strong" || tag == "b"):
			if bold > 0 {
				bold--
			}
		case !closing && (tag == "em" || tag == "i"):
			italic++
		case closing && (tag == "em" || tag == "i"):
			if italic > 0 {
				italic--
			}
		case !closing && tag == "code":
			code++
		case closing && tag == "code":
			if code > 0 {
				code--
			}
		case !closing && tag == "a":
			href = attrs["href"]
		case closing && tag == "a":
			href = ""
		case !closing && (tag == "ul" || tag == "ol"):
			lineBreak()
			lists = append(lists, listState{kind: tag})
		case closing && (tag == "ul" || tag == "ol"):
			if len(lists) > 0 {
				lists = lists[:len(lists)-1]
			}
			lineBreak()
		case !closing && tag == "li":
			lineBreak()
			if len(lists) > 0 {
				last := len(lists) - 1
				lists[last].count++
				prefix := strings.Repeat("  ", len(lists)-1)
				if lists[last].kind == "ol" {
					prefix += strconv.Itoa(lists[last].count) + ". "
				} else {
					prefix += "• "
				}
				appendText(prefix, false)
			}
		case !closing && tag == "br":
			lineBreak()
		case !closing && tag == "hr":
			lineBreak()
			appendText("----", false)
		case !closing && tag == "img" && attrs["alt"] != "":
			appendText(attrs["alt"], false)
		case closing && tag == "pre":
			if code > 0 {
				code--
			}
			if pre > 0 {
				pre--
			}
			lineBreak()
		case closing && tag == "li":
			// Goldmark preserves source trailing spaces in list items, while
			// Python-Markdown drops them before HTML serialization.
			if line := lines[len(lines)-1]; len(line) > 0 {
				last := &line[len(line)-1]
				last.text = strings.TrimRight(last.text, " \t\r")
				if last.text == "" {
					lines[len(lines)-1] = line[:len(line)-1]
				}
			}
		case closing && (tag == "p" || tag == "div" || tag == "blockquote" || strings.HasPrefix(tag, "h") && len(tag) == 2):
			if strings.HasPrefix(tag, "h") && len(tag) == 2 && bold > 0 {
				bold--
			}
			lineBreak()
		}
	}
	for len(lines) > 1 {
		last := lines[len(lines)-1]
		empty := len(last) == 0
		for _, part := range last {
			if part.text != "" || !part.pre {
				empty = false
				break
			}
		}
		if !empty {
			break
		}
		lines = lines[:len(lines)-1]
	}
	return lines
}

func canvasSVGLine(parts []canvasTextPart) string {
	var out strings.Builder
	for _, part := range parts {
		attrs := []string{}
		if part.bold {
			attrs = append(attrs, `font-weight="bold"`)
		}
		if part.italic {
			attrs = append(attrs, `font-style="italic"`)
		}
		if part.code {
			attrs = append(attrs, `font-family="monospace"`)
		}
		if part.pre {
			attrs = append(attrs, `font-size="14"`)
		}
		if part.href != "" {
			attrs = append(attrs, `text-decoration="underline"`)
		}
		content := html.EscapeString(part.text)
		if len(attrs) > 0 {
			content = `<tspan ` + strings.Join(attrs, " ") + `>` + content + `</tspan>`
		}
		if part.href != "" {
			content = `<a href="` + html.EscapeString(part.href) + `">` + content + `</a>`
		}
		out.WriteString(content)
	}
	return out.String()
}

// canvasLines converts Markdown (and raw HTML through Goldmark's renderer) to
// the semantic text rows used in Canvas SVG nodes.
var canvasTextChunk = regexp.MustCompile(`[[:space:]]+|[^[:space:]]+`)

func canvasLines(text string, width float64) []canvasTextLine {
	var result []canvasTextLine
	maxChars := int(width / 8)
	if maxChars < 1 {
		maxChars = 1
	}
	for _, paragraph := range canvasMarkdownLines(text) {
		parts := paragraph
		preformatted := false
		for _, part := range paragraph {
			if part.pre {
				preformatted = true
				break
			}
		}
		if !preformatted {
			var wrapped [][]canvasTextPart
			current := []canvasTextPart{}
			currentLength := 0
			for _, part := range paragraph {
				for _, chunk := range canvasTextChunk.FindAllString(part.text, -1) {
					chunkLength := len([]rune(chunk))
					if strings.TrimSpace(chunk) != "" && len(current) > 0 && currentLength+chunkLength > maxChars {
						wrapped = append(wrapped, current)
						current = []canvasTextPart{}
						currentLength = 0
					}
					partChunk := part
					partChunk.text = chunk
					current = append(current, partChunk)
					currentLength += chunkLength
				}
			}
			if len(current) > 0 {
				wrapped = append(wrapped, current)
			} else {
				wrapped = append(wrapped, []canvasTextPart{{}})
			}
			for _, line := range wrapped {
				appendCanvasLine(&result, line)
			}
			continue
		}
		appendCanvasLine(&result, parts)
	}
	if len(result) == 0 {
		return []canvasTextLine{{}}
	}
	return result
}

func appendCanvasLine(result *[]canvasTextLine, parts []canvasTextPart) {
	trimmed := false
	for _, part := range parts {
		if part.text != "" {
			trimmed = true
			break
		}
	}
	if !trimmed {
		return
	}
	content := canvasSVGLine(parts)
	code := len(parts) > 0 && parts[0].pre
	if code {
		content = strings.ReplaceAll(content, "\n", "")
	}
	*result = append(*result, canvasTextLine{content: content, code: code})
}

var checkboxInput = regexp.MustCompile(`(?i)<input\b[^>]*type="checkbox"[^>]*>`)

// transformTaskItems converts Goldmark GFM's checkbox list items into native
// Confluence tasks, balancing nested li tags so nested lists remain intact.
func transformTaskItems(body string) string {
	id := 0
	for {
		matches := checkboxInput.FindAllStringIndex(body, -1)
		if len(matches) == 0 {
			break
		}
		// Transform the deepest (rightmost) task first so an outer task's
		// body retains nested task lists as markup instead of swallowing the
		// nested checkbox as plain text.
		loc := matches[len(matches)-1]
		liStart := strings.LastIndex(body[:loc[0]], "<li")
		if liStart < 0 {
			body = body[:loc[0]] + body[loc[1]:]
			continue
		}
		depth, end := 0, -1
		tag := regexp.MustCompile(`(?i)</?li\b[^>]*>`)
		for _, match := range tag.FindAllStringIndex(body[liStart:], -1) {
			value := strings.ToLower(body[liStart+match[0] : liStart+match[1]])
			if strings.HasPrefix(value, "</li") {
				depth--
				if depth == 0 {
					end = liStart + match[1]
					break
				}
			} else {
				depth++
			}
		}
		if end < 0 {
			break
		}
		item := body[liStart:end]
		checked := strings.Contains(strings.ToLower(body[loc[0]:loc[1]]), "checked")
		item = checkboxInput.ReplaceAllString(item, "")
		item = regexp.MustCompile(`(?i)^<li(?:\s+class="[^"]*")?>\s*`).ReplaceAllString(item, "")
		item = strings.TrimSuffix(item, "</li>")
		item = strings.TrimSpace(item)
		status := "incomplete"
		if checked {
			status = "complete"
		}
		id++
		task := fmt.Sprintf(`<ac:task><ac:task-id>%d</ac:task-id><ac:task-uuid>%s</ac:task-uuid><ac:task-status>%s</ac:task-status><ac:task-body>%s</ac:task-body></ac:task>`, id, taskUUID(id), status, item)
		body = body[:liStart] + task + body[end:]
	}
	// Lists consisting solely of task macros become native task lists.
	list := regexp.MustCompile(`(?s)<(ul|ol)>\s*((?:<ac:task>.*?</ac:task>\s*)+)</(?:ul|ol)>`)
	body = list.ReplaceAllString(body, "<ac:task-list>$2</ac:task-list>")
	// A mixed nested list can contain both task macros and ordinary list
	// items. Keep its original ul/ol wrapper while grouping task runs.
	mixedList := regexp.MustCompile(`(?s)<(ul|ol)>(.*?)</(?:ul|ol)>`)
	taskRun := regexp.MustCompile(`(?s)(<ac:task>.*?</ac:task>\s*)+`)
	body = mixedList.ReplaceAllStringFunc(body, func(value string) string {
		parts := mixedList.FindStringSubmatch(value)
		return "<" + parts[1] + ">" + taskRun.ReplaceAllString(parts[2], `<ac:task-list>$0</ac:task-list>`) + "</" + parts[1] + ">"
	})
	// Tasks are transformed right-to-left to preserve nested list structure.
	// Restore IDs in document order once the markup is complete.
	idTag := regexp.MustCompile(`<ac:task-id>\d+</ac:task-id>`)
	id = 0
	body = idTag.ReplaceAllStringFunc(body, func(string) string {
		id++
		return fmt.Sprintf("<ac:task-id>%d</ac:task-id>", id)
	})
	uuidTag := regexp.MustCompile(`<ac:task-uuid>[^<]*</ac:task-uuid>`)
	id = 0
	return uuidTag.ReplaceAllStringFunc(body, func(string) string {
		id++
		return "<ac:task-uuid>" + taskUUID(id) + "</ac:task-uuid>"
	})
}

func attachmentName(note, source string) string {
	sum := sha256.Sum256([]byte(note + ":" + source))
	return "opc-" + hex.EncodeToString(sum[:])[:12] + "-" + filepath.Base(source)
}

func vaultRoot(dir string) string {
	for p := dir; ; p = filepath.Dir(p) {
		if st, err := os.Stat(filepath.Join(p, ".obsidian")); err == nil && st.IsDir() {
			return p
		}
		next := filepath.Dir(p)
		if next == p {
			return dir
		}
	}
}

func resolve(src, base, vault string) string {
	src = strings.TrimSpace(strings.ReplaceAll(src, "%20", " "))
	if src == "" {
		return ""
	}
	candidates := []string{}
	if filepath.IsAbs(src) {
		candidates = append(candidates, src)
	} else {
		candidates = append(candidates, filepath.Join(base, src), filepath.Join(vault, src),
			filepath.Join(base, "_attachments", filepath.Base(src)), filepath.Join(vault, "_attachments", filepath.Base(src)))
	}
	for _, p := range candidates {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	pattern := src
	if !strings.ContainsAny(src, `/\`) {
		pattern = filepath.Base(src)
	}
	var matches []string
	_ = filepath.Walk(vault, func(p string, info os.FileInfo, err error) error {
		if err == nil && info != nil && !info.IsDir() && (filepath.Base(p) == pattern || strings.HasSuffix(filepath.ToSlash(p), "/"+pattern)) {
			matches = append(matches, p)
		}
		return nil
	})
	sort.Strings(matches)
	if len(matches) > 0 {
		return matches[0]
	}
	return ""
}

// Convert reads notePath, resolves local media relative to its directory and
// nearest .obsidian vault, then returns storage markup and upload descriptors.
func Convert(notePath string) (Result, error) {
	abs, err := filepath.Abs(notePath)
	if err != nil {
		return Result{}, err
	}
	raw, err := os.ReadFile(abs)
	if err != nil {
		return Result{}, err
	}
	text := frontmatter.ReplaceAllString(string(raw), "")
	base, vault := filepath.Dir(abs), vaultRoot(filepath.Dir(abs))
	attachments := []Attachment{}
	attachmentIndexes := map[string]bool{}
	refs := map[string]Attachment{}
	widths := map[string]string{}
	canvasOriginals := map[string]Attachment{}
	var canvasErr error
	text = wikiEmbed.ReplaceAllStringFunc(text, func(m string) string {
		value := strings.TrimSpace(m[3 : len(m)-2])
		split := strings.SplitN(value, "|", 2)
		src := strings.TrimSpace(split[0])
		ext := strings.ToLower(filepath.Ext(src))
		if ext == ".canvas" {
			path := resolve(src, base, vault)
			if path == "" {
				canvasErr = fmt.Errorf("Canvas file not found: %s", src)
				return m
			}
			canvas, e := os.ReadFile(path)
			if e != nil {
				canvasErr = e
				return m
			}
			svg, e := renderCanvas(canvas)
			if e != nil {
				canvasErr = fmt.Errorf("Invalid canvas JSON in %s: %w", path, e)
				return m
			}
			name := strings.TrimSuffix(attachmentName(abs, src), filepath.Ext(src)) + ".svg"
			a := Attachment{Name: name, Data: svg}
			if !attachmentIndexes[a.Name] {
				attachments = append(attachments, a)
				attachmentIndexes[a.Name] = true
			}
			original := Attachment{Name: attachmentName(abs, src), Data: canvas, Path: path}
			if !attachmentIndexes[original.Name] {
				attachments = append(attachments, original)
				attachmentIndexes[original.Name] = true
			}
			token := "OPC_CANVAS_" + strconv.Itoa(len(refs))
			refs[token] = a
			canvasOriginals[token] = original
			if len(split) > 1 {
				if _, e := strconv.Atoi(strings.TrimSpace(split[1])); e == nil {
					widths[token] = strings.TrimSpace(split[1])
				}
			}
			return "![](" + token + ")"
		}
		if !imageExt[ext] {
			return m
		}
		token := "OPC_IMAGE_" + strconv.Itoa(len(refs))
		a := Attachment{Name: attachmentName(abs, src)}
		if path := resolve(src, base, vault); path != "" {
			a.Path = path
			a.Data, _ = os.ReadFile(path)
			if !attachmentIndexes[a.Name] {
				attachments = append(attachments, a)
				attachmentIndexes[a.Name] = true
			}
		}
		if a.Path != "" {
			refs[token] = a
		}
		if len(split) > 1 && strings.TrimSpace(split[1]) != "" {
			if _, e := strconv.Atoi(strings.TrimSpace(split[1])); e == nil {
				widths[token] = strings.TrimSpace(split[1])
			}
		}
		return "![](" + token + ")"
	})
	if canvasErr != nil {
		return Result{}, canvasErr
	}
	count := 0
	plantSource := map[int]string{}
	text = fence.ReplaceAllStringFunc(text, func(m string) string {
		sub := fence.FindStringSubmatch(m)
		source := strings.TrimPrefix(sub[2], "\r\n")
		source = strings.TrimPrefix(source, "\n")
		source = strings.TrimSuffix(source, "\r\n")
		source = strings.TrimSuffix(source, "\n")
		if strings.TrimSpace(source) == "" {
			return ""
		}
		count++
		plantSource[count] = source
		return "\n\nOPC_PLANT_" + strconv.Itoa(count) + "_\n\n"
	})
	text = tocFence.ReplaceAllString(text, "\n\nOPC_TOC_MACRO\n\n")
	body := renderMarkdown(text)
	taskItems := regexp.MustCompile(`(?s)<li>\[([ xX])\] (.*?)</li>`).FindAllStringSubmatch(body, -1)
	if len(taskItems) > 0 {
		id := 0
		body = regexp.MustCompile(`(?s)<ul>\s*((?:<li>\[[ xX]\] .*?</li>\s*)+)</ul>`).ReplaceAllStringFunc(body, func(list string) string {
			items := regexp.MustCompile(`(?s)<li>\[([ xX])\] (.*?)</li>`).FindAllStringSubmatch(list, -1)
			var b strings.Builder
			b.WriteString("<ac:task-list>")
			for _, item := range items {
				id++
				status := "incomplete"
				if strings.ToLower(item[1]) == "x" {
					status = "complete"
				}
				fmt.Fprintf(&b, "<ac:task><ac:task-id>%d</ac:task-id><ac:task-uuid>%s</ac:task-uuid><ac:task-status>%s</ac:task-status><ac:task-body>%s</ac:task-body></ac:task>", id, taskUUID(id), status, item[2])
			}
			b.WriteString("</ac:task-list>")
			return b.String()
		})
	}
	codeBlock := regexp.MustCompile(`(?s)<pre><code(?:\s+([^>]*))?>(.*?)</code></pre>`)
	body = codeBlock.ReplaceAllStringFunc(body, func(block string) string {
		m := codeBlock.FindStringSubmatch(block)
		lang, code := "", html.UnescapeString(m[2])
		class := regexp.MustCompile(`(?:^|\s)class="language-([^"]+)"`).FindStringSubmatch(m[1])
		if len(class) > 1 {
			lang = `<ac:parameter ac:name="language">` + html.EscapeString(class[1]) + `</ac:parameter>`
		}
		code = cdataSafe(code)
		return `<ac:structured-macro ac:name="code" ac:schema-version="1">` + lang + `<ac:plain-text-body><![CDATA[` + code + `]]></ac:plain-text-body></ac:structured-macro>`
	})
	for i := 1; i <= count; i++ {
		pat := regexp.MustCompile(`<p>OPC_PLANT_` + strconv.Itoa(i) + `_(.*?)</p>`)
		body = pat.ReplaceAllStringFunc(body, func(string) string {
			code := cdataSafe(plantSource[i])
			return `<ac:structured-macro ac:name="plantuml" ac:schema-version="1" ac:macro-id="` + taskUUID(0) + `"><ac:parameter ac:name="atlassian-macro-output-type">INLINE</ac:parameter><ac:plain-text-body><![CDATA[` + code + "\n" + `]]></ac:plain-text-body></ac:structured-macro>`
		})
	}
	body = strings.ReplaceAll(body, "<p>OPC_TOC_MACRO</p>", `<ac:structured-macro ac:name="toc" ac:schema-version="1" />`)
	body = markdownImage.ReplaceAllStringFunc(body, func(tag string) string {
		m := markdownImage.FindStringSubmatch(tag)
		src := m[1]
		if strings.HasPrefix(src, "http://") || strings.HasPrefix(src, "https://") || strings.HasPrefix(src, "data:") {
			return tag
		}
		a, ok := refs[src]
		if !ok {
			p := resolve(src, base, vault)
			if p == "" {
				return tag
			}
			data, e := os.ReadFile(p)
			if e != nil {
				return tag
			}
			a = Attachment{Name: attachmentName(abs, p), Data: data, Path: p}
			if !attachmentIndexes[a.Name] {
				attachments = append(attachments, a)
				attachmentIndexes[a.Name] = true
			}
		}
		width := ""
		if widths[src] != "" {
			width = ` ac:width="` + widths[src] + `"`
		}
		image := `<ac:image ac:height="auto"` + width + `><ri:attachment ri:filename="` + html.EscapeString(a.Name) + `"/></ac:image>`
		if original, ok := canvasOriginals[src]; ok {
			return image + "<br/><ac:link><ri:attachment ri:filename=\"" + html.EscapeString(original.Name) + "\"/><ac:plain-text-link-body><![CDATA[📎 Оригинальный .canvas]]></ac:plain-text-link-body></ac:link>"
		}
		return image
	})
	return Result{Body: body, Attachments: attachments, PlantUMLCount: count}, nil
}

// Minimal SVG conversion retains Canvas extents and text for practical simple boards.
func renderCanvas(raw []byte) ([]byte, error) {
	var data struct {
		Nodes []struct {
			ID    string  `json:"id"`
			Type  string  `json:"type"`
			Text  string  `json:"text"`
			Label string  `json:"label"`
			File  string  `json:"file"`
			URL   string  `json:"url"`
			X     float64 `json:"x"`
			Y     float64 `json:"y"`
			W     float64 `json:"width"`
			H     float64 `json:"height"`
			Color string  `json:"color"`
		} `json:"nodes"`
		Edges []struct {
			From     string `json:"fromNode"`
			To       string `json:"toNode"`
			FromSide string `json:"fromSide"`
			ToSide   string `json:"toSide"`
			Label    string `json:"label"`
		} `json:"edges"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, fmt.Errorf("invalid canvas JSON: %w", err)
	}
	var shape map[string]json.RawMessage
	if err := json.Unmarshal(raw, &shape); err != nil {
		return nil, err
	}
	nodesJSON, ok := shape["nodes"]
	if !ok {
		return nil, fmt.Errorf("expected a JSON object with a nodes list")
	}
	if !strings.HasPrefix(strings.TrimSpace(string(nodesJSON)), "[") {
		return nil, fmt.Errorf("expected nodes to be a list")
	}
	if edgesJSON, ok := shape["edges"]; ok {
		if !strings.HasPrefix(strings.TrimSpace(string(edgesJSON)), "[") {
			return nil, fmt.Errorf("expected edges to be a list")
		}
		var valid []json.RawMessage
		if err := json.Unmarshal(edgesJSON, &valid); err != nil {
			return nil, fmt.Errorf("expected edges to be a list")
		}
	}
	minX, minY, maxX, maxY := 0.0, 0.0, 0.0, 0.0
	if len(data.Nodes) > 0 {
		first := data.Nodes[0]
		minX, minY = first.X, first.Y
		maxX, maxY = first.X+math.Max(0, first.W), first.Y+math.Max(0, first.H)
	}
	for _, n := range data.Nodes {
		if n.X < minX {
			minX = n.X
		}
		if n.Y < minY {
			minY = n.Y
		}
		if n.X+math.Max(0, n.W) > maxX {
			maxX = n.X + math.Max(0, n.W)
		}
		if n.Y+math.Max(0, n.H) > maxY {
			maxY = n.Y + math.Max(0, n.H)
		}
	}
	byID := map[string]struct{ x, y, w, h float64 }{}
	for _, n := range data.Nodes {
		byID[n.ID] = struct{ x, y, w, h float64 }{n.X, n.Y, n.W, n.H}
		if n.Type == "group" && n.Label != "" {
			lines := strings.Split(n.Label, "\n")
			if top := n.Y - 10 - float64(len(lines)-1)*20; top < minY {
				minY = top
			}
		}
	}
	for _, e := range data.Edges {
		from, okFrom := byID[e.From]
		to, okTo := byID[e.To]
		if !okFrom || !okTo {
			continue
		}
		point := func(n struct{ x, y, w, h float64 }, side string) (float64, float64) {
			switch strings.ToLower(side) {
			case "top":
				return n.x + n.w/2, n.y
			case "right":
				return n.x + n.w, n.y + n.h/2
			case "bottom":
				return n.x + n.w/2, n.y + n.h
			case "left":
				return n.x, n.y + n.h/2
			default:
				return n.x + n.w/2, n.y + n.h/2
			}
		}
		x1, y1 := point(from, e.FromSide)
		x2, y2 := point(to, e.ToSide)
		dist := math.Hypot(x2-x1, y2-y1)
		cd := math.Max(24, math.Min(120, dist/2))
		direction := func(side string, fx, fy float64) (float64, float64) {
			switch strings.ToLower(side) {
			case "top":
				return 0, -1
			case "right":
				return 1, 0
			case "bottom":
				return 0, 1
			case "left":
				return -1, 0
			default:
				return fx, fy
			}
		}
		fx, fy := 0.0, 1.0
		if dist > 0 {
			fx, fy = (x2-x1)/dist, (y2-y1)/dist
		}
		fdx, fdy := direction(e.FromSide, fx, fy)
		tdx, tdy := direction(e.ToSide, fx, fy)
		for _, p := range [][2]float64{{x1, y1}, {x1 + fdx*cd, y1 + fdy*cd}, {x2 + tdx*cd, y2 + tdy*cd}, {x2, y2}} {
			minX, minY = math.Min(minX, p[0]), math.Min(minY, p[1])
			maxX, maxY = math.Max(maxX, p[0]), math.Max(maxY, p[1])
		}
		if e.Label != "" {
			offset := float64(len(strings.Split(e.Label, "\n"))-1) * 9
			cx := (x1 + x2) / 2
			cy := (y1+y2)/2 - 5
			minX, maxX = math.Min(minX, cx), math.Max(maxX, cx)
			minY, maxY = math.Min(minY, cy-offset), math.Max(maxY, cy+offset)
		}
	}
	w, h := maxX-minX+80, maxY-minY+80
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%g" height="%g" viewBox="%g %g %g %g"><defs><marker id="arrow" markerWidth="10" markerHeight="10" refX="9" refY="3" orient="auto" markerUnits="strokeWidth"><path d="M0,0 L0,6 L9,3 z" fill="#64748b"/></marker></defs><rect x="%g" y="%g" width="%g" height="%g" fill="#ffffff"/>`, w, h, minX-40, minY-40, w, h, minX-40, minY-40, w, h)
	// Groups form the background layer, followed by edges and then regular
	// nodes. Keep these passes separate to match the Canvas renderer's paint
	// order regardless of the order in the JSON node list.
	for _, n := range data.Nodes {
		if n.Type != "group" {
			continue
		}
		color := n.Color
		switch color {
		case "1":
			color = "#e93147"
		case "2":
			color = "#f49d37"
		case "3":
			color = "#e0de71"
		case "4":
			color = "#44cf6e"
		case "5":
			color = "#53dfdd"
		case "6":
			color = "#a882ff"
		}
		if !regexp.MustCompile(`^#[0-9a-fA-F]{3,8}$`).MatchString(color) {
			color = "#94a3b8"
		}
		fmt.Fprintf(&b, `<rect x="%g" y="%g" width="%g" height="%g" rx="12" fill="%s" fill-opacity="0.12" stroke="%s" stroke-width="2" stroke-dasharray="8 5"/>`, n.X, n.Y, n.W, n.H, color, color)
		if n.Label != "" {
			labelLines := strings.Split(n.Label, "\n")
			fmt.Fprintf(&b, `<text x="%g" y="%g" font-family="Arial, sans-serif" font-size="18" font-weight="bold" fill="%s">`, n.X+16, n.Y-10-float64(len(labelLines)-1)*20, color)
			for i, line := range labelLines {
				content := canvasMarkdownLines(line)
				renderedLine := ""
				if len(content) > 0 {
					renderedLine = canvasSVGLine(content[0])
				}
				fmt.Fprintf(&b, `<tspan x="%g" dy="%g">%s</tspan>`, n.X+16, map[bool]float64{true: 0, false: 20}[i == 0], renderedLine)
			}
			b.WriteString("</text>")
		}
	}
	for _, e := range data.Edges {
		from, okFrom := byID[e.From]
		to, okTo := byID[e.To]
		if !okFrom || !okTo {
			continue
		}
		point := func(n struct{ x, y, w, h float64 }, side string) (float64, float64) {
			switch strings.ToLower(side) {
			case "top":
				return n.x + n.w/2, n.y
			case "right":
				return n.x + n.w, n.y + n.h/2
			case "bottom":
				return n.x + n.w/2, n.y + n.h
			case "left":
				return n.x, n.y + n.h/2
			default:
				return n.x + n.w/2, n.y + n.h/2
			}
		}
		x1, y1 := point(from, e.FromSide)
		x2, y2 := point(to, e.ToSide)
		dx, dy := x2-x1, y2-y1
		dist := math.Hypot(dx, dy)
		fallbackX, fallbackY := 0.0, 1.0
		if dist > 0 {
			fallbackX, fallbackY = dx/dist, dy/dist
		}
		cd := math.Max(24, math.Min(120, dist/2))
		direction := func(side string) (float64, float64) {
			switch strings.ToLower(side) {
			case "top":
				return 0, -1
			case "right":
				return 1, 0
			case "bottom":
				return 0, 1
			case "left":
				return -1, 0
			default:
				return fallbackX, fallbackY
			}
		}
		fx, fy := direction(e.FromSide)
		tx, ty := direction(e.ToSide)
		fmt.Fprintf(&b, `<path d="M %g %g C %g %g %g %g %g %g" fill="none" stroke="#64748b" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" marker-end="url(#arrow)"/>`, x1, y1, x1+fx*cd, y1+fy*cd, x2+tx*cd, y2+ty*cd, x2, y2)
		if e.Label != "" {
			labelLines := strings.Split(e.Label, "\n")
			labelY := (y1+y2)/2 - 5 - float64(len(labelLines)-1)*9
			fmt.Fprintf(&b, `<text x="%g" y="%g" text-anchor="middle" font-family="Arial, sans-serif" font-size="14" fill="#334155" paint-order="stroke" stroke="#ffffff" stroke-width="5">`, (x1+x2)/2, labelY)
			for i, line := range labelLines {
				fmt.Fprintf(&b, `<tspan dy="%g">%s</tspan>`, map[bool]float64{true: 0, false: 18}[i == 0], html.EscapeString(line))
			}
			b.WriteString("</text>")
		}
	}
	for _, n := range data.Nodes {
		if n.Type == "group" {
			continue
		}
		label := n.Text
		if n.Type == "file" {
			label = filepath.Base(n.File)
		}
		if n.Type == "link" {
			label = n.URL
		}
		if label == "" {
			label = n.Label
		}
		if label == "" && n.File != "" {
			label = filepath.Base(n.File)
		}
		if label == "" {
			label = n.URL
		}
		color := n.Color
		switch color {
		case "1":
			color = "#e93147"
		case "2":
			color = "#f49d37"
		case "3":
			color = "#e0de71"
		case "4":
			color = "#44cf6e"
		case "5":
			color = "#53dfdd"
		case "6":
			color = "#a882ff"
		}
		if !regexp.MustCompile(`^#[0-9a-fA-F]{3,8}$`).MatchString(color) {
			color = "#64748b"
		}
		fmt.Fprintf(&b, `<rect x="%g" y="%g" width="%g" height="%g" rx="8" fill="#ffffff" stroke="%s" stroke-width="2"/>`, n.X, n.Y, n.W, n.H, color)
		textLines := canvasLines(label, n.W-24)
		lineHeight := 22.0
		firstY := n.Y + n.H/2 - float64(len(textLines)-1)*lineHeight/2
		codeSeen := false
		for i, line := range textLines {
			tx, anchor, preserve, size := n.X+n.W/2, "middle", "", "16"
			if line.code {
				tx, anchor, preserve, size = n.X+18, "start", ` xml:space="preserve"`, "14"
				if !codeSeen {
					fmt.Fprintf(&b, `<rect x="%g" y="%g" width="%g" height="%g" rx="4" fill="#f1f5f9"/>`, n.X+10, firstY+float64(i)*lineHeight-13, math.Max(0, n.W-20), lineHeight+6)
					codeSeen = true
				}
			} else {
				codeSeen = false
			}
			fmt.Fprintf(&b, `<text x="%g" y="%g" text-anchor="%s" dominant-baseline="middle"%s font-family="Arial, sans-serif" font-size="%s" fill="#1e293b">%s</text>`, tx, firstY+float64(i)*lineHeight, anchor, preserve, size, line.content)
		}
	}
	b.WriteString("</svg>")
	return []byte(b.String()), nil
}
