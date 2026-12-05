package richtext_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/fletchhq/sight/richtext"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func mustRender(t *testing.T, r *richtext.Renderer, src string) string {
	t.Helper()
	out, err := r.RenderString(src)
	if err != nil {
		t.Fatalf("RenderString(%q): %v", src, err)
	}
	assertSafe(t, out)
	return out
}

func mustClean(t *testing.T, r *richtext.Renderer, src string) string {
	t.Helper()
	out, err := r.Clean(src)
	if err != nil {
		t.Fatalf("Clean(%q): %v", src, err)
	}
	return out
}

func TestMarkdownRenderGolden(t *testing.T) {
	r := richtext.MustNew(richtext.Markdown)
	tests := []struct{ name, src, want string }{
		{"heading and paragraph", "# Title\n\nHello **bold** _it_ ~~gone~~ `x`", "<h1>Title</h1>\n<p>Hello <strong>bold</strong> <em>it</em> <del>gone</del> <code>x</code></p>"},
		{"fenced code keeps language", "```go\nx := 1 < 2\n```", "<pre><code class=\"language-go\">x := 1 &lt; 2\n</code></pre>"},
		{"task list", "- [ ] a\n- [x] b", "<ul>\n<li><input disabled=\"\" type=\"checkbox\"/> a</li>\n<li><input checked=\"\" disabled=\"\" type=\"checkbox\"/> b</li>\n</ul>"},
		{"ordered start", "3. a\n4. b", "<ol start=\"3\">\n<li>a</li>\n<li>b</li>\n</ol>"},
		{"table alignment drops to nothing without Align", "| a | b |\n| :-- | --: |\n| 1 | 2 |", "<table>\n<thead>\n<tr>\n<th>a</th>\n<th>b</th>\n</tr>\n</thead>\n<tbody>\n<tr>\n<td>1</td>\n<td>2</td>\n</tr>\n</tbody>\n</table>"},
		{"hard break", "a\\\nb", "<p>a<br/>\nb</p>"},
		{"blockquote and hr", "> q\n\n---", "<blockquote>\n<p>q</p>\n</blockquote>\n<hr/>"},
		{"image is relative", "![cat](/cat.png \"Cat\")", "<p><img alt=\"cat\" src=\"/cat.png\" title=\"Cat\" loading=\"lazy\" decoding=\"async\"/></p>"},
		{"bare URL autolinks", "see www.example.com", "<p>see <a href=\"http://www.example.com\" rel=\"noopener noreferrer nofollow\">www.example.com</a></p>"},
		{"raw HTML is omitted", "a <b>b</b> c\n\n<div onclick=x>d</div>", "<p>a b c</p>"},
		{"attribute syntax is literal", "# Head {#id .cls}", "<h1>Head {#id .cls}</h1>"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := strings.TrimSpace(mustRender(t, r, tt.src))
			if got != tt.want {
				t.Errorf("got\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}

func TestRawHTMLGoesThroughSanitizer(t *testing.T) {
	r := richtext.MustNew(richtext.Markdown, richtext.WithRawHTML())
	got := mustRender(t, r, "a <b>bold</b> <span onclick=x>s</span>\n\n<script>alert(1)</script>\n\n<del>d</del>")
	want := "<p>a <strong>bold</strong> s</p>\n\n<p><del>d</del></p>"
	if strings.TrimSpace(got) != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

var allClasses = richtext.Classes{
	richtext.H1: "c-h1", richtext.H2: "c-h2", richtext.H3: "c-h3", richtext.H4: "c-h4", richtext.H5: "c-h5", richtext.H6: "c-h6",
	richtext.P: "c-p", richtext.UL: "c-ul", richtext.OL: "c-ol", richtext.LI: "c-li", richtext.Blockquote: "c-bq",
	richtext.HR: "c-hr", richtext.Pre: "c-pre", richtext.PreCode: "c-precode", richtext.Code: "c-code",
	richtext.A: "c-a", richtext.Img: "c-img", richtext.Table: "c-table", richtext.THead: "c-thead",
	richtext.TBody: "c-tbody", richtext.TR: "c-tr", richtext.TH: "c-th", richtext.TD: "c-td",
	richtext.Strong: "c-strong", richtext.Em: "c-em", richtext.Del: "c-del", richtext.U: "c-u",
	richtext.TaskList: "c-tasks", richtext.TaskItem: "c-task", richtext.TaskCheckbox: "c-box",
}

const kitchenSink = "# h1\n\n## h2\n\n### h3\n\n#### h4\n\n##### h5\n\n###### h6\n\n" +
	"p **s** _e_ ~~d~~ `c` [a](/x) ![i](/i.png)\n\n- u\n\n1. o\n\n- [x] t\n\n> q\n\n---\n\n" +
	"```js\nx\n```\n\n| a | b | c |\n| :-- | :-: | --: |\n| 1 | 2 | 3 |"

func TestClassesOnEveryElement(t *testing.T) {
	opts := []richtext.Option{
		richtext.WithClasses(allClasses),
		richtext.WithAlign(richtext.Align{Left: "ta-l", Center: "ta-c", Right: "ta-r"}),
	}
	r := richtext.MustNew(richtext.HTML, opts...)
	out := mustRender(t, richtext.MustNew(richtext.Markdown, opts...), kitchenSink) + mustRender(t, r, "<p><u>under</u></p>")
	for el, cls := range allClasses {
		if !strings.Contains(out, cls) {
			t.Errorf("%s: class %q missing", el, cls)
		}
	}
	for _, want := range []string{
		`<pre class="c-pre"><code class="language-js c-precode">`,
		`<code class="c-code">c</code>`,
		`<ul class="c-ul c-tasks">`,
		`<li class="c-li c-task"><input checked="" disabled="" type="checkbox" class="c-box"/>`,
		`<th class="c-th ta-l">a</th>`, `<td class="c-td ta-c">2</td>`, `<td class="c-td ta-r">3</td>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %s\n%s", want, out)
		}
	}
	if strings.Contains(out, "align=") {
		t.Error("align attribute reached the output")
	}
	if strings.Contains(mustClean(t, r, out), "class=\"c-") {
		t.Error("Clean kept configured classes")
	}
}

func TestLinks(t *testing.T) {
	r := richtext.MustNew(richtext.HTML, richtext.WithLinks(richtext.Links{
		SiteHosts: []string{"example.com"},
		External:  richtext.ExternalLinks{Target: "_blank"},
	}))
	tests := []struct{ in, want string }{
		{`<a href="/docs">rel</a>`, `<a href="/docs">rel</a>`},
		{`<a href="https://example.com/x">site</a>`, `<a href="https://example.com/x">site</a>`},
		{`<a href="https://EXAMPLE.com/x">site</a>`, `<a href="https://EXAMPLE.com/x">site</a>`},
		{`<a href="https://other.org">ext</a>`, `<a href="https://other.org" target="_blank" rel="noopener noreferrer nofollow">ext</a>`},
		{`<a href="//other.org/x">proto</a>`, `<a href="//other.org/x" target="_blank" rel="noopener noreferrer nofollow">proto</a>`},
		{`<a href="mailto:a@b.c">mail</a>`, `<a href="mailto:a@b.c">mail</a>`},
		{`<a href="ftp://x">ftp</a>`, `ftp`},
		{`<a href="https://other.org" target="_self" rel="opener">x</a>`, `<a href="https://other.org" target="_blank" rel="noopener noreferrer nofollow">x</a>`},
	}
	for _, tt := range tests {
		got := mustRender(t, r, "<p>"+tt.in+"</p>")
		if got != "<p>"+tt.want+"</p>" {
			t.Errorf("%s\n got %s\nwant <p>%s</p>", tt.in, got, tt.want)
		}
	}
}

func TestImages(t *testing.T) {
	r := richtext.MustNew(richtext.HTML, richtext.WithImages(richtext.Images{Hosts: []string{"cdn.example.com"}}))
	keep := []string{`/a.png`, `a.png`, `https://cdn.example.com/a.png`, `//cdn.example.com/a.png`, `HTTPS://CDN.example.com/a.png`}
	drop := []string{
		`https://evil.com/a.png`, `//evil.com/a.png`,
		`data:image/png;base64,AAAA`, `blob:https://cdn.example.com/x`, `javascript:alert(1)`,
		`ftp://cdn.example.com/a.png`, ` java	script:alert(1)`,
	}
	for _, src := range keep {
		out := mustRender(t, r, `<p><img src="`+src+`" alt="x"></p>`)
		if !strings.Contains(out, "<img") || strings.Contains(out, "loading=") {
			t.Errorf("%s: image dropped or lazy: %s", src, out)
		}
	}
	for _, src := range drop {
		if out := mustRender(t, r, `<p><img src="`+src+`" alt="x"></p>`); strings.Contains(out, "<img") {
			t.Errorf("%s: image kept: %s", src, out)
		}
	}
	// Browsers read a backslash as a slash; it must not survive as one.
	for _, src := range []string{`/\evil.com/a.png`, `\\evil.com/a.png`, `/\/evil.com/a.png`} {
		if out := mustRender(t, r, `<p><img src="`+src+`" alt="x"></p>`); strings.Contains(out, `\`) || strings.Contains(out, "src=\"//") {
			t.Errorf("%s: %s", src, out)
		}
	}
	got := mustRender(t, r, `<p><img src="/a.png" alt="a" width="10" height="20" srcset="/b.png 2x" style="x" class="y" id="z"></p>`)
	if want := `<p><img alt="a" height="20" src="/a.png" width="10"/></p>`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestHeadingIDs(t *testing.T) {
	r := richtext.MustNew(richtext.Markdown, richtext.WithHeadingIDs("doc-"))
	got := mustRender(t, r, "# Hello, World!\n\n## Hello World\n\n## Hello world\n\n### ¿Qué?\n\n### !!!")
	for _, id := range []string{`id="doc-hello-world"`, `id="doc-hello-world-1"`, `id="doc-hello-world-2"`, `id="doc-qué"`, `id="doc-section"`} {
		if !strings.Contains(got, id) {
			t.Errorf("missing %s in\n%s", id, got)
		}
	}
	if out := mustRender(t, richtext.MustNew(richtext.HTML), `<h2 id="x">a</h2>`); strings.Contains(out, "id=") {
		t.Errorf("ids without WithHeadingIDs: %s", out)
	}
}

func TestHeadingLevels(t *testing.T) {
	r := richtext.MustNew(richtext.HTML, richtext.WithHeadings(2, 3))
	got := mustClean(t, r, "<h1>a</h1><h2>b</h2><h4>c</h4>")
	if want := "<h2>a</h2><h2>b</h2><h3>c</h3>"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	off := richtext.MustNew(richtext.HTML, richtext.WithFeatures(richtext.Bold))
	if got := mustClean(t, off, "<h1>a <b>b</b></h1><ul><li>x</li></ul>"); got != "<p>a <strong>b</strong></p>x" {
		t.Errorf("disabled features: got %s", got)
	}
}

func TestListKindFallback(t *testing.T) {
	bulletOnly := richtext.MustNew(richtext.HTML, richtext.WithFeatures(richtext.BulletList))
	if got := mustClean(t, bulletOnly, `<ol start="2"><li>a</li></ol>`); got != "<ul><li>a</li></ul>" {
		t.Errorf("got %s", got)
	}
	orderedOnly := richtext.MustNew(richtext.HTML, richtext.WithFeatures(richtext.OrderedList))
	if got := mustClean(t, orderedOnly, `<ul><li>a</li></ul>`); got != "<ol><li>a</li></ol>" {
		t.Errorf("got %s", got)
	}
}

func TestCleanNormalizesHTML(t *testing.T) {
	r := richtext.MustNew(richtext.HTML)
	tests := []struct{ name, in, want string }{
		{"legacy tags", `<b>b</b><i>i</i><s>s</s><strike>k</strike>`, `<strong>b</strong><em>i</em><del>s</del><del>k</del>`},
		{"attributes sorted and stripped", `<p class="x" id="y" style="color:red" data-x="1" onclick="z">t</p>`, `<p>t</p>`},
		{"checkbox forced disabled", `<ul><li><input type="checkbox" checked> a</li></ul>`, `<ul><li><input checked="" disabled="" type="checkbox"/> a</li></ul>`},
		{"checkbox in loose item", `<ul><li><p><input type="checkbox"> a</p></li></ul>`, `<ul><li><p><input disabled="" type="checkbox"/> a</p></li></ul>`},
		{"checkbox outside li", `<p><input type="checkbox"> a</p>`, `<p> a</p>`},
		{"checkbox not first", `<ul><li>a <input type="checkbox"></li></ul>`, `<ul><li>a </li></ul>`},
		{"text input", `<ul><li><input type="text" value="x"></li></ul>`, `<ul><li></li></ul>`},
		{"pre without code", `<pre>a <b>b</b></pre>`, `<pre><code>a b</code></pre>`},
		{"pre code keeps language", `<pre><code class="language-go extra">x</code></pre>`, `<pre><code>x</code></pre>`},
		{"pre code language", `<pre><code class="language-c++">x</code></pre>`, `<pre><code class="language-c++">x</code></pre>`},
		{"inline code loses class", `<p><code class="language-go">x</code></p>`, `<p><code>x</code></p>`},
		{"align attribute", `<table><tbody><tr><td align="CENTER">a</td><td align="justify">b</td></tr></tbody></table>`, `<table><tbody><tr><td align="center">a</td><td>b</td></tr></tbody></table>`},
		{"unknown elements unwrap", `<div><span>a</span><section>b</section></div>`, `ab`},
		{"comments dropped", `<p>a<!-- c -->b</p>`, `<p>ab</p>`},
		{"ol start", `<ol start="5" reversed type="a"><li>x</li></ol>`, `<ol start="5"><li>x</li></ol>`},
		{"empty", ``, ``},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := mustClean(t, r, tt.in)
			if got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
			if again := mustClean(t, r, got); again != got {
				t.Errorf("not idempotent: %s -> %s", got, again)
			}
		})
	}
}

func TestCleanMarkdown(t *testing.T) {
	r := richtext.MustNew(richtext.Markdown)
	got := mustClean(t, r, "a\r\nb\rc\xff<script>")
	if got != "a\nb\nc�<script>" {
		t.Errorf("got %q", got)
	}
}

func TestMaxBytes(t *testing.T) {
	r := richtext.MustNew(richtext.HTML, richtext.WithMaxBytes(8))
	for _, f := range []func(string) (string, error){r.Clean, r.RenderString} {
		if _, err := f("<p>123456789</p>"); !errors.Is(err, richtext.ErrTooLarge) {
			t.Errorf("err = %v, want ErrTooLarge", err)
		}
	}
	if _, err := r.Render(context.Background(), "<p>1</p>"); err != nil {
		t.Errorf("small input: %v", err)
	}
}

func TestTextIsVisibleText(t *testing.T) {
	md := richtext.MustNew(richtext.Markdown)
	tests := []struct{ src, want string }{
		{"# Title\n\nSome **bold**   text.\n\n- one\n- two", "Title\nSome bold text.\none\ntwo"},
		{"![alt](/x.png) [link](/y)", "link"},
		{"| a | b |\n| --- | --- |\n| 1 | 2 |", "a b\n1 2"},
		{"```\ncode\nlines\n```", "code\nlines"},
		{"a\\\nb", "a\nb"},
		{"", ""},
		{"<script>x</script>", ""},
	}
	for _, tt := range tests {
		if got := md.Text(tt.src); got != tt.want {
			t.Errorf("Text(%q) = %q, want %q", tt.src, got, tt.want)
		}
	}
	h := richtext.MustNew(richtext.HTML)
	if got := h.Text("<p>a<b>b</b></p><p>c &amp; d</p><style>x</style>"); got != "ab\nc & d" {
		t.Errorf("HTML Text = %q", got)
	}
}

func TestTransformRunsAfterSanitizeBeforeClasses(t *testing.T) {
	var seen []string
	r := richtext.MustNew(richtext.HTML,
		richtext.WithClasses(richtext.Classes{richtext.Table: "tbl", richtext.TD: "cell"}),
		richtext.WithAlign(richtext.Align{Left: "l", Center: "c", Right: "r"}),
		richtext.WithTransform(func(root *html.Node) error {
			var table *html.Node
			for n := range root.Descendants() {
				if n.Type != html.ElementNode {
					continue
				}
				switch n.Data {
				case "td":
					for _, a := range n.Attr {
						seen = append(seen, a.Key+"="+a.Val)
					}
				case "table":
					table = n
				}
			}
			wrap := &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div, Attr: []html.Attribute{{Key: "class", Val: "scroll"}}}
			table.Parent.InsertBefore(wrap, table)
			table.Parent.RemoveChild(table)
			wrap.AppendChild(table)
			return nil
		}),
	)
	got := mustRender(t, r, `<table onclick="x"><tbody><tr><td align="center" style="x">a</td></tr></tbody></table>`)
	if strings.Join(seen, " ") != "align=center" {
		t.Errorf("transform saw td attributes %v, want only the sanitized align", seen)
	}
	if want := `<div class="scroll"><table class="tbl"><tbody><tr><td class="cell c">a</td></tr></tbody></table></div>`; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestTransformCannotAddScript(t *testing.T) {
	for _, mk := range []func() *html.Node{
		func() *html.Node { return &html.Node{Type: html.ElementNode, Data: "script", DataAtom: atom.Script} },
		func() *html.Node {
			return &html.Node{Type: html.ElementNode, Data: "span", DataAtom: atom.Span, Attr: []html.Attribute{{Key: "onclick", Val: "x"}}}
		},
		func() *html.Node {
			return &html.Node{Type: html.ElementNode, Data: "a", DataAtom: atom.A, Attr: []html.Attribute{{Key: "href", Val: " JAVASCRIPT:x"}}}
		},
		func() *html.Node {
			return &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div, Attr: []html.Attribute{{Key: "style", Val: "x"}}}
		},
	} {
		r := richtext.MustNew(richtext.HTML, richtext.WithTransform(func(root *html.Node) error {
			root.AppendChild(mk())
			return nil
		}))
		if out, err := r.RenderString("<p>x</p>"); err == nil {
			t.Errorf("unsafe transform output accepted: %s", out)
		}
	}
}

func TestRenderComponent(t *testing.T) {
	r := richtext.MustNew(richtext.Markdown)
	c, err := r.Render(context.Background(), "**x**")
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if err := c.Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	if b.String() != "<p><strong>x</strong></p>\n" {
		t.Errorf("got %q", b.String())
	}
}

func TestEmphasisBudget(t *testing.T) {
	r := richtext.MustNew(richtext.Markdown)
	attack := strings.Repeat("*a_", 64<<10/3)
	for _, f := range []func(string) (string, error){r.Clean, r.RenderString} {
		if _, err := f(attack); !errors.Is(err, richtext.ErrTooComplex) {
			t.Errorf("err = %v, want ErrTooComplex", err)
		}
	}
	if r.Text(attack) != "" {
		t.Error("Text rendered the attack")
	}
	var b strings.Builder
	for i := range 2000 {
		b.WriteString("- **item** _" + strings.Repeat("x", i%7) + "_ with snake_case_names and a ~~strike~~\n")
	}
	b.WriteString("\n```go\n" + strings.Repeat("p := *q * r_ // **\n", 3000) + "```\n")
	if _, err := r.RenderString(b.String()); err != nil {
		t.Errorf("long legitimate document rejected: %v", err)
	}
}
