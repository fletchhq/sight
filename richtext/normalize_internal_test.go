package richtext

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// The parser never nests links, so build the tree by hand: normalize must
// unwrap the inner link and an unsafe one and keep walking their children.
func TestNormalizeUnwrapsNestedAndUnsafeLinks(t *testing.T) {
	r := MustNew(HTML)
	el := func(tag string, attrs []html.Attribute, kids ...*html.Node) *html.Node {
		n := &html.Node{Type: html.ElementNode, Data: tag, DataAtom: atom.Lookup([]byte(tag)), Attr: attrs}
		for _, k := range kids {
			n.AppendChild(k)
		}
		return n
	}
	text := func(s string) *html.Node { return &html.Node{Type: html.TextNode, Data: s} }
	href := func(v string) []html.Attribute { return []html.Attribute{{Key: "href", Val: v}} }

	root := &html.Node{Type: html.DocumentNode}
	root.AppendChild(el("p", nil,
		el("a", href("/outer"), text("a "), el("a", href("/inner"), el("strong", nil, text("b")), text(" c"))),
		el("a", href("javascript:alert(1)"), el("em", []html.Attribute{{Key: "onclick", Val: "x"}}, text("d"))),
		text(" e"),
	))
	r.normalize(root, false)
	got, err := renderChildren(root)
	if err != nil {
		t.Fatal(err)
	}
	if want := `<p><a href="/outer">a <strong>b</strong> c</a><em>d</em> e</p>`; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if err := r.checkIR(root); err != nil || strings.Contains(got, "onclick") {
		t.Errorf("checkIR: %v", err)
	}
}
