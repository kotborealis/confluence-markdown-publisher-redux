package convert

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func TestRenderMarkdownPreservesXHTMLBreak(t *testing.T) {
	body := renderMarkdown("first line\nsecond line")
	if !strings.Contains(body, "<br/>") {
		t.Fatalf("expected XHTML-style break tag in %q", body)
	}
	if strings.Contains(body, "<br>") {
		t.Fatalf("unexpected bare break tag in %q", body)
	}
}

func TestRenderMarkdownPreservesXHTMLVoidTags(t *testing.T) {
	body := renderMarkdown("---\n\n![alt](image.png)\n\n<hr />\n")
	if !strings.Contains(body, "<hr />") {
		t.Errorf("expected raw XHTML void tag in %q", body)
	}
	imageStart := strings.Index(body, "<img ")
	if imageStart < 0 {
		t.Fatalf("expected Markdown-generated image tag in %q", body)
	}
	imageEnd := strings.Index(body[imageStart:], ">")
	if imageEnd < 2 || body[imageStart+imageEnd-1] != '/' {
		t.Errorf("Markdown-generated image tag is not XHTML-closed: %q", body[imageStart:])
	}
}

func TestRenderMarkdownOmitsNestedListBoundaryNewline(t *testing.T) {
	body := renderMarkdown("- parent **bold**\n  - child\n")
	if strings.Contains(body, "\n<ul>") || !strings.Contains(body, "</strong><ul>\n<li>child") {
		t.Fatalf("nested list boundary retained a renderer newline: %q", body)
	}
}

func TestConvertMacrosFrontmatterTasksAndImage(t *testing.T) {
	dir := t.TempDir()
	note := filepath.Join(dir, "note.md")
	if err := os.WriteFile(filepath.Join(dir, "image.png"), []byte("png"), 0600); err != nil {
		t.Fatal(err)
	}
	content := "---\ntitle: hidden\n---\n# Visible\n\n![[image.png|640]]\n\n* [ ] todo\n\n```plantuml\nAlice -> Bob\n```\n\n```table-of-contents\n```\n"
	if err := os.WriteFile(note, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	result, err := Convert(note)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Visible", `ac:width="640"`, "ac:task-list", "ac:name=\"plantuml\"", `ac:name="toc"`} {
		if !strings.Contains(result.Body, want) {
			t.Errorf("body missing %q:\n%s", want, result.Body)
		}
	}
	if strings.Contains(result.Body, "hidden") {
		t.Fatal("frontmatter leaked")
	}
	if len(result.Attachments) != 1 || !strings.HasPrefix(result.Attachments[0].Name, "opc-") {
		t.Fatalf("attachments: %#v", result.Attachments)
	}
	if result.PlantUMLCount != 1 {
		t.Fatalf("PlantUMLCount=%d", result.PlantUMLCount)
	}
}

func TestConvertLeavesNonImageWikiEmbedAndExternalImage(t *testing.T) {
	dir := t.TempDir()
	note := filepath.Join(dir, "n.md")
	os.WriteFile(note, []byte("![[Other note]]\n\n![remote](https://example.test/a.png)\n"), 0600)
	r, err := Convert(note)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.Body, "![[Other note]]") || !strings.Contains(r.Body, `src="https://example.test/a.png"`) || len(r.Attachments) != 0 {
		t.Fatalf("%+v", r)
	}
}

func TestConvertGoldmarkMarkdownConstructs(t *testing.T) {
	note := filepath.Join(t.TempDir(), "markdown.md")
	source := "# Heading\n\n> quoted **text**\n\n| A | B |\n|---|---|\n| one | two |\n\n~~removed~~\n\n<a href=\"https://example.test\">raw</a>\n\nhttps://autolink.test\n\n[link](https://example.test/?a=1&b=2)\n"
	if err := os.WriteFile(note, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := Convert(note)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"<h1>Heading</h1>", "<blockquote>", "<strong>text</strong>",
		"<table>", "<th>A</th>", "<td>two</td>", "<del>removed</del>",
		`<a href="https://example.test">raw</a>`, `href="https://autolink.test"`,
		`href="https://example.test/?a=1&amp;b=2"`,
	} {
		if !strings.Contains(r.Body, want) {
			t.Errorf("body missing %q:\n%s", want, r.Body)
		}
	}
}

func TestConvertLanguageFenceAndDeduplicatedEmbed(t *testing.T) {
	dir := t.TempDir()
	note := filepath.Join(dir, "note.md")
	if err := os.WriteFile(filepath.Join(dir, "image.png"), []byte("png"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(note, []byte("![[image.png]]\n![[image.png|300]]\n\n```yaml\nkey: value\n```\n"), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := Convert(note)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Attachments) != 1 {
		t.Fatalf("expected one deduplicated attachment, got %d", len(r.Attachments))
	}
	for _, want := range []string{`ac:parameter ac:name="language">yaml`, `ac:width="300"`, "key: value"} {
		if !strings.Contains(r.Body, want) {
			t.Errorf("missing %q in %s", want, r.Body)
		}
	}
}

func TestConvertFencedCodePreservesOriginalSource(t *testing.T) {
	note := filepath.Join(t.TempDir(), "note.md")
	source := "```go\nprint(\"ordinary code remains code\")\nprint(\"&gt;\")\n```\n"
	if err := os.WriteFile(note, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}

	r, err := Convert(note)
	if err != nil {
		t.Fatal(err)
	}
	want := `<ac:plain-text-body><![CDATA[print("ordinary code remains code")
print("&gt;")
]]></ac:plain-text-body>`
	if !strings.Contains(r.Body, want) {
		t.Fatalf("code macro did not preserve exact fenced source:\n%s", r.Body)
	}
	for _, want := range []string{`print("ordinary code remains code")`, `print("&gt;")`} {
		if !strings.Contains(r.Body, want) {
			t.Fatalf("body missing original source %q:\n%s", want, r.Body)
		}
	}
	if strings.Contains(r.Body, `&amp;gt;`) || strings.Contains(r.Body, `&quot;`) {
		t.Fatalf("literal entity was unexpectedly escaped or unescaped twice:\n%s", r.Body)
	}
}

func TestConvertPlantUMLPreservesOperatorsAndQuotes(t *testing.T) {
	note := filepath.Join(t.TempDir(), "plantuml.md")
	source := "```plantuml\nRootfsDescription \"1\" *-- \"2..*\" RootfsPartition : partitions\n```\n"
	if err := os.WriteFile(note, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}

	r, err := Convert(note)
	if err != nil {
		t.Fatal(err)
	}
	want := `<ac:plain-text-body><![CDATA[RootfsDescription "1" *-- "2..*" RootfsPartition : partitions
]]></ac:plain-text-body>`
	if !strings.Contains(r.Body, want) {
		t.Fatalf("PlantUML macro did not preserve exact source:\n%s", r.Body)
	}
	if strings.Contains(r.Body, `<em>`) || strings.Contains(r.Body, `&quot;`) {
		t.Fatalf("PlantUML source was parsed as Markdown or HTML-escaped:\n%s", r.Body)
	}
}

func TestConvertFencedSourceSplitsCDATAEndSafely(t *testing.T) {
	for _, language := range []string{"text", "plantuml"} {
		t.Run(language, func(t *testing.T) {
			note := filepath.Join(t.TempDir(), "cdata.md")
			source := "```" + language + "\nleft ]]> right\n```\n"
			if err := os.WriteFile(note, []byte(source), 0600); err != nil {
				t.Fatal(err)
			}
			r, err := Convert(note)
			if err != nil {
				t.Fatal(err)
			}
			want := `left ]]]]><![CDATA[> right`
			if !strings.Contains(r.Body, want) {
				t.Fatalf("CDATA terminator was not safely split:\n%s", r.Body)
			}
		})
	}
}

func TestConvertPythonFencePreservesArrowInCDATA(t *testing.T) {
	note := filepath.Join(t.TempDir(), "note.md")
	source := "```python\ndef f() -> None:\n    ...\n```\n"
	if err := os.WriteFile(note, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}

	r, err := Convert(note)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.Body, `<ac:plain-text-body><![CDATA[def f() -> None:`) {
		t.Fatalf("Python source arrow missing from code macro CDATA:\n%s", r.Body)
	}
	if strings.Contains(r.Body, `-&gt;`) {
		t.Fatalf("HTML-escaped arrow leaked into code macro CDATA:\n%s", r.Body)
	}
}

func TestConvertPlantUMLFenceCapturesEntireBody(t *testing.T) {
	note := filepath.Join(t.TempDir(), "note.md")
	source := "```plantuml\n@startuml\nAlice -> Bob: ping\n@enduml\n```\n"
	if err := os.WriteFile(note, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}

	r, err := Convert(note)
	if err != nil {
		t.Fatal(err)
	}
	want := `<ac:plain-text-body><![CDATA[@startuml
Alice -> Bob: ping
@enduml
]]></ac:plain-text-body>`
	if !strings.Contains(r.Body, want) {
		t.Fatalf("PlantUML macro did not capture the complete fenced body:\n%s", r.Body)
	}
	if !strings.Contains(r.Body, `ac:macro-id="`) {
		t.Fatalf("PlantUML macro is missing its macro ID:\n%s", r.Body)
	}
	if strings.Contains(r.Body, "<p>Alice") || strings.Contains(r.Body, "<p>@enduml") {
		t.Fatalf("PlantUML lines leaked into ordinary paragraphs:\n%s", r.Body)
	}
}

func TestMissingCanvasReturnsError(t *testing.T) {
	note := filepath.Join(t.TempDir(), "note.md")
	if err := os.WriteFile(note, []byte("![[missing.canvas]]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Convert(note); err == nil || !strings.Contains(err.Error(), "Canvas file not found") {
		t.Fatalf("expected clear missing canvas error, got %v", err)
	}
}

func TestNestedMixedTaskListsPreserveTaskContent(t *testing.T) {
	note := filepath.Join(t.TempDir(), "tasks.md")
	source := "* [ ] parent [link](https://example.test)\n    1. [x] ordered child\n    2. regular child\n* [x] sibling\n"
	if err := os.WriteFile(note, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := Convert(note)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`<ac:task-status>incomplete</ac:task-status>`,
		`<ac:task-status>complete</ac:task-status>`,
		`<a href="https://example.test">link</a>`,
		`ordered child`,
		`<ol>`,
		`<ac:task-uuid>`,
	} {
		if !strings.Contains(r.Body, want) {
			t.Errorf("body missing %q:\n%s", want, r.Body)
		}
	}
	if strings.Contains(r.Body, "[ ]") || strings.Contains(r.Body, "[x]") {
		t.Fatalf("checkbox marker leaked: %s", r.Body)
	}
	if strings.Count(r.Body, "<ac:task>") != 3 {
		t.Fatalf("expected 3 task items:\n%s", r.Body)
	}
	if strings.Count(r.Body, "<ac:task-uuid>") != 3 || strings.Count(r.Body, "<ac:task-list>") != 2 {
		t.Fatalf("expected UUIDs and nested task lists while preserving parent content:\n%s", r.Body)
	}
	if !strings.Contains(r.Body, `<ac:task-body>parent <a href="https://example.test">link</a>`) {
		t.Fatalf("parent task content was lost:\n%s", r.Body)
	}
	for _, ordered := range []string{
		`<ac:task-body>parent `,
		`<ac:task-body>ordered child</ac:task-body>`,
		`<ac:task-body>sibling</ac:task-body>`,
	} {
		if !strings.Contains(r.Body, ordered) {
			t.Errorf("missing task body %q: %s", ordered, r.Body)
		}
	}
	idTags := regexp.MustCompile(`<ac:task-id>(\d+)</ac:task-id>`).FindAllStringSubmatch(r.Body, -1)
	if len(idTags) != 3 {
		t.Fatalf("expected three task IDs: %s", r.Body)
	}
	for i, match := range idTags {
		if match[1] != strconv.Itoa(i+1) {
			t.Fatalf("task IDs are not sequential in document order: %#v\n%s", idTags, r.Body)
		}
	}
}

func TestCanvasEmbedPreservesWidthAndLinksOriginal(t *testing.T) {
	dir := t.TempDir()
	note := filepath.Join(dir, "note.md")
	canvas := filepath.Join(dir, "board.canvas")
	if err := os.WriteFile(canvas, []byte(`{"nodes":[],"edges":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(note, []byte("![[board.canvas|480]]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := Convert(note)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.Body, `ac:width="480"`) || !strings.Contains(r.Body, "📎 Оригинальный .canvas") {
		t.Fatalf("canvas width or original attachment link missing:\n%s", r.Body)
	}
	if len(r.Attachments) != 2 {
		t.Fatalf("expected generated SVG and original canvas attachments, got %#v", r.Attachments)
	}
}

func TestCanvasMarkdownListsCodeAndLinks(t *testing.T) {
	raw := []byte("{\"nodes\":[{\"id\":\"n\",\"type\":\"text\",\"text\":\"See https://foo.test **bold** *italic* `code`\\n\\n- one\\n    - nested\\n```python\\nfor x in range(3):\\n    print(x)\\n```\",\"x\":0,\"y\":0,\"width\":300,\"height\":180}],\"edges\":[]}")
	svg, err := renderCanvas(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`href="https://foo.test"`, `font-weight="bold"`, `font-style="italic"`,
		`font-family="monospace"`, `>• one</text>`, `>  • nested</text>`,
		`fill="#f1f5f9"`, `xml:space="preserve"`, `>    print(x)</tspan>`,
	} {
		if !strings.Contains(string(svg), want) {
			t.Errorf("SVG missing %q:\n%s", want, svg)
		}
	}
	if strings.Count(string(svg), `href="https://foo.test"`) != 1 {
		t.Fatalf("bare URL produced duplicate links:\n%s", svg)
	}
}

func TestCanvasTextWrapsByWidthAndPreservesBreaksAndCode(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want []string
	}{
		{
			name: "wraps text",
			raw:  `{"nodes":[{"id":"n","type":"text","text":"Alpha beta gamma delta epsilon","x":0,"y":0,"width":88,"height":60}],"edges":[]}`,
			want: []string{`>Alpha </text>`, `>beta </text>`, `>gamma </text>`, `>delta </text>`, `>epsilon</text>`},
		},
		{
			name: "single newline creates a row break",
			raw:  `{"nodes":[{"id":"n","type":"text","text":"first visual line\nsecond visual line","x":0,"y":0,"width":200,"height":60}],"edges":[]}`,
			want: []string{`>first visual line</text>`, `>second visual line</text>`},
		},
		{
			name: "fenced code stays unwrapped",
			raw:  "{\"nodes\":[{\"id\":\"n\",\"type\":\"text\",\"text\":\"```text\\nabcdefghijklmnop\\n```\",\"x\":0,\"y\":0,\"width\":40,\"height\":60}],\"edges\":[]}",
			want: []string{`>abcdefghijklmnop</tspan>`},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svg, err := renderCanvas([]byte(tt.raw))
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range tt.want {
				if !strings.Contains(string(svg), want) {
					t.Errorf("SVG missing %q:\n%s", want, svg)
				}
			}
		})
	}
}

func TestCanvasTextWrapsSafelyWithSmallEffectiveWidth(t *testing.T) {
	for _, width := range []float64{-24, 0, 7} {
		lines := canvasLines("alpha beta", width)
		if got, want := len(lines), 2; got != want {
			t.Errorf("canvasLines(%q, %g) returned %d rows, want %d", "alpha beta", width, got, want)
		}
		if len(lines) == 2 && (lines[0].content != "alpha " || lines[1].content != "beta") {
			t.Errorf("canvasLines(%q, %g) rows = %q, %q; want %q, %q", "alpha beta", width, lines[0].content, lines[1].content, "alpha ", "beta")
		}
	}
}

func TestCanvasMultilineLabelsAndBoundsIncludeEdges(t *testing.T) {
	raw := []byte(`{"nodes":[{"id":"g","type":"group","label":"First line\nSecond line","x":0,"y":0,"width":200,"height":100},{"id":"a","type":"text","x":100,"y":0,"width":50,"height":50},{"id":"b","type":"text","x":100,"y":300,"width":50,"height":50}],"edges":[{"fromNode":"a","fromSide":"top","toNode":"b","toSide":"top","label":"First\nSecond"}]}`)
	svg, err := renderCanvas(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`<tspan x="16" dy="0">First line</tspan>`,
		`<tspan x="16" dy="20">Second line</tspan>`,
		`viewBox="-40 -160 280 550"`,
		`dy="0">First</tspan>`, `dy="18">Second</tspan>`,
	} {
		if !strings.Contains(string(svg), want) {
			t.Errorf("SVG missing %q:\n%s", want, svg)
		}
	}
	groupSVG, err := renderCanvas([]byte(`{"nodes":[{"id":"g","type":"group","label":"First line\nSecond line","x":0,"y":0,"width":200,"height":100}],"edges":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(groupSVG), `viewBox="-40 -70 280 210"`) {
		t.Fatalf("group label did not affect viewBox:\n%s", groupSVG)
	}
	edgeSVG, err := renderCanvas([]byte(`{"nodes":[{"id":"a","type":"text","x":100,"y":0,"width":50,"height":50},{"id":"b","type":"text","x":100,"y":300,"width":50,"height":50}],"edges":[{"fromNode":"a","fromSide":"top","toNode":"b","toSide":"top"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(edgeSVG), `viewBox="60 -160 130 550"`) {
		t.Fatalf("edge control points did not affect viewBox:\n%s", edgeSVG)
	}
}

func TestCanvasMarkdownLinkIsNotDoubleWrapped(t *testing.T) {
	svg, err := renderCanvas([]byte(`{"nodes":[{"id":"n","type":"text","text":"[label](https://example.test)","x":0,"y":0,"width":100,"height":40}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(svg), `href="https://example.test"`) != 1 ||
		!strings.Contains(string(svg), `>label</tspan></a>`) {
		t.Fatalf("Markdown link rendered incorrectly: %s", svg)
	}
}

func TestCanvasRejectsMalformedCollections(t *testing.T) {
	for _, raw := range []string{`{"nodes":null}`, `{"nodes":[],"edges":null}`, `{"nodes":{}}`} {
		if _, err := renderCanvas([]byte(raw)); err == nil {
			t.Errorf("expected malformed Canvas to fail: %s", raw)
		}
	}
}

func TestCanvasRendersEdgesGroupsColorsAndLabels(t *testing.T) {
	raw := []byte(`{"nodes":[{"id":"g","type":"group","label":"Group","x":0,"y":0,"width":200,"height":100,"color":"4"},{"id":"a","type":"text","text":"A","x":10,"y":20,"width":80,"height":40,"color":"1"},{"id":"b","type":"file","file":"folder/report.md","x":180,"y":20,"width":100,"height":40}],"edges":[{"fromNode":"a","fromSide":"right","toNode":"b","toSide":"left","label":"next"}]}`)
	svg, err := renderCanvas(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`stroke-dasharray="8 5"`, `#44cf6e`, `#e93147`, `d="M 90 40 C`, `marker-end="url(#arrow)"`, `>next</tspan>`, `>report.md</text>`} {
		if !strings.Contains(string(svg), want) {
			t.Errorf("SVG missing %q:\n%s", want, svg)
		}
	}
}

func TestCanvasDrawOrderAndDefaultGroupColor(t *testing.T) {
	raw := []byte(`{"nodes":[{"id":"a","type":"text","text":"Node","x":10,"y":20,"width":80,"height":40},{"id":"g","type":"group","label":"Group","x":0,"y":0,"width":200,"height":100},{"id":"b","type":"text","text":"Other","x":180,"y":20,"width":100,"height":40}],"edges":[{"fromNode":"a","fromSide":"right","toNode":"b","toSide":"left"}]}`)
	svg, err := renderCanvas(raw)
	if err != nil {
		t.Fatal(err)
	}
	output := string(svg)
	group := strings.Index(output, `rx="12" fill="#94a3b8"`)
	edge := strings.Index(output, `<path d="M 90 40 C`)
	node := strings.Index(output, `rx="8" fill="#ffffff"`)
	if group < 0 || edge < 0 || node < 0 {
		t.Fatalf("missing expected group, edge, or node elements:\n%s", output)
	}
	if !(group < edge && edge < node) {
		t.Fatalf("Canvas elements are not drawn group-edge-node: group=%d edge=%d node=%d", group, edge, node)
	}
}

func TestCanvasListItemDropsSourceTrailingSpace(t *testing.T) {
	svg, err := renderCanvas([]byte(`{"nodes":[{"id":"n","type":"text","text":"- item \n\nTail","x":0,"y":0,"width":200,"height":80}],"edges":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(svg), `>• item </text>`) {
		t.Fatalf("list item retained source trailing whitespace: %s", svg)
	}
	if !strings.Contains(string(svg), `>• item</text>`) || !strings.Contains(string(svg), `>Tail</text>`) {
		t.Fatalf("list or inline tail text was lost: %s", svg)
	}
}

func TestCanvasMarkdownLinksAndEmphasisRenderAsSVGMarkup(t *testing.T) {
	raw := []byte(`{"nodes":[{"id":"a","type":"text","text":"See https://foo.test **bold** *italic* ` + "`code`" + ` and [label](https://link.test)","x":0,"y":0,"width":200,"height":60}],"edges":[]}`)
	svg, err := renderCanvas(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`href="https://foo.test"`, `font-weight="bold"`, `font-style="italic"`, `font-family="monospace"`, `href="https://link.test"`} {
		if !strings.Contains(string(svg), want) {
			t.Errorf("SVG missing %q:\n%s", want, svg)
		}
	}
}

func TestCanvasMarkdownRendersBlockAndInlineSemantics(t *testing.T) {
	raw := []byte("{\"nodes\":[{\"id\":\"n\",\"type\":\"text\",\"text\":\"# Heading\\n\\n> quoted **bold**\\n\\n- first\\n    - nested\\n\\n1. ordered\\n\\n```go\\nfmt.Println(\\\"hi\\\")\\n```\\n\\n<div><p>HTML <em>italic</em> <a href=\\\"https://html.test\\\">link</a></p><blockquote>inside</blockquote><ul><li>HTML item</li></ul></div>\",\"x\":0,\"y\":0,\"width\":360,\"height\":240}],\"edges\":[]}")
	svg, err := renderCanvas(raw)
	if err != nil {
		t.Fatal(err)
	}
	output := string(svg)
	for _, semantic := range []string{
		`font-weight="bold"`, `>Heading</tspan>`, `>quoted `, `>• first`,
		`>  • nested`, `>1. ordered`, `font-family="monospace"`,
		`font-size="14"`, `xml:space="preserve"`, `font-style="italic"`,
		`href="https://html.test"`, `>• HTML item`,
	} {
		if !strings.Contains(output, semantic) {
			t.Errorf("Canvas SVG missing rendered semantic %q:\n%s", semantic, output)
		}
	}
	if strings.Contains(output, `href="%5B`) || strings.Count(output, `href="https://html.test"`) != 1 {
		t.Fatalf("raw HTML anchor was not preserved semantically:\n%s", output)
	}
}

func TestCanvasShallowListIndentIsTopLevel(t *testing.T) {
	raw := []byte(`{"nodes":[{"id":"n","type":"text","text":"- first\n  - sibling\n    - nested","x":0,"y":0,"width":300,"height":80}],"edges":[]}`)
	svg, err := renderCanvas(raw)
	if err != nil {
		t.Fatal(err)
	}
	output := string(svg)
	for _, want := range []string{`>• first</text>`, `>• sibling</text>`, `>  • nested</text>`} {
		if !strings.Contains(output, want) {
			t.Errorf("SVG missing list rendering %q:\n%s", want, output)
		}
	}
}

func TestImageResolutionAndUnresolvedEmbedSemantics(t *testing.T) {
	root := t.TempDir()
	vault := filepath.Join(root, "vault")
	notes := filepath.Join(vault, "notes")
	assets := filepath.Join(vault, "assets")
	for _, dir := range []string{notes, assets, filepath.Join(vault, ".obsidian")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	note := filepath.Join(notes, "n.md")
	if err := os.WriteFile(filepath.Join(assets, "image.png"), []byte("vault-image"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(note, []byte("![[image.png]]\n\n![[missing.png|not-a-width]]"), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := Convert(note)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Attachments) != 1 || string(r.Attachments[0].Data) != "vault-image" {
		t.Fatalf("attachments: %#v", r.Attachments)
	}
	if !strings.HasPrefix(r.Attachments[0].Name, "opc-") || !strings.HasSuffix(r.Attachments[0].Name, "-image.png") {
		t.Fatalf("attachment name: %q", r.Attachments[0].Name)
	}
	if !strings.Contains(r.Body, "<img") || strings.Contains(r.Body, `ac:width="`) {
		t.Fatalf("unresolved embed changed unexpectedly: %s", r.Body)
	}
}
