package render

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aldevv/md-preview/internal/render/pandoc"
)

// writeMD writes a markdown file under dir and returns its absolute
// path.
func writeMD(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

func TestRenderStaticTree_FollowsMdLinks(t *testing.T) {
	root := t.TempDir()
	tmp := t.TempDir()
	a := writeMD(t, root, "a.md", "# A\n[b](b.md)\n[c](sub/c.md)\n")
	b := writeMD(t, root, "b.md", "# B\n[back](a.md)\n")
	c := writeMD(t, root, "sub/c.md", "# C\n[back](../a.md)\n")

	entry, err := RenderStaticTree(a, tmp, StaticTreeOptions{Theme: "dark"})
	if err != nil {
		t.Fatalf("RenderStaticTree: %v", err)
	}
	if entry != TmpHTMLPath(tmp, a) {
		t.Errorf("entry = %s, want %s", entry, TmpHTMLPath(tmp, a))
	}
	for _, src := range []string{a, b, c} {
		path := TmpHTMLPath(tmp, src)
		if _, err := os.Stat(path); err != nil {
			t.Errorf("expected pre-rendered file for %s at %s: %v", src, path, err)
		}
	}
	// Entry's HTML should reference b's and c's tmp paths.
	entryHTML, err := os.ReadFile(entry)
	if err != nil {
		t.Fatal(err)
	}
	for _, src := range []string{b, c} {
		wantHref := "file://" + TmpHTMLPath(tmp, src)
		if !strings.Contains(string(entryHTML), wantHref) {
			t.Errorf("entry HTML missing rewritten link to %s (%s)", src, wantHref)
		}
	}
}

func TestRenderStaticTree_FileTreeEmbedsRenderedMap(t *testing.T) {
	root := t.TempDir()
	tmp := t.TempDir()
	entry := writeMD(t, root, "index.md", "# Index\n[other](other.md)\n")
	writeMD(t, root, "other.md", "# Other\n")
	writeMD(t, root, "orphan.md", "# Orphan (no link from entry)\n")

	if _, err := RenderStaticTree(entry, tmp, StaticTreeOptions{Theme: "dark", FileTree: true}); err != nil {
		t.Fatalf("RenderStaticTree: %v", err)
	}
	got, err := os.ReadFile(TmpHTMLPath(tmp, entry))
	if err != nil {
		t.Fatal(err)
	}
	body := string(got)
	for _, want := range []string{
		"window.mdpStaticTree = ",
		`"index.md"`,
		`"other.md"`,
		`"orphan.md"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page missing %q", want)
		}
	}
}

func TestRenderStaticTree_FileTreeOn_PreRendersOrphans(t *testing.T) {
	root := t.TempDir()
	tmp := t.TempDir()
	entry := writeMD(t, root, "index.md", "# Index\n[other](other.md)\n")
	writeMD(t, root, "other.md", "# Other\n")
	orphan := writeMD(t, root, "orphan.md", "# Orphan\n")

	if _, err := RenderStaticTree(entry, tmp, StaticTreeOptions{Theme: "dark", FileTree: true}); err != nil {
		t.Fatalf("RenderStaticTree: %v", err)
	}
	if _, err := os.Stat(TmpHTMLPath(tmp, orphan)); err != nil {
		t.Errorf("FileTree=true should pre-render orphan files; missing %s: %v", TmpHTMLPath(tmp, orphan), err)
	}
}

func TestRenderStaticTree_FileTreeOff_NoEmbed(t *testing.T) {
	root := t.TempDir()
	tmp := t.TempDir()
	entry := writeMD(t, root, "index.md", "# Index\n")
	if _, err := RenderStaticTree(entry, tmp, StaticTreeOptions{Theme: "dark"}); err != nil {
		t.Fatalf("RenderStaticTree: %v", err)
	}
	got, _ := os.ReadFile(TmpHTMLPath(tmp, entry))
	if strings.Contains(string(got), "mdpStaticTree") {
		t.Errorf("FileTree=false should not embed mdpStaticTree")
	}
	if strings.Contains(string(got), `id="mdp-tree"`) {
		t.Errorf("FileTree=false should not include sidebar DOM")
	}
}

func TestRenderStaticTree_RewritesImgSrcsPerFile(t *testing.T) {
	root, _ := filepath.EvalSymlinks(t.TempDir())
	tmp := t.TempDir()
	entry := writeMD(t, root, "index.md", "![](pic.png)\n[sub](sub/page.md)\n")
	sibling := writeMD(t, root, "sub/page.md", "![](inner.png)\n")
	if err := os.WriteFile(filepath.Join(root, "pic.png"), []byte("p"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "sub", "inner.png"), []byte("p"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := RenderStaticTree(entry, tmp, StaticTreeOptions{Theme: "dark"}); err != nil {
		t.Fatalf("RenderStaticTree: %v", err)
	}

	entryHTML, _ := os.ReadFile(TmpHTMLPath(tmp, entry))
	wantEntry := FileURL(filepath.Join(root, "pic.png"))
	if !strings.Contains(string(entryHTML), `src="`+wantEntry+`"`) {
		t.Errorf("entry HTML missing %q\nbody=%s", wantEntry, entryHTML)
	}

	siblingHTML, _ := os.ReadFile(TmpHTMLPath(tmp, sibling))
	wantSibling := FileURL(filepath.Join(root, "sub", "inner.png"))
	if !strings.Contains(string(siblingHTML), `src="`+wantSibling+`"`) {
		t.Errorf("sibling HTML missing %q (resolved against sibling's dir)\nbody=%s", wantSibling, siblingHTML)
	}
}

func TestRenderStaticTree_OutOfTreeImgSrcLeftUntouched(t *testing.T) {
	root := t.TempDir()
	tmp := t.TempDir()
	entry := writeMD(t, root, "index.md", "![](/etc/passwd)\n")
	if _, err := RenderStaticTree(entry, tmp, StaticTreeOptions{Theme: "dark"}); err != nil {
		t.Fatalf("RenderStaticTree: %v", err)
	}
	got, _ := os.ReadFile(TmpHTMLPath(tmp, entry))
	if !strings.Contains(string(got), `src="/etc/passwd"`) {
		t.Errorf("expected unrewritten /etc/passwd src; body=%s", got)
	}
	if strings.Contains(string(got), "file:///etc/passwd") {
		t.Errorf("out-of-tree path was rewritten to file:// scheme; body=%s", got)
	}
}

func TestRenderStaticTree_OutOfTreeBecomesToast(t *testing.T) {
	root := t.TempDir()
	tmp := t.TempDir()
	a := writeMD(t, root, "a.md", "# A\n[escape](../passwd)\n")

	entry, err := RenderStaticTree(a, tmp, StaticTreeOptions{Theme: "dark"})
	if err != nil {
		t.Fatalf("RenderStaticTree: %v", err)
	}
	body, _ := os.ReadFile(entry)
	if !strings.Contains(string(body), "mdpStaticToast") {
		t.Errorf("out-of-tree href should be a toast sentinel, got: %s", body)
	}
	if !strings.Contains(string(body), url.QueryEscape("out of tree")) {
		t.Errorf("toast payload missing 'out of tree' reason: %s", body)
	}
}

func TestRenderStaticTree_MissingFileBecomesToast(t *testing.T) {
	root := t.TempDir()
	tmp := t.TempDir()
	a := writeMD(t, root, "a.md", "# A\n[gone](nope.md)\n")

	entry, err := RenderStaticTree(a, tmp, StaticTreeOptions{Theme: "dark"})
	if err != nil {
		t.Fatalf("RenderStaticTree: %v", err)
	}
	body, _ := os.ReadFile(entry)
	if !strings.Contains(string(body), url.QueryEscape("file not found")) {
		t.Errorf("missing-file href should toast 'file not found': %s", body)
	}
}

func TestRenderStaticTree_FollowsPandocLinks(t *testing.T) {
	if !pandoc.Available() {
		t.Skip("pandoc not on PATH")
	}
	root := t.TempDir()
	tmp := t.TempDir()
	a := writeMD(t, root, "a.md", "# A\n[paper](paper.tex)\n")
	paper := filepath.Join(root, "paper.tex")
	if err := os.WriteFile(paper, []byte(`\section{X}`), 0o600); err != nil {
		t.Fatal(err)
	}

	entry, err := RenderStaticTree(a, tmp, StaticTreeOptions{Theme: "dark"})
	if err != nil {
		t.Fatalf("RenderStaticTree: %v", err)
	}
	body, _ := os.ReadFile(entry)
	wantHref := "file://" + TmpHTMLPath(tmp, paper)
	if !strings.Contains(string(body), wantHref) {
		t.Errorf("entry HTML missing pandoc-link rewrite to %s, body=%s", wantHref, body)
	}
	if _, err := os.Stat(TmpHTMLPath(tmp, paper)); err != nil {
		t.Errorf("paper.tex should have been pre-rendered to %s: %v", TmpHTMLPath(tmp, paper), err)
	}
}

func TestRenderStaticTree_NonRenderablePassesThroughAsFileURL(t *testing.T) {
	root, _ := filepath.EvalSymlinks(t.TempDir())
	tmp := t.TempDir()
	a := writeMD(t, root, "a.md", "# A\n[image](logo.png)\n")
	if err := os.WriteFile(filepath.Join(root, "logo.png"), []byte("fake-png"), 0o600); err != nil {
		t.Fatal(err)
	}

	entry, err := RenderStaticTree(a, tmp, StaticTreeOptions{Theme: "dark"})
	if err != nil {
		t.Fatalf("RenderStaticTree: %v", err)
	}
	body, _ := os.ReadFile(entry)
	wantHref := "file://" + filepath.Join(root, "logo.png")
	if !strings.Contains(string(body), wantHref) {
		t.Errorf("non-renderable in-tree href should pass through as %s: %s", wantHref, body)
	}
}

func TestRenderStaticTree_PandocEntryToPandocLink(t *testing.T) {
	if !pandoc.Available() {
		t.Skip("pandoc not on PATH")
	}
	root := t.TempDir()
	tmp := t.TempDir()
	entry := filepath.Join(root, "paper.tex")
	chap := filepath.Join(root, "chap.tex")
	if err := os.WriteFile(entry, []byte(`\section{A}\href{chap.tex}{see chap}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(chap, []byte(`\section{B}`), 0o600); err != nil {
		t.Fatal(err)
	}

	entryHTML, err := RenderStaticTree(entry, tmp, StaticTreeOptions{Theme: "dark"})
	if err != nil {
		t.Fatalf("RenderStaticTree: %v", err)
	}
	body, _ := os.ReadFile(entryHTML)
	wantHref := "file://" + TmpHTMLPath(tmp, chap)
	if !strings.Contains(string(body), wantHref) {
		t.Errorf("entry HTML missing tex-to-tex link rewrite to %s, body=%s", wantHref, body)
	}
	if _, err := os.Stat(TmpHTMLPath(tmp, chap)); err != nil {
		t.Errorf("chap.tex should have been pre-rendered: %v", err)
	}
}

func TestRenderStaticTree_OutOfTreeTexBecomesToast(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	tmp := t.TempDir()
	a := writeMD(t, root, "a.md", "# A\n[escape](../"+filepath.Base(outside)+"/paper.tex)\n")
	if err := os.WriteFile(filepath.Join(outside, "paper.tex"), []byte(`\section{X}`), 0o600); err != nil {
		t.Fatal(err)
	}

	entry, err := RenderStaticTree(a, tmp, StaticTreeOptions{Theme: "dark"})
	if err != nil {
		t.Fatalf("RenderStaticTree: %v", err)
	}
	body, _ := os.ReadFile(entry)
	if !strings.Contains(string(body), url.QueryEscape("out of tree")) {
		t.Errorf("out-of-tree tex link should toast 'out of tree'; body=%s", body)
	}
}

func TestRenderStaticTree_MaxFilesCap(t *testing.T) {
	root := t.TempDir()
	tmp := t.TempDir()
	a := writeMD(t, root, "a.md", "# A\n[b](b.md)\n")
	b := writeMD(t, root, "b.md", "# B\n[c](c.md)\n")
	c := writeMD(t, root, "c.md", "# C\n")
	_ = b
	_ = c

	// MaxFiles=1 means only entry gets rendered; the link to b
	// should fall through to the cap-reached toast sentinel.
	entry, err := RenderStaticTree(a, tmp, StaticTreeOptions{Theme: "dark", MaxFiles: 1})
	if err != nil {
		t.Fatalf("RenderStaticTree: %v", err)
	}
	body, _ := os.ReadFile(entry)
	if !strings.Contains(string(body), url.QueryEscape("max files reached")) {
		t.Errorf("over-cap href should toast 'max files reached': %s", body)
	}
	if _, err := os.Stat(TmpHTMLPath(tmp, b)); err == nil {
		t.Errorf("b.md should NOT have been pre-rendered under cap=1")
	}
}

func TestRenderStaticTree_PandocBudget_StopsWalking(t *testing.T) {
	if !pandoc.Available() {
		t.Skip("pandoc not on PATH")
	}
	root := t.TempDir()
	tmp := t.TempDir()
	const siblings = 30
	const budget = 25
	var b strings.Builder
	b.WriteString("# entry\n")
	for i := 0; i < siblings; i++ {
		name := fmt.Sprintf("c%02d.tex", i)
		fmt.Fprintf(&b, "[c%d](%s)\n", i, name)
		if err := os.WriteFile(filepath.Join(root, name), []byte(`\section{X}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	entry := writeMD(t, root, "index.md", b.String())

	entryHTML, err := RenderStaticTree(entry, tmp, StaticTreeOptions{Theme: "dark", PandocBudget: budget})
	if err != nil {
		t.Fatalf("RenderStaticTree: %v", err)
	}
	rendered := 0
	for i := 0; i < siblings; i++ {
		src := filepath.Join(root, fmt.Sprintf("c%02d.tex", i))
		if _, err := os.Stat(TmpHTMLPath(tmp, src)); err == nil {
			rendered++
			if i >= budget {
				t.Errorf("c%02d.tex rendered but should be over budget", i)
			}
		} else if i < budget {
			t.Errorf("c%02d.tex should have been rendered: %v", i, err)
		}
	}
	if rendered != budget {
		t.Errorf("rendered count = %d, want %d", rendered, budget)
	}
	body, _ := os.ReadFile(entryHTML)
	if !strings.Contains(string(body), url.QueryEscape("max files reached")) {
		t.Errorf("over-budget href should toast 'max files reached'; body=%s", body)
	}
}

// Race-detector smoke test: 12 pandoc renders fan out through
// renderBatch in one wave; must come back with all bodies populated.
func TestRenderStaticTree_ParallelBatch_NoRace(t *testing.T) {
	if !pandoc.Available() {
		t.Skip("pandoc not on PATH")
	}
	root := t.TempDir()
	tmp := t.TempDir()
	const siblings = 12
	var b strings.Builder
	b.WriteString("# entry\n")
	for i := 0; i < siblings; i++ {
		name := fmt.Sprintf("chap%02d.tex", i)
		fmt.Fprintf(&b, "[c%d](%s)\n", i, name)
		if err := os.WriteFile(filepath.Join(root, name), []byte(`\section{X}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	entry := writeMD(t, root, "index.md", b.String())

	if _, err := RenderStaticTree(entry, tmp, StaticTreeOptions{Theme: "dark"}); err != nil {
		t.Fatalf("RenderStaticTree: %v", err)
	}
	for i := 0; i < siblings; i++ {
		src := filepath.Join(root, fmt.Sprintf("chap%02d.tex", i))
		if _, err := os.Stat(TmpHTMLPath(tmp, src)); err != nil {
			t.Errorf("chap%02d.tex should have been pre-rendered: %v", i, err)
		}
	}
}

func TestPandocParallelism_EnvOverrideClamps(t *testing.T) {
	cases := []struct {
		name    string
		env     string
		jobs    int
		wantMin int
		wantMax int
	}{
		{"empty falls back to default cap", "", 4, 1, 4},
		{"zero env ignored, falls back", "0", 4, 1, 4},
		{"negative env ignored, falls back", "-3", 4, 1, 4},
		{"garbage env ignored, falls back", "not-a-number", 4, 1, 4},
		{"override exceeds default cap", "16", 32, 16, 16},
		{"override capped by jobCount", "16", 4, 4, 4},
		{"jobCount zero returns zero", "8", 0, 0, 0},
		{"override of 1 honored", "1", 4, 1, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("MDP_PANDOC_PARALLELISM", tc.env)
			got := pandocParallelism(tc.jobs)
			if got < tc.wantMin || got > tc.wantMax {
				t.Errorf("pandocParallelism(%d) with env=%q = %d, want in [%d,%d]",
					tc.jobs, tc.env, got, tc.wantMin, tc.wantMax)
			}
			if tc.jobs > 0 && got < 1 {
				t.Errorf("pandocParallelism(%d) with env=%q = %d, want >= 1", tc.jobs, tc.env, got)
			}
		})
	}
}

// Out-of-tree symlink target inside the link graph must rewrite to a
// toast sentinel and never write the foreign body to a tmp HTML.
func TestRenderStaticTree_SymlinkEscapeBecomesToast(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	tmp := t.TempDir()

	secret := filepath.Join(outside, "passwd.md")
	if err := os.WriteFile(secret, []byte("# CLASSIFIED\nhunter2-secret-marker\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	a := writeMD(t, root, "a.md", "# A\n[escape](evil.md)\n")
	if err := os.Symlink(secret, filepath.Join(root, "evil.md")); err != nil {
		t.Skipf("symlink not supported: %v", err)
	}

	entry, err := RenderStaticTree(a, tmp, StaticTreeOptions{Theme: "dark"})
	if err != nil {
		t.Fatalf("RenderStaticTree: %v", err)
	}
	entryBody, _ := os.ReadFile(entry)
	if !strings.Contains(string(entryBody), "mdpStaticToast") {
		t.Errorf("symlink-escape href should be a toast sentinel; body=%s", entryBody)
	}
	if !strings.Contains(string(entryBody), url.QueryEscape("out of tree")) {
		t.Errorf("toast payload missing 'out of tree' reason: %s", entryBody)
	}

	tmpEntries, err := os.ReadDir(tmp)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range tmpEntries {
		data, err := os.ReadFile(filepath.Join(tmp, e.Name()))
		if err != nil {
			continue
		}
		if strings.Contains(string(data), "hunter2-secret-marker") {
			t.Errorf("tmp file %s leaked symlink-target contents", e.Name())
		}
	}
}

// A symlink that resolves to a sibling inside the tree is fine. The
// resolved path is what gets rendered, so a symlink alias does not
// produce a duplicate body.
func TestRenderStaticTree_SymlinkInsideTreeStillRendered(t *testing.T) {
	root := t.TempDir()
	tmp := t.TempDir()

	real := writeMD(t, root, "real.md", "# Real\n")
	if err := os.Symlink(real, filepath.Join(root, "link.md")); err != nil {
		t.Skipf("symlink not supported: %v", err)
	}
	a := writeMD(t, root, "a.md", "# A\n[via link](link.md)\n[via real](real.md)\n")

	if _, err := RenderStaticTree(a, tmp, StaticTreeOptions{Theme: "dark"}); err != nil {
		t.Fatalf("RenderStaticTree: %v", err)
	}

	realTmp := TmpHTMLPath(tmp, real)
	if _, err := os.Stat(realTmp); err != nil {
		t.Errorf("real.md should have been pre-rendered at %s: %v", realTmp, err)
	}
	linkTmp := TmpHTMLPath(tmp, filepath.Join(root, "link.md"))
	if linkTmp != realTmp {
		t.Errorf("TmpHTMLPath collapsed differently for symlink vs target: link=%s real=%s",
			linkTmp, realTmp)
	}
}

func TestRenderStaticTree_TexEntryLinksToMd(t *testing.T) {
	if !pandoc.Available() {
		t.Skip("pandoc not on PATH")
	}
	root := t.TempDir()
	tmp := t.TempDir()
	paper := filepath.Join(root, "paper.tex")
	if err := os.WriteFile(paper, []byte(`\section{A}\href{notes.md}{see notes}`), 0o600); err != nil {
		t.Fatal(err)
	}
	notes := writeMD(t, root, "notes.md", "# Notes\n")

	entryHTML, err := RenderStaticTree(paper, tmp, StaticTreeOptions{Theme: "dark"})
	if err != nil {
		t.Fatalf("RenderStaticTree: %v", err)
	}
	notesTmp := TmpHTMLPath(tmp, notes)
	if _, err := os.Stat(notesTmp); err != nil {
		t.Errorf("notes.md should have been pre-rendered at %s: %v", notesTmp, err)
	}
	body, _ := os.ReadFile(entryHTML)
	wantHref := "file://" + notesTmp
	if !strings.Contains(string(body), wantHref) {
		t.Errorf("entry HTML missing tex-to-md link rewrite to %s, body=%s", wantHref, body)
	}
}

// Pandoc unavailable on a sibling .tex link: entry markdown still
// renders, sibling tmp HTML contains an inline error body.
func TestRenderStaticTree_PartialFailureFallsThrough(t *testing.T) {
	hideFromPath(t)

	root := t.TempDir()
	tmp := t.TempDir()
	tex := filepath.Join(root, "broken.tex")
	if err := os.WriteFile(tex, []byte(`\section{X}`), 0o600); err != nil {
		t.Fatal(err)
	}
	a := writeMD(t, root, "a.md", "# A\n[broken](broken.tex)\n")

	entry, err := RenderStaticTree(a, tmp, StaticTreeOptions{Theme: "dark"})
	if err != nil {
		t.Fatalf("RenderStaticTree: %v", err)
	}
	if _, err := os.Stat(entry); err != nil {
		t.Fatalf("entry tmp missing: %v", err)
	}
	siblingTmp := TmpHTMLPath(tmp, tex)
	siblingBody, err := os.ReadFile(siblingTmp)
	if err != nil {
		t.Fatalf("sibling tmp missing: %v", err)
	}
	if !strings.Contains(string(siblingBody), "Error rendering") {
		t.Errorf("sibling tmp should contain inline 'Error rendering' body: %s", siblingBody)
	}
}

func TestRenderStaticTree_ExternalAndAnchorLinksUntouched(t *testing.T) {
	root := t.TempDir()
	tmp := t.TempDir()
	a := writeMD(t, root, "a.md", "# A\n[ext](https://example.com)\n[anchor](#foo)\n")

	entry, err := RenderStaticTree(a, tmp, StaticTreeOptions{Theme: "dark"})
	if err != nil {
		t.Fatalf("RenderStaticTree: %v", err)
	}
	body, _ := os.ReadFile(entry)
	if !strings.Contains(string(body), `href="https://example.com"`) {
		t.Errorf("external link should pass through unchanged: %s", body)
	}
	if !strings.Contains(string(body), `href="#foo"`) {
		t.Errorf("anchor link should pass through unchanged: %s", body)
	}
}
