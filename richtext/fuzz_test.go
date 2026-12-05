package richtext_test

import (
	"errors"
	"testing"

	"github.com/fletchhq/sight/richtext"
)

func seed(f *testing.F) {
	f.Helper()
	for _, v := range xssCorpus {
		f.Add(v)
	}
	f.Add(kitchenSink)
	f.Add("<table><tr><td align=right>x<p>y</table><ul><li><p><input type=checkbox checked>z")
}

// FuzzSanitize renders untrusted HTML with every display option on.
func FuzzSanitize(f *testing.F) {
	seed(f)
	r := xssRenderers()["html"]
	f.Fuzz(func(t *testing.T, src string) {
		out, err := r.RenderString(src)
		if err != nil {
			if errors.Is(err, richtext.ErrTooLarge) || errors.Is(err, richtext.ErrTooDeep) || errors.Is(err, richtext.ErrTooComplex) {
				return
			}
			t.Fatalf("RenderString(%q): %v", src, err)
		}
		assertSafe(t, out)
	})
}

// FuzzCleanHTML checks the save path: safe, classless, and idempotent.
func FuzzCleanHTML(f *testing.F) {
	seed(f)
	r := richtext.MustNew(richtext.HTML)
	f.Fuzz(func(t *testing.T, src string) {
		once, err := r.Clean(src)
		if err != nil {
			if errors.Is(err, richtext.ErrTooLarge) || errors.Is(err, richtext.ErrTooDeep) || errors.Is(err, richtext.ErrTooComplex) {
				return
			}
			t.Fatalf("Clean(%q): %v", src, err)
		}
		assertSafe(t, once)
		twice, err := r.Clean(once)
		if err != nil {
			t.Fatalf("Clean(Clean(%q)): %v", src, err)
		}
		if once != twice {
			t.Fatalf("Clean not idempotent for %q:\n%q\n%q", src, once, twice)
		}
	})
}

// FuzzMarkdownRender renders untrusted Markdown with raw HTML allowed.
func FuzzMarkdownRender(f *testing.F) {
	seed(f)
	r := xssRenderers()["markdown+raw"]
	f.Fuzz(func(t *testing.T, src string) {
		out, err := r.RenderString(src)
		if err != nil {
			if errors.Is(err, richtext.ErrTooLarge) || errors.Is(err, richtext.ErrTooDeep) || errors.Is(err, richtext.ErrTooComplex) {
				return
			}
			t.Fatalf("RenderString(%q): %v", src, err)
		}
		assertSafe(t, out)
		_ = r.Text(src)
	})
}
