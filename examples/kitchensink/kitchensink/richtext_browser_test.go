package kitchensink_test

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fletchhq/sight/sighttest"
)

// TestRichTextInBrowser drives both rich text editors of an article in
// headless Chrome under the strict CSP: formatting from the toolbar, the
// link popover, the table bar, the Source view, an inline image upload,
// and a save whose detail page shows the configured classes. Any CSP
// violation, console error, or page error fails it.
func TestRichTextInBrowser(t *testing.T) {
	srv := httptest.NewServer(newEnv(t).h)
	t.Cleanup(srv.Close)
	p := launchChrome(t)
	p.recordProblems()
	p.call("Network.enable", nil)
	p.call("Network.setExtraHTTPHeaders", map[string]any{"headers": map[string]string{sighttest.UserHeader: "olive"}})
	p.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 1280, "height": 900, "deviceScaleFactor": 1, "mobile": false})
	p.call("DOM.enable", nil)
	mod := 2
	if strings.Contains(p.eval(`navigator.platform`), "Mac") {
		mod = 4
	}
	js := func(expr string) string { return p.eval(`(() => { ` + expr + ` })()`) }
	body := `[data-field="body"] .rte`
	html := `[data-field="body_html"] .rte`
	value := func(root string) string {
		return js(`return document.querySelector(` + jsq(root+` .rte-value`) + `).value`)
	}
	caretAtEnd := func(root string) {
		p.click(root + ` .rte-content > :last-child`)
		js(`const el = document.querySelector(` + jsq(root+` .rte-content`) + `); const r = document.createRange(); r.selectNodeContents(el.lastElementChild); r.collapse(false); const s = getSelection(); s.removeAllRanges(); s.addRange(r); return ""`)
	}
	shown := func(sel string) string {
		return `(() => { const el = document.querySelector(` + jsq(sel) + `); return String(!!el && !el.hidden && el.getClientRects().length > 0) })()`
	}

	t.Run("pages", func(t *testing.T) {
		p.t = t
		for _, path := range []string{"/admin/articles", "/admin/articles/1", "/admin/articles/2/edit", "/admin/articles/new"} {
			p.navigate(srv.URL + path)
			p.waitFor("Alpine started "+path, `String(!!window.Alpine)`, "true")
			p.noProblems()
		}
	})

	t.Run("phone", func(t *testing.T) {
		p.t = t
		p.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 390, "height": 844, "deviceScaleFactor": 1, "mobile": true})
		t.Cleanup(func() {
			p.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 1280, "height": 900, "deviceScaleFactor": 1, "mobile": false})
		})
		for _, path := range []string{"/admin/articles/1/edit", "/admin/articles/1"} {
			p.navigate(srv.URL + path)
			p.waitFor("Alpine started "+path, `String(!!window.Alpine)`, "true")
			if path == "/admin/articles/1/edit" {
				p.waitFor("toolbar overflows into …", shown(body+` .rte-more`), "true")
			}
			got := p.eval(`(() => { const d = document.documentElement; if (d.scrollWidth <= d.clientWidth) return "ok"; return d.scrollWidth + " > " + d.clientWidth + ": " + [...document.querySelectorAll("body *")].filter(e => e.getBoundingClientRect().right > d.clientWidth + 0.5 && !e.closest("[x-cloak], .table-scroll")).slice(0, 5).map(e => e.tagName + "." + [...e.classList].join(".") + "@" + Math.round(e.getBoundingClientRect().right)).join(" ") })()`)
			if got != "ok" {
				t.Errorf("%s overflows a 390px viewport: %s", path, got)
			}
		}
		p.noProblems()
	})

	t.Run("edit", func(t *testing.T) {
		p.t = t
		p.navigate(srv.URL + "/admin/articles/1/edit")
		p.waitFor("editors mounted", `String(document.querySelectorAll(".rte .ProseMirror").length)`, "4")
		if got := js(`return String(!!document.querySelector(` + jsq(body+` h2.ks-h2`) + `) && !!document.querySelector(` + jsq(body+` table.ks-table td.ks-td.ks-center`) + `))`); got != "true" {
			t.Fatal("the Markdown editor does not show the configured classes")
		}
		if got := js(`const ro = document.querySelector('[data-field="legal"] .rte'); return String(!ro.querySelector(".rte-bar") && ro.querySelector(".ProseMirror").contentEditable === "false")`); got != "true" {
			t.Fatal("the read-only field is not a read-only editor without a toolbar")
		}
		if got := js(`return document.querySelector(` + jsq(body+` .rte-content`) + `).getAttribute("aria-labelledby")`); got != "f-body-label" {
			t.Fatalf("aria-labelledby = %q", got)
		}

		caretAtEnd(body)
		p.click(body + ` [data-cmd="bold"]`)
		p.call("Input.insertText", map[string]any{"text": "bold words"})
		p.waitFor("bold in the store", `document.querySelector(`+jsq(body+` .rte-value`)+`).value.includes("**bold words**")`, "true")
		p.waitFor("bold pressed", `document.querySelector(`+jsq(body+` [data-cmd="bold"]`)+`).getAttribute("aria-pressed")`, "true")
		if got := js(`return String(!!document.querySelector(` + jsq(body+` strong.ks-strong`) + `))`); got != "true" {
			t.Fatal("bold text has no ks-strong class in the editor")
		}

		p.click(body + ` [data-cmd="bold"]`)
		p.call("Input.dispatchKeyEvent", map[string]any{"type": "rawKeyDown", "key": "k", "code": "KeyK", "windowsVirtualKeyCode": 75, "modifiers": mod})
		p.call("Input.dispatchKeyEvent", map[string]any{"type": "keyUp", "key": "k", "code": "KeyK", "windowsVirtualKeyCode": 75, "modifiers": mod})
		p.waitFor("link popover open", shown(body+` .rte-link-pop`), "true")
		p.call("Input.insertText", map[string]any{"text": "javascript:alert(1)"})
		p.click(body + ` .rte-link-pop [data-act="link"]`)
		p.waitFor("link refused", shown(body+` .rte-link-pop .rte-pop-err`), "true")
		js(`document.querySelector(` + jsq(body+` .rte-href`) + `).value = "https://example.com/x"; document.querySelector(` + jsq(body+` .rte-ltext`) + `).value = "the site"; return ""`)
		p.click(body + ` .rte-link-pop [data-act="link"]`)
		p.waitFor("link popover closed", shown(body+` .rte-link-pop`), "false")
		p.waitFor("link stored", `document.querySelector(`+jsq(body+` .rte-value`)+`).value.includes("[the site](https://example.com/x)")`, "true")

		p.click(body + ` table td:last-child`)
		p.waitFor("table bar shown", shown(body+` .rte-tbar`), "true")
		rows := js(`return String(document.querySelectorAll(` + jsq(body+` .rte-content table tr`) + `).length)`)
		p.click(body + ` .rte-tbar [data-cmd="addRowAfter"]`)
		p.waitFor("row added", `String(document.querySelectorAll(`+jsq(body+` .rte-content table tr`)+`).length > `+rows+`)`, "true")
		p.click(body + ` .rte-tbar [data-cmd="alignRight"]`)
		p.waitFor("cell aligned", `String(!!document.querySelector(`+jsq(body+` .rte-content td.ks-right`)+`))`, "true")

		dir := t.TempDir()
		img := image.NewRGBA(image.Rect(0, 0, 4, 4))
		for i := range img.Pix {
			img.Pix[i] = 0x80
		}
		img.Set(0, 0, color.Black)
		var buf bytes.Buffer
		_ = png.Encode(&buf, img)
		file := filepath.Join(dir, "dock.png")
		if err := os.WriteFile(file, buf.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		caretAtEnd(body)
		p.click(body + ` [data-cmd="image"]`)
		p.waitFor("image popover open", shown(body+` .rte-img-pop`), "true")
		var doc struct{ Root struct{ NodeID int } }
		mustJSON(t, p.call("DOM.getDocument", nil), &doc)
		var node struct{ NodeID int }
		mustJSON(t, p.call("DOM.querySelector", map[string]any{"nodeId": doc.Root.NodeID, "selector": body + ` .rte-file`}), &node)
		p.call("DOM.setFileInputFiles", map[string]any{"files": []string{file}, "nodeId": node.NodeID})
		p.waitFor("upload done", `document.querySelector(`+jsq(body+` .rte-prog-pct`)+`).textContent`, "Uploaded")
		p.click(body + ` .rte-img-pop [data-act="image"]`)
		p.waitFor("alt required", shown(body+` .rte-img-pop [id$="-alt-err"]`), "true")
		js(`document.querySelector(` + jsq(body+` .rte-alt`) + `).value = "Dock lanes"; return ""`)
		p.click(body + ` .rte-img-pop [data-act="image"]`)
		p.waitFor("image inserted", `String(!!document.querySelector(`+jsq(body+` .rte-content img.ks-img[src^="/media/articles/"]`)+`))`, "true")
		p.waitFor("image loads", `String(document.querySelector(`+jsq(body+` .rte-content img.ks-img`)+`).naturalWidth)`, "4")
		if v := value(body); !strings.Contains(v, "![Dock lanes](/media/articles/") {
			t.Fatalf("the image is not in the Markdown: %q", v)
		}

		p.click(body + ` [data-view="source"]`)
		p.waitFor("source shown", shown(body+` .rte-src`), "true")
		if got := js(`return document.querySelector(` + jsq(body+` .rte-src`) + `).value === document.querySelector(` + jsq(body+` .rte-value`) + `).value ? "same" : "differs"`); got != "same" {
			t.Fatal("the Source view does not show the stored value")
		}
		js(`const ta = document.querySelector(` + jsq(body+` .rte-src`) + `); ta.focus(); ta.selectionStart = ta.selectionEnd = ta.value.length; return ""`)
		p.call("Input.insertText", map[string]any{"text": "\n\nFrom *source*."})
		p.waitFor("source stored verbatim", `document.querySelector(`+jsq(body+` .rte-value`)+`).value.endsWith("\n\nFrom *source*.")`, "true")
		p.click(body + ` [data-view="rich"]`)
		p.waitFor("rich shows the source edit", `String([...document.querySelectorAll(`+jsq(body+` .rte-content em.ks-em`)+`)].some((e) => e.textContent === "source"))`, "true")

		caretAtEnd(html)
		p.click(html + ` [data-cmd="underline"]`)
		p.call("Input.insertText", map[string]any{"text": "underlined"})
		p.waitFor("underline in HTML", `document.querySelector(`+jsq(html+` .rte-value`)+`).value.includes("<u>underlined</u>")`, "true")

		p.click(`.form-scope button[type="submit"]`)
		p.waitFor("saved", `location.pathname`, "/admin/articles/1")
		for _, sel := range []string{`.prose img.ks-img[src^="/media/articles/"][alt="Dock lanes"]`, `.prose a.ks-link[href="https://example.com/x"]`, `.prose strong.ks-strong`, `.prose u.ks-u`, `.prose td.ks-right`} {
			p.waitFor("detail shows "+sel, `String(!!document.querySelector(`+jsq(sel)+`))`, "true")
		}
		p.waitFor("detail image loads", `String(document.querySelector('.prose img.ks-img').naturalWidth)`, "4")
		p.noProblems()
	})
}

func mustJSON(t *testing.T, raw json.RawMessage, v any) {
	t.Helper()
	if err := json.Unmarshal(raw, v); err != nil {
		t.Fatalf("%s: %v", raw, err)
	}
}
