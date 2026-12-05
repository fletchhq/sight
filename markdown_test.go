package sight_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/fletchhq/fletch/crest"
	"github.com/fletchhq/sight"
)

func markdownWorld(t *testing.T, opts ...sight.PanelOption) *world {
	t.Helper()
	return newWorldWith(t, func(_ *orderRepo, s *store) []sight.Registrable {
		return []sight.Registrable{sight.NewResource("widgets", widgetRepo{s}, sight.Labels("Widget", "Widgets")).
			Key(func(w *widget) int64 { return w.ID }).
			Title(func(w *widget) string { return w.Name }).
			Fields(
				sight.Text("name", sight.Get(func(w *widget) string { return w.Name })).Required(),
				sight.Markdown("notes", sight.Get(func(w *widget) string { return w.Notes })),
			)}
	}, opts...)
}

func previewHTML(t *testing.T, w *world, text string) string {
	t.Helper()
	f := w.c.As("ada").Live("/admin/widgets/1/edit").Push("form.preview", map[string]any{"field": "notes", "text": text})
	if f.Err != nil {
		t.Fatalf("form.preview failed: %+v", f.Err)
	}
	var got struct{ Field, HTML string }
	if err := json.Unmarshal(f.Events["admin:preview"], &got); err != nil {
		t.Fatalf("no admin:preview event: %v %+v", err, f.Events)
	}
	if got.Field != "notes" {
		t.Fatalf("preview for field %q, want notes", got.Field)
	}
	return got.HTML
}

func TestMarkdownPreviewRendersWithoutWithMarkdown(t *testing.T) {
	w := markdownWorld(t)
	html := previewHTML(t, w, "# Title\n\nA **bold** and *soft* word.\n\n- one\n- two\n\n1. first\n\nUse `go test` or see [docs](https://example.com/docs).\n\n```\nx := 1\n```")
	for _, want := range []string{
		"<h1>Title</h1>",
		"<strong>bold</strong>", "<em>soft</em>",
		"<ul>\n<li>one</li>\n<li>two</li>\n</ul>",
		"<ol>\n<li>first</li>\n</ol>",
		"<code>go test</code>",
		`<a href="https://example.com/docs">docs</a>`,
		"<pre><code>x := 1\n</code></pre>",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("preview has no %q:\n%s", want, html)
		}
	}
}

func TestMarkdownPreviewEscapesHTMLAndScriptURLs(t *testing.T) {
	w := markdownWorld(t)
	html := previewHTML(t, w, "<script>alert(1)</script>\n\n<img src=x onerror=alert(1)>\n\n[x](javascript:alert(1)) ![y](data:text/html;base64,PHNjcmlwdD4=)")
	for _, bad := range []string{"<script", "<img src=x", "javascript:", "data:text/html", "onerror=alert"} {
		if strings.Contains(html, bad) && !strings.Contains(html, "&lt;") {
			t.Errorf("preview kept %q:\n%s", bad, html)
		}
	}
	for _, bad := range []string{"<script", "<img src=x", `href="javascript`, `src="data:`} {
		if strings.Contains(html, bad) {
			t.Errorf("preview has %q:\n%s", bad, html)
		}
	}
	if !strings.Contains(html, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Errorf("preview did not escape the script tag:\n%s", html)
	}
}

func TestMarkdownPreviewUsesTheAppRenderer(t *testing.T) {
	w := markdownWorld(t, sight.WithMarkdown(func(_ context.Context, src string) (crest.Component, error) {
		return crest.RawString("<p>custom:" + strings.ToUpper(src) + "</p>"), nil
	}))
	if html := previewHTML(t, w, "hi"); html != "<p>custom:HI</p>" {
		t.Fatalf("preview = %q, want the app renderer's output", html)
	}
}

func TestMarkdownDetailRendersWithoutWithMarkdown(t *testing.T) {
	w := markdownWorld(t)
	w.store.mu.Lock()
	wd := w.store.widgets[1]
	wd.Notes = "## Notes\n\n**Ready**"
	w.store.widgets[1] = wd
	w.store.mu.Unlock()
	body := w.c.As("ada").Get("/admin/widgets/1").Body
	if !strings.Contains(body, "<h2>Notes</h2>") || !strings.Contains(body, "<strong>Ready</strong>") {
		t.Fatalf("the detail page does not render the Markdown:\n%.3000s", body)
	}
}
