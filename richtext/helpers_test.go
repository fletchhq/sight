package richtext_test

import (
	"regexp"
	"strings"
	"testing"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// safeElements is the test's own copy of what rendered output may hold. It
// is kept apart from the package's lists on purpose.
var safeElements = map[string]bool{
	"p": true, "br": true, "strong": true, "em": true, "u": true, "del": true, "code": true,
	"pre": true, "a": true, "img": true, "blockquote": true, "hr": true, "ul": true, "ol": true,
	"li": true, "input": true, "table": true, "thead": true, "tbody": true, "tr": true, "th": true,
	"td": true, "h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	"div": true,
}

var badScheme = regexp.MustCompile(`^(?i:javascript|vbscript|data|file|blob):`)

// unsafeReason parses out the way a browser would and returns why it is
// unsafe, or "".
func unsafeReason(out string) string {
	if strings.Contains(strings.ToLower(out), "<script") {
		return "script tag"
	}
	nodes, err := html.ParseFragment(strings.NewReader(out), &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body})
	if err != nil {
		return "unparseable: " + err.Error()
	}
	var walk func(n *html.Node) string
	walk = func(n *html.Node) string {
		if n.Type == html.ElementNode {
			if !safeElements[n.Data] || n.Namespace != "" {
				return "element <" + n.Data + ">"
			}
			for _, a := range n.Attr {
				k := strings.ToLower(a.Key)
				if strings.HasPrefix(k, "on") || k == "style" || k == "srcset" || k == "srcdoc" || k == "formaction" {
					return "attribute " + a.Key
				}
				if k == "href" || k == "src" {
					v := strings.Map(func(r rune) rune {
						if r <= ' ' {
							return -1
						}
						return r
					}, a.Val)
					if badScheme.MatchString(v) {
						return k + "=" + a.Val
					}
				}
				if n.Data == "input" && k == "type" && a.Val != "checkbox" {
					return "input type " + a.Val
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if r := walk(c); r != "" {
				return r
			}
		}
		return ""
	}
	for _, n := range nodes {
		if r := walk(n); r != "" {
			return r
		}
	}
	return ""
}

func assertSafe(t testing.TB, out string) {
	t.Helper()
	if r := unsafeReason(out); r != "" {
		t.Errorf("unsafe output (%s): %s", r, out)
	}
}
