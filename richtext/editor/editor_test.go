package editor_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"html"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/fletchhq/sight"
	"github.com/fletchhq/sight/richtext"
	"github.com/fletchhq/sight/richtext/editor"
)

var (
	markdown = richtext.MustNew(richtext.Markdown,
		richtext.WithClasses(richtext.Classes{richtext.P: "post-p", richtext.Img: "post-img"}),
		richtext.WithImages(richtext.Images{Hosts: []string{"cdn.example.com"}, Lazy: true}))
	htmlMode = richtext.MustNew(richtext.HTML, richtext.WithHeadings(2, 3))
	images   = sight.Upload{Prefix: "posts", MaxBytes: 1 << 20}
)

func render(t *testing.T, e *editor.Editor, in sight.WidgetInput) string {
	t.Helper()
	if err := e.Err(); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := e.Input(context.Background(), in).Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestEmbeddedFilesMatchTheManifest(t *testing.T) {
	var m struct {
		Files map[string]struct {
			Bytes  int    `json:"bytes"`
			SHA256 string `json:"sha256"`
		} `json:"files"`
	}
	b, err := os.ReadFile("dist/MANIFEST.json")
	if err != nil || json.Unmarshal(b, &m) != nil {
		t.Fatalf("MANIFEST.json: %v", err)
	}
	for _, a := range editor.New(markdown).Assets() {
		name := map[sight.AssetKind]string{sight.AssetScript: "sight-richtext.min.js", sight.AssetStyle: "sight-richtext.min.css", sight.AssetSprite: "icons.svg"}[a.Kind]
		sum := sha256.Sum256(a.Body)
		if got := hex.EncodeToString(sum[:]); got != m.Files[name].SHA256 {
			t.Errorf("%s: sha256 %s, manifest %s; rebuild dist", name, got, m.Files[name].SHA256)
		}
	}
}

func TestBundleStaysInBudgetAndCSPClean(t *testing.T) {
	for _, a := range editor.New(markdown).Assets() {
		var gz bytes.Buffer
		w := gzip.NewWriter(&gz)
		_, _ = w.Write(a.Body)
		_ = w.Close()
		switch a.Kind {
		case sight.AssetScript:
			if gz.Len() > 125_000 {
				t.Errorf("script is %d bytes gzipped, budget 125000", gz.Len())
			}
			for _, bad := range []string{"eval(", "new Function", `setAttribute("style"`, "<style", "unsafe-eval"} {
				if bytes.Contains(a.Body, []byte(bad)) {
					t.Errorf("script contains %q", bad)
				}
			}
		case sight.AssetStyle:
			if gz.Len() > 8_000 {
				t.Errorf("stylesheet is %d bytes gzipped, budget 8000", gz.Len())
			}
			if vars := regexp.MustCompile(`var\(--([a-z0-9-]+)`).FindAllSubmatch(a.Body, -1); len(vars) == 0 {
				t.Error("stylesheet uses no tokens")
			} else {
				for _, v := range vars {
					if !strings.HasPrefix(string(v[1]), "admin-") {
						t.Errorf("stylesheet uses --%s; only --admin-* tokens are allowed", v[1])
					}
				}
			}
		}
	}
}

func TestDefinitionErrors(t *testing.T) {
	cases := map[string]struct {
		e    *editor.Editor
		want string
	}{
		"nil renderer":       {editor.New(nil), "nil renderer"},
		"unknown tool":       {editor.New(markdown, editor.Toolbar(editor.G("sparkle"))), `unknown toolbar tool "sparkle"`},
		"no trailing slash":  {editor.New(markdown, editor.InlineImages(images, "/media")), "must end in /"},
		"host not allowed":   {editor.New(markdown, editor.InlineImages(images, "https://evil.example/")), `"evil.example" is not in the renderer's Images.Hosts`},
		"protocol-relative":  {editor.New(markdown, editor.InlineImages(images, "//cdn.example.com/")), "must be a path"},
		"script scheme":      {editor.New(markdown, editor.InlineImages(images, "javascript:alert(1)/")), "must be a path"},
		"svg accepted":       {editor.New(markdown, editor.InlineImages(sight.Upload{MaxBytes: 1, Accept: []string{"image/svg+xml"}}, "/m/")), `accepts "image/svg+xml"`},
		"renderer no images": {editor.New(htmlMode0(), editor.InlineImages(images, "/m/")), "needs a renderer with the image feature"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if err := tc.e.Err(); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Err() = %v, want %q", err, tc.want)
			}
		})
	}
	for _, base := range []string{"/media/", "https://cdn.example.com/u/"} {
		if err := editor.New(markdown, editor.InlineImages(images, base)).Err(); err != nil {
			t.Errorf("media base %s: %v", base, err)
		}
	}
}

func htmlMode0() *richtext.Renderer {
	return richtext.MustNew(richtext.HTML, richtext.WithFeatures(richtext.Bold, richtext.Link))
}

func TestInputRendersTheShell(t *testing.T) {
	e := editor.New(markdown, editor.Full, editor.InlineImages(images, "/media/"))
	out := render(t, e, sight.WidgetInput{Name: "body", ID: "f-body", Value: "**hi** <x>", Placeholder: "Write…", LabelID: "f-body-label", DescribedBy: "f-body-help", MaxLen: 20000})
	for _, want := range []string{
		`id="f-body" data-f-ignore x-data="sightRichText" data-field="body"`,
		`data-value="**hi** &lt;x&gt;"`, `data-labelledby="f-body-label"`, `data-describedby="f-body-help"`, `data-max="20000"`,
		`<div class="rte-bar" role="toolbar" aria-label="Formatting"`,
		`data-cmd="bold" aria-pressed="false" aria-keyshortcuts="Control+B"`,
		`<textarea class="rte-value" hidden tabindex="-1" aria-hidden="true" name="body"></textarea>`,
		`data-view="source"`, `rte-link-pop"`, `rte-img-pop"`, `class="rte-tbar"`,
		`<span class="rte-n">0</span> / 20,000`, "Output: Markdown (GFM)",
		`accept="image/jpeg,image/png,image/webp,image/gif"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("input lacks %s", want)
		}
	}
	if strings.Contains(out, `data-cmd="underline"`) {
		t.Error("a Markdown editor offers underline")
	}
	if strings.Contains(out, "style=") {
		t.Error("the shell has a style attribute")
	}
	var cfg struct {
		Mode   string
		Editor struct {
			Source, Uploads bool
			Accept          []string
		}
	}
	if err := json.Unmarshal([]byte(html.UnescapeString(regexp.MustCompile(`data-config="([^"]*)"`).FindStringSubmatch(out)[1])), &cfg); err != nil ||
		cfg.Mode != "markdown" || !cfg.Editor.Source || !cfg.Editor.Uploads || len(cfg.Editor.Accept) != 4 {
		t.Fatalf("data-config = %+v %v", cfg, err)
	}

	ro := render(t, e, sight.WidgetInput{Name: "body", ID: "f-body", Value: "x", ReadOnly: true})
	for _, bad := range []string{"rte-bar", `name="body"`, "rte-pop", "rte-tbar"} {
		if strings.Contains(ro, bad) {
			t.Errorf("the read-only shell has %s", bad)
		}
	}
	if !strings.Contains(ro, "rte rte-h-md rte-ro") || !strings.Contains(ro, "data-readonly") {
		t.Error("the read-only shell is not marked read-only")
	}

	compact := render(t, editor.New(htmlMode, editor.Compact), sight.WidgetInput{Name: "b", ID: "f-b"})
	if strings.Contains(compact, "rte-block") || strings.Contains(compact, "data-view") || strings.Contains(compact, "rte-foot") {
		t.Error("the compact toolbar has a block select, the source toggle, or a footer")
	}
	if html := render(t, editor.New(htmlMode, editor.Full), sight.WidgetInput{Name: "b", ID: "f-b"}); !strings.Contains(html, `data-cmd="underline"`) || !strings.Contains(html, `<option value="2">Heading 2</option><option value="3">Heading 3</option></select>`) {
		t.Error("the HTML editor lacks underline or the configured headings")
	}
}

func TestCleanStoresCanonicalHTML(t *testing.T) {
	e := editor.New(htmlMode)
	got, err := e.Clean(context.Background(), `<p onclick="x()" style="color:red" class="evil">Hi <b>there</b><script>alert(1)</script></p><img src="javascript:alert(1)">`)
	if err != nil {
		t.Fatal(err)
	}
	if got != `<p>Hi <strong>there</strong></p>` {
		t.Fatalf("Clean = %q", got)
	}
	if _, err := e.Clean(context.Background(), strings.Repeat("a", richtext.DefaultMaxBytes+1)); err == nil || !strings.HasPrefix(err.Error(), "is too large to save") {
		t.Fatalf("an oversize value: %v", err)
	}
	if e.Text("<p>a <em>b</em></p>") != "a b" {
		t.Fatalf("Text = %q", e.Text("<p>a <em>b</em></p>"))
	}
}

func TestUploadKeysAndCSP(t *testing.T) {
	e := editor.New(markdown, editor.InlineImages(images, "https://cdn.example.com/u/"))
	md := "![a](https://cdn.example.com/u/posts/2026/12/aa.png) ![b](https://evil.example/u/posts/2026/12/bb.png)\n\n" +
		"![c](https://cdn.example.com/u/other/2026/12/cc.png) ![a again](https://cdn.example.com/u/posts/2026/12/aa.png) ![d](https://cdn.example.com/u/posts/../x.png)"
	if got := e.UploadKeys(md); len(got) != 1 || got[0] != "posts/2026/12/aa.png" {
		t.Fatalf("UploadKeys = %q, want only the key under the media base and prefix", got)
	}
	if out, _ := markdown.RenderString(md); strings.Contains(out, "evil.example") {
		t.Fatalf("Render kept an image from a foreign host: %s", out)
	}
	if got := e.CSPSources()["img-src"]; len(got) != 1 || got[0] != "https://cdn.example.com" {
		t.Fatalf("CSPSources = %q", got)
	}
	rel := editor.New(htmlMode1(), editor.InlineImages(images, "/media/"))
	if got := rel.UploadKeys(`<p><img src="/media/posts/2026/12/aa.png" alt="a"><img src="data:image/png;base64,AAAA" alt="b"></p>`); len(got) != 1 || got[0] != "posts/2026/12/aa.png" {
		t.Fatalf("HTML UploadKeys = %q", got)
	}
	if rel.CSPSources() != nil {
		t.Fatal("a relative media base asks for CSP sources")
	}
}

func htmlMode1() *richtext.Renderer { return richtext.MustNew(richtext.HTML) }
