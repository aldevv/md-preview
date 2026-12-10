package render

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aldevv/md-preview/internal/render/pandoc"
)

func TestStripFrontmatter(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "with frontmatter",
			in:   "---\ntitle: t\n---\n# h\n",
			want: "# h\n",
		},
		{
			name: "no frontmatter",
			in:   "# h\nbody\n",
			want: "# h\nbody\n",
		},
		{
			name: "unclosed frontmatter",
			in:   "---\ntitle: t\nbody",
			want: "---\ntitle: t\nbody",
		},
		{
			name: "empty file",
			in:   "",
			want: "",
		},
		{
			name: "frontmatter at line 0 only",
			in:   "---\n---\n",
			want: "",
		},
		{
			name: "hr later in body is not stripped",
			in:   "# h\n\nbody\n\n---\n\nmore\n",
			want: "# h\n\nbody\n\n---\n\nmore\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := stripFrontmatter(tt.in)
			if got != tt.want {
				t.Errorf("stripFrontmatter()\n got: %q\nwant: %q", got, tt.want)
			}
		})
	}
}

func TestRenderHeadings(t *testing.T) {
	out := RenderBytes([]byte("# h1\n"))
	if !strings.Contains(out, "<h1") {
		t.Errorf("missing <h1 in output: %q", out)
	}
	if !strings.Contains(out, `data-line="1"`) {
		t.Errorf(`missing data-line="1" in output: %q`, out)
	}
}

func TestRenderParagraphLineNumbers(t *testing.T) {
	src := "first paragraph\n\nsecond paragraph\n"
	out := RenderBytes([]byte(src))
	if !strings.Contains(out, `data-line="1"`) {
		t.Errorf(`expected data-line="1" for first paragraph: %q`, out)
	}
	if !strings.Contains(out, `data-line="3"`) {
		t.Errorf(`expected data-line="3" for second paragraph: %q`, out)
	}
}

func TestRenderTable(t *testing.T) {
	src := "| A | B |\n| - | - |\n| 1 | 2 |\n"
	out := RenderBytes([]byte(src))
	if !strings.Contains(out, "<table") {
		t.Errorf("missing <table in output: %q", out)
	}
	if !strings.Contains(out, "data-line=") {
		t.Errorf("expected at least one data-line attribute on table: %q", out)
	}
}

func TestRenderTable_RowAndCellAnnotated(t *testing.T) {
	src := "| A | B |\n| - | - |\n| 1 | 2 |\n"
	out := RenderBytes([]byte(src))
	for _, want := range []string{"<th", "<td", "<tr"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in output: %q", want, out)
		}
	}
	count := strings.Count(out, "data-line=")
	if count < 5 {
		t.Errorf("expected data-line on table, header, row(s), cells (>=5); got %d in %q", count, out)
	}
}

func TestRenderListItems_EachItemAnnotated(t *testing.T) {
	src := "- one\n- two\n- three\n"
	out := RenderBytes([]byte(src))
	for _, want := range []string{`data-line="1"`, `data-line="2"`, `data-line="3"`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in list output: %q", want, out)
		}
	}
}

// Raw HTML in markdown is intentionally NOT rendered (see render.go
// WithUnsafe). These tests guard the security boundary.

func TestRenderHTMLBlock_RawHTMLOmitted(t *testing.T) {
	src := "para\n\n<details>\n<summary>x</summary>\nhi\n</details>\n"
	out := RenderBytes([]byte(src))
	if strings.Contains(out, "<details>") || strings.Contains(out, "<summary>") {
		t.Errorf("raw HTML should be omitted: %q", out)
	}
}

func TestRenderHTMLBlock_ScriptDropped(t *testing.T) {
	out := RenderBytes([]byte("para\n\n<script>window.evil=1</script>\n"))
	if strings.Contains(out, "<script") {
		t.Errorf("script tag must be stripped: %q", out)
	}
}

func TestRenderTaskList(t *testing.T) {
	src := "- [x] done\n- [ ] todo\n"
	out := RenderBytes([]byte(src))
	if !strings.Contains(out, "<input") {
		t.Errorf("missing <input in output: %q", out)
	}
	if !strings.Contains(out, `type="checkbox"`) {
		t.Errorf(`missing type="checkbox" in output: %q`, out)
	}
	if !strings.Contains(out, "checked") {
		t.Errorf("missing checked in output: %q", out)
	}
	if !strings.Contains(out, "data-line=") {
		t.Errorf("expected data-line on task list <li>: %q", out)
	}
}

func TestRenderLinkify(t *testing.T) {
	src := "Visit https://example.com today.\n"
	out := RenderBytes([]byte(src))
	if !strings.Contains(out, `<a href="https://example.com"`) {
		t.Errorf(`missing linkified anchor in output: %q`, out)
	}
}

func TestRenderFencedCode(t *testing.T) {
	src := "```go\npackage main\n```\n"
	out := RenderBytes([]byte(src))
	if !strings.Contains(out, `<code class="language-go"`) {
		t.Errorf("missing fenced code class in output: %q", out)
	}
	if !strings.Contains(out, `data-line="1"`) {
		t.Errorf(`expected data-line="1" on fenced code: %q`, out)
	}
}

// hideFromPath empties PATH and redirects the user cache to a temp
// dir for the duration of the test so the pandoc lookup miss path
// engages (emits a .pandoc-error div in fences, or returns ErrNotFound
// from RenderBody). XDG_CACHE_HOME wins over HOME on Linux; on macOS
// HOME drives os.UserCacheDir, so we set both.
func hideFromPath(t *testing.T) {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("PATH", "/nonexistent")
	t.Setenv("XDG_CACHE_HOME", tmp)
	t.Setenv("HOME", tmp)
	pandoc.ResetProbe()
}

func TestRenderFencedLatex_PandocRenders(t *testing.T) {
	if !pandoc.Available() {
		t.Skip("pandoc not on PATH")
	}
	src := "Prose.\n\n```latex\n\\textbf{bold}\n```\n"
	out := RenderBytes([]byte(src))
	if !strings.Contains(out, `class="pandoc-block"`) {
		t.Errorf("expected pandoc-block (pandoc-rendered), got: %q", out)
	}
	if !strings.Contains(out, `<strong>bold</strong>`) {
		t.Errorf("expected <strong>bold</strong> from pandoc, got: %q", out)
	}
}

func TestRenderFencedLatex_PandocMissingShowsError(t *testing.T) {
	hideFromPath(t)
	src := "Prose.\n\n```latex\n\\section{X}\n```\n"
	out := RenderBytes([]byte(src))
	if !strings.Contains(out, `class="pandoc-error"`) {
		t.Errorf("expected .pandoc-error in fence output, got: %q", out)
	}
	if !strings.Contains(out, "pandoc: not found") {
		t.Errorf("expected install hint in error message, got: %q", out)
	}
}

func TestRenderFencedNonLatex_StaysAsCodeBlock(t *testing.T) {
	src := "```python\nprint('hi')\n```\n"
	out := RenderBytes([]byte(src))
	if !strings.Contains(out, `class="language-python"`) {
		t.Errorf("non-latex fence should stay a code block, got: %q", out)
	}
	if strings.Contains(out, `class="pandoc-block"`) {
		t.Errorf("python fence got pandoc-routed, output: %q", out)
	}
}

func TestRenderBody_TexExtensionRequiresPandoc(t *testing.T) {
	hideFromPath(t)
	tmp := t.TempDir()
	path := tmp + "/sample.tex"
	if err := os.WriteFile(path, []byte(`\section{X}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := RenderBody(path)
	if err == nil {
		t.Fatalf("expected error for .tex without pandoc, got nil")
	}
	if !errors.Is(err, pandoc.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

func TestRenderFencedLatex_DataLinePreserved(t *testing.T) {
	if !pandoc.Available() {
		t.Skip("pandoc not on PATH")
	}
	src := "prose\n\n```latex\n\\section{X}\n```\n"
	out := RenderBytes([]byte(src))
	if !strings.Contains(out, `class="pandoc-block"`) {
		t.Fatalf("expected pandoc-block wrapper: %q", out)
	}
	if !strings.Contains(out, `data-line="3"`) {
		t.Errorf(`expected data-line="3" on pandoc-block, got: %q`, out)
	}
}

func TestRenderFencedTypst_PandocRenders(t *testing.T) {
	if !pandoc.Available() {
		t.Skip("pandoc not on PATH")
	}
	src := "prose\n\n```typst\n= Hello\n\n*bold* text\n```\n"
	out := RenderBytes([]byte(src))
	if !strings.Contains(out, `class="pandoc-block"`) {
		t.Errorf("expected pandoc-block wrapper for typst fence, got: %q", out)
	}
	if !strings.Contains(out, `<strong>bold</strong>`) {
		t.Errorf("expected <strong>bold</strong> from typst fence, got: %q", out)
	}
}

func TestRenderFencedMermaid_EmitsMermaidPre(t *testing.T) {
	src := "prose\n\n```mermaid\nflowchart TD\n  A-->B\n```\n"
	out := RenderBytes([]byte(src))
	if !strings.Contains(out, `<pre class="mermaid"`) {
		t.Errorf("expected pre.mermaid wrapper, got: %q", out)
	}
	if !strings.Contains(out, `flowchart TD`) {
		t.Errorf("expected raw mermaid source preserved, got: %q", out)
	}
	if !strings.Contains(out, `data-line="3"`) {
		t.Errorf(`expected data-line="3" on mermaid pre, got: %q`, out)
	}
}

func TestRenderMath_DelimitersPreserved(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []string
	}{
		{
			name: "inline-parens",
			src:  "prose \\(a^2 + b^2\\) prose\n",
			want: []string{`class="math-inline"`, `\(a^2 + b^2\)`},
		},
		{
			name: "block-brackets",
			src:  "\\[\n  e^{i\\pi} + 1 = 0\n\\]\n",
			want: []string{`class="math-display"`, `e^{i\pi}`, `\[`, `\]`},
		},
		{
			name: "block-dollars",
			src:  "$$\n\\int e^{-x^2}\\,dx = \\sqrt{\\pi}\n$$\n",
			want: []string{`class="math-display"`, `\sqrt{\pi}`, `\,dx`},
		},
		{
			name: "inline-dollars",
			src:  "prose $x^2$ prose\n",
			want: []string{`class="math-inline"`, `$x^2$`},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := RenderBytes([]byte(tc.src))
			for _, w := range tc.want {
				if !strings.Contains(out, w) {
					t.Errorf("math output missing %q\nout: %s", w, out)
				}
			}
		})
	}
}

func TestRenderHR(t *testing.T) {
	src := "para\n\n---\n\nmore\n"
	out := RenderBytes([]byte(src))
	if !strings.Contains(out, "<hr") {
		t.Errorf("missing <hr in output: %q", out)
	}
	if !strings.Contains(out, `data-line="3"`) {
		t.Errorf(`expected data-line="3" on hr: %q`, out)
	}
}

func TestRenderBlockquote(t *testing.T) {
	src := "> a quote\n"
	out := RenderBytes([]byte(src))
	if !strings.Contains(out, "<blockquote") {
		t.Errorf("missing <blockquote in output: %q", out)
	}
	if !strings.Contains(out, `data-line="1"`) {
		t.Errorf(`expected data-line="1" on blockquote: %q`, out)
	}
}

func TestRenderGitHubAlert(t *testing.T) {
	src := "> [!NOTE]\n> body text\n"
	out := RenderBytes([]byte(src))
	wants := []string{
		`<div class="markdown-alert markdown-alert-note"`,
		`<p class="markdown-alert-title">Note</p>`,
		"body text",
		`data-line="1"`,
	}
	for _, want := range wants {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in alert output: %q", want, out)
		}
	}
	if strings.Contains(out, "[!NOTE]") {
		t.Errorf("[!NOTE] header should be stripped: %q", out)
	}
	if strings.Contains(out, "<blockquote") {
		t.Errorf("alert must not render as <blockquote>: %q", out)
	}
}

func TestRenderGitHubAlert_AllKinds(t *testing.T) {
	for _, kind := range []string{"note", "tip", "important", "warning", "caution"} {
		src := "> [!" + strings.ToUpper(kind) + "]\n> body\n"
		out := RenderBytes([]byte(src))
		want := `markdown-alert-` + kind
		if !strings.Contains(out, want) {
			t.Errorf("kind %q: missing %q in output: %q", kind, want, out)
		}
	}
}

func TestRenderBlockquote_UnknownAlertType(t *testing.T) {
	src := "> [!FOO]\n> body\n"
	out := RenderBytes([]byte(src))
	if !strings.Contains(out, "<blockquote") {
		t.Errorf("unknown alert type should fall back to plain blockquote: %q", out)
	}
	if !strings.Contains(out, "[!FOO]") {
		t.Errorf("unknown alert tag should remain in body: %q", out)
	}
}

func samplePath(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	return filepath.Join(wd, "..", "..", "testdata", "sample.md")
}

func TestRenderBody_File(t *testing.T) {
	path := samplePath(t)
	body, err := RenderBody(path)
	if err != nil {
		t.Fatalf("RenderBody: %v", err)
	}

	wants := []string{
		"Sample Document",
		"<h1",
		"<table",
		`<code class="language-go"`,
		`type="checkbox"`,
		"<blockquote",
		"<hr",
		`<a href="https://example.com"`,
		"data-line=",
	}
	for _, want := range wants {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %q\nbody: %s", want, body)
		}
	}
}

func TestRenderBody_MmdFile(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "diagram.mmd")
	src := "flowchart TD\n    A-->B\n"
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	body, err := RenderBody(path)
	if err != nil {
		t.Fatalf("RenderBody: %v", err)
	}
	if !strings.Contains(body, `<pre class="mermaid"`) {
		t.Errorf("expected pre.mermaid wrapper, got: %q", body)
	}
	if !strings.Contains(body, "flowchart TD") || !strings.Contains(body, "A--&gt;B") {
		t.Errorf("expected escaped raw mermaid source preserved, got: %q", body)
	}
}

func TestRenderBody_MissingFile(t *testing.T) {
	body, err := RenderBody(filepath.Join(t.TempDir(), "does-not-exist.md"))
	if err == nil {
		t.Fatal("expected non-nil error for missing file")
	}
	if !strings.Contains(body, "Error reading file:") {
		t.Errorf("body missing error marker: %q", body)
	}
}
