package richtext_test

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/fletchhq/sight/richtext"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// xssCorpus collects vectors from the OWASP and PortSwigger XSS cheat
// sheets, known mXSS payloads, DOM clobbering, and Markdown-specific forms.
var xssCorpus = []string{
	`<script>alert(1)</script>`,
	`<scr<script>ipt>alert(1)</script>`,
	"<scr\x00ipt>alert(1)</script>",
	`<<script>alert(1)//<</script>`,
	`<img src=x onerror=alert(1)>`,
	`<IMG SRC="javascript:alert('XSS');">`,
	"<img src=\"x` `<script>alert(1)</script>\"` `>",
	`<img srcset="javascript:alert(1) 1x" src="/ok.png">`,
	`<img src="/ok.png" style="background:url(javascript:alert(1))">`,
	`<a href="javascript:alert(1)">x</a>`,
	`<a href="JaVaScRiPt:alert(1)">x</a>`,
	`<a href="&#106;&#97;&#118;&#97;&#115;&#99;&#114;&#105;&#112;&#116;&#58;alert(1)">x</a>`,
	`<a href="&#x6A;avascript:alert(1)">x</a>`,
	`<a href="&#0000106&#0000097&#0000118&#0000097&#0000115&#0000099&#0000114&#0000105&#0000112&#0000116&#0000058alert(1)">x</a>`,
	`<a href="jav&#x09;ascript:alert(1)">x</a>`,
	`<a href="jav&#x0A;ascript:alert(1)">x</a>`,
	`<a href="jav&#x0D;ascript:alert(1)">x</a>`,
	`<a href=" &#14;  javascript:alert(1)">x</a>`,
	`<a href="javascript&colon;alert(1)">x</a>`,
	`<a href="vbscript:msgbox(1)">x</a>`,
	`<a href="data:text/html;base64,PHNjcmlwdD5hbGVydCgxKTwvc2NyaXB0Pg==">x</a>`,
	`<a href="file:///etc/passwd">x</a>`,
	`<a href="https://ok.example" onmouseover="alert(1)">x</a>`,
	`<a href="https://ok.example" target="_self" rel="opener">x</a>`,
	`<a><a href="javascript:alert(1)">nested</a></a>`,
	`<a href="/a"><p><a href="/b">inner</a></p></a>`,
	`<svg onload=alert(1)>`,
	`<svg><script>alert(1)</script></svg>`,
	`<svg><a xlink:href="javascript:alert(1)"><text>x</text></a></svg>`,
	`<math><mtext><table><mglyph><style><img src=x onerror=alert(1)>`,
	`<math><mi xlink:href="javascript:alert(1)">x</mi></math>`,
	`<noscript><p title="</noscript><img src=x onerror=alert(1)>">`,
	`<form><math><mtext></form><form><mglyph><style></math><img src onerror=alert(1)>`,
	`<svg></p><style><a id="</style><img src=1 onerror=alert(1)>">`,
	`<iframe src="javascript:alert(1)"></iframe>`,
	`<iframe srcdoc="<script>alert(1)</script>"></iframe>`,
	`<object data="javascript:alert(1)"></object>`,
	`<embed src="javascript:alert(1)">`,
	`<p style="background:url(javascript:alert(1))">x</p>`,
	`<div style="width:expression(alert(1))">x</div>`,
	`<style>@import 'https://evil.example/x.css';</style>`,
	`<link rel="stylesheet" href="https://evil.example/x.css">`,
	`<base href="javascript:/">`,
	`<meta http-equiv="refresh" content="0;url=javascript:alert(1)">`,
	`<img name="getElementById" src="/x.png"><form id="x"><input name="attributes"></form>`,
	`<a id="defaultView" name="cookie" href="/x">x</a>`,
	`<input type="text" onfocus="alert(1)" autofocus>`,
	`<ul><li><input type="checkbox" onclick="alert(1)" formaction="javascript:alert(1)"> t</li></ul>`,
	`<details open ontoggle=alert(1)>`,
	`<template><script>alert(1)</script></template>`,
	`<textarea><script>alert(1)</script></textarea>`,
	`<title><img src=x onerror=alert(1)></title>`,
	`<!--<img src="--><img src=x onerror=alert(1)//">`,
	`<x onclick=alert(1)>click`,
	`<pre><code class="language-x onmouseover=alert(1)">x</code></pre>`,
	`<pre><code class="language-js&quot; onclick=&quot;x">x</code></pre>`,
	`<table background="javascript:alert(1)"><tbody><tr><td background="javascript:alert(1)">x</td></tr></tbody></table>`,
	`<td align="left onmouseover=alert(1)">x</td>`,
	`<ol start="1 onclick=alert(1)"><li>x</li></ol>`,
	`<button formaction="javascript:alert(1)">x</button>`,
	`<video><source onerror="alert(1)"></video>`,
	`<p data-x="1" id="clobber" class="evil">x</p>`,
	`[x](javascript:alert(1))`,
	`[x](JAVASCRIPT:alert(1))`,
	`[x](&#106;avascript:alert(1))`,
	`[x]( javascript:alert(1))`,
	`[x](<javascript:alert(1)>)`,
	`![x](javascript:alert(1))`,
	`<javascript:alert(1)>`,
	`[a](data:text/html,<script>alert(1)</script>)`,
	`![a](data:image/svg+xml;base64,PHN2ZyBvbmxvYWQ9YWxlcnQoMSk+)`,
	"[a][r]\n\n[r]: javascript:alert(1)",
	"```js onclick=alert(1)\nx\n```",
	"# h {onclick=alert(1)}",
	strings.Repeat("<blockquote>", 500) + "deep",
	strings.Repeat("<div>", 5000) + "deeper",
	strings.Repeat("> ", 300) + "quote",
	strings.Repeat("- ", 300) + "list",
}

func xssRenderers() map[string]*richtext.Renderer {
	display := []richtext.Option{
		richtext.WithClasses(allClasses),
		richtext.WithAlign(richtext.Align{Left: "l", Center: "c", Right: "r"}),
		richtext.WithLinks(richtext.Links{External: richtext.ExternalLinks{Target: "_blank"}}),
		richtext.WithImages(richtext.Images{Hosts: []string{"cdn.example.com"}}),
		richtext.WithHeadingIDs("u-"),
	}
	return map[string]*richtext.Renderer{
		"html":         richtext.MustNew(richtext.HTML, display...),
		"markdown":     richtext.MustNew(richtext.Markdown, display...),
		"markdown+raw": richtext.MustNew(richtext.Markdown, append(display, richtext.WithRawHTML())...),
	}
}

func TestXSSCorpus(t *testing.T) {
	for name, r := range xssRenderers() {
		for i, v := range xssCorpus {
			out, err := r.RenderString(v)
			if errors.Is(err, richtext.ErrTooDeep) {
				if _, cerr := r.Clean(v); !errors.Is(cerr, richtext.ErrTooDeep) {
					t.Errorf("%s #%d: Render is too deep but Clean returned %v", name, i, cerr)
				}
				continue
			}
			if err != nil {
				t.Errorf("%s #%d: %v", name, i, err)
				continue
			}
			if reason := unsafeReason(out); reason != "" {
				t.Errorf("%s #%d %q: %s\n%s", name, i, v, reason, out)
			}
			if strings.Contains(out, "id=") && !strings.Contains(out, `id="u-`) {
				t.Errorf("%s #%d: unprefixed id: %s", name, i, out)
			}
			if r.Mode() != richtext.HTML {
				continue
			}
			clean, err := r.Clean(v)
			if err != nil {
				t.Errorf("Clean #%d: %v", i, err)
				continue
			}
			if reason := unsafeReason(clean); reason != "" {
				t.Errorf("Clean #%d %q: %s\n%s", i, v, reason, clean)
			}
			if strings.Contains(clean, "class=") && !strings.Contains(clean, `class="language-`) {
				t.Errorf("Clean #%d kept a class: %s", i, clean)
			}
			if again, _ := r.Clean(clean); again != clean {
				t.Errorf("Clean #%d not idempotent:\n%s\n%s", i, clean, again)
			}
		}
	}
}

func TestNestingDepthIsBounded(t *testing.T) {
	r := richtext.MustNew(richtext.HTML)
	out := mustClean(t, r, strings.Repeat("<blockquote>", 200)+"x"+strings.Repeat("</blockquote>", 200))
	nodes, err := html.ParseFragment(strings.NewReader(out), &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body})
	if err != nil {
		t.Fatal(err)
	}
	deepest := 0
	var walk func(n *html.Node, d int)
	walk = func(n *html.Node, d int) {
		deepest = max(deepest, d)
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, d+1)
		}
	}
	for _, n := range nodes {
		walk(n, 1)
	}
	if deepest > 65 || !strings.Contains(out, "x") {
		t.Errorf("depth %d, text kept %v", deepest, strings.Contains(out, "x"))
	}
}

// TestEditorParity checks that the editor's storage HTML for each Markdown
// fixture renders the same as the Markdown itself. The fixtures come from
// richtext/editor/_build (UPDATE=1 npm test).
func TestEditorParity(t *testing.T) {
	b, err := os.ReadFile("testdata/editor_parity.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixtures []struct{ Name, Markdown, HTML string }
	if err := json.Unmarshal(b, &fixtures); err != nil {
		t.Fatal(err)
	}
	opts := []richtext.Option{
		richtext.WithClasses(allClasses),
		richtext.WithAlign(richtext.Align{Left: "l", Center: "c", Right: "r"}),
		richtext.WithHeadingIDs("p-"),
	}
	md := richtext.MustNew(richtext.Markdown, opts...)
	h := richtext.MustNew(richtext.HTML, opts...)
	for _, f := range fixtures {
		t.Run(f.Name, func(t *testing.T) {
			fromMD := mustRender(t, md, f.Markdown)
			fromHTML := mustRender(t, h, f.HTML)
			if fromMD != fromHTML {
				t.Errorf("markdown renders\n%s\neditor HTML renders\n%s", fromMD, fromHTML)
			}
			if md.Text(f.Markdown) != h.Text(f.HTML) {
				t.Errorf("Text differs: %q vs %q", md.Text(f.Markdown), h.Text(f.HTML))
			}
		})
	}
	if len(fixtures) < 20 {
		t.Errorf("only %d parity fixtures", len(fixtures))
	}
}
