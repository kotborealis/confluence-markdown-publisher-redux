package convert

import (
	"bytes"
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixturePath(parts ...string) string {
	all := append([]string{"..", "..", "tests", "fixtures"}, parts...)
	return filepath.Join(all...)
}

func attachmentBySuffix(t *testing.T, result Result, suffix string) Attachment {
	t.Helper()
	var found []Attachment
	for _, attachment := range result.Attachments {
		if strings.HasSuffix(attachment.Name, suffix) {
			found = append(found, attachment)
		}
	}
	if len(found) != 1 {
		t.Fatalf("attachment suffix %q matched %d of %#v", suffix, len(found), result.Attachments)
	}
	if !strings.HasPrefix(found[0].Name, "opc-") {
		t.Fatalf("attachment name is not namespaced: %q", found[0].Name)
	}
	return found[0]
}

func assertSVG(t *testing.T, data []byte, semantics ...string) string {
	t.Helper()
	decoder := xml.NewDecoder(bytes.NewReader(data))
	for {
		_, err := decoder.Token()
		if err == nil {
			continue
		}
		if err != io.EOF {
			t.Fatalf("invalid SVG XML: %v", err)
		}
		break
	}
	text := string(data)
	for _, want := range semantics {
		if !strings.Contains(text, want) {
			t.Errorf("SVG missing semantic %q:\n%s", want, text)
		}
	}
	return text
}

func TestConvertFullFeatureIntegrationFixture(t *testing.T) {
	note := fixturePath("integration", "full-feature.md")
	result, err := Convert(note)
	if err != nil {
		t.Fatal(err)
	}
	body := strings.ReplaceAll(result.Body, "\r\n", "\n")
	for _, want := range []string{
		"<h1>Integration heading</h1>",
		`ac:name="plantuml"`,
		"@startuml\nAlice -> Bob: ping\n@enduml",
		`ac:name="toc"`,
		`<ac:task-list>`,
		`ac:width="640"`,
		`ac:width="480"`,
		"📎 Оригинальный .canvas",
		`print(&quot;ordinary code remains code&quot;)`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("converted body missing %q:\n%s", want, result.Body)
		}
	}
	if strings.Contains(result.Body, "notify_watchers") || strings.Contains(result.Body, "title: Integration Sample") {
		t.Fatalf("frontmatter leaked into body: %s", result.Body)
	}
	if result.PlantUMLCount != 1 {
		t.Errorf("PlantUMLCount=%d, want 1", result.PlantUMLCount)
	}
	if got := len(result.Attachments); got != 3 {
		t.Fatalf("attachment count=%d, want image and generated/source Canvas attachments: %#v", got, result.Attachments)
	}
	image := attachmentBySuffix(t, result, "-diagram.png")
	expectedImage, err := os.ReadFile(fixturePath("integration", "diagram.png"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(image.Data, expectedImage) {
		t.Fatal("diagram attachment data differs from fixture")
	}
	canvas := attachmentBySuffix(t, result, "-board.canvas")
	expectedCanvas, err := os.ReadFile(fixturePath("integration", "board.canvas"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(canvas.Data, expectedCanvas) {
		t.Fatal("Canvas attachment data differs from fixture")
	}
	svg := attachmentBySuffix(t, result, "-board.svg")
	assertSVG(t, svg.Data, `>Canvas start</text>`, `>Canvas end</text>`, `marker-end="url(#arrow)"`, `>next</tspan>`)
}

func TestConvertTransitionParityFixtures(t *testing.T) {
	t.Run("nested-list", func(t *testing.T) {
		result, err := Convert(fixturePath("transition-parity", "nested-list.md"))
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Attachments) != 2 {
			t.Fatalf("attachment count=%d, want generated SVG and source Canvas: %#v", len(result.Attachments), result.Attachments)
		}
		canvas := attachmentBySuffix(t, result, "-nested-list.canvas")
		source, err := os.ReadFile(fixturePath("transition-parity", "nested-list.canvas"))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(canvas.Data, source) {
			t.Fatal("Canvas attachment data differs from fixture")
		}
		svg := attachmentBySuffix(t, result, "-nested-list.svg")
		assertSVG(t, svg.Data,
			">• First parent item</text>",
			">• Nested child item</text>",
			">  • Deeper child item</text>",
			">• Second parent with <tspan font-weight=\"bold\">bold</tspan>",
		)
	})

	t.Run("groups", func(t *testing.T) {
		result, err := Convert(fixturePath("transition-parity", "groups.md"))
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Attachments) != 2 {
			t.Fatalf("attachment count=%d, want generated SVG and source Canvas: %#v", len(result.Attachments), result.Attachments)
		}
		canvas := attachmentBySuffix(t, result, "-groups.canvas")
		source, err := os.ReadFile(fixturePath("transition-parity", "groups.canvas"))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(canvas.Data, source) {
			t.Fatal("Canvas attachment data differs from fixture")
		}
		svg := attachmentBySuffix(t, result, "-groups.svg")
		assertSVG(t, svg.Data,
			`fill="#94a3b8"`,
			`stroke-dasharray="8 5"`,
			`#44cf6e`,
			`<tspan x="16" dy="0">Default group</tspan>`,
			`<tspan x="276" dy="0">Colored group</tspan>`,
			`<path d="M `,
			`marker-end="url(#arrow)"`,
			`>Cross group</tspan>`,
		)
	})
}
