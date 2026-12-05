package shop_test

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/fletchhq/fletch"
	"github.com/fletchhq/fletch/nock"
	"github.com/fletchhq/fletch/nock/sqlite"
	"github.com/fletchhq/fletch/router/secure"
	"github.com/fletchhq/sight"
	"github.com/fletchhq/sight/examples/shop/shop"
	"github.com/fletchhq/sight/sighttest"
)

// TestPopoversCloseInBrowser drives every dropdown with real mouse and
// keyboard input, so focus moves as it does for a person: each must close on
// a click outside it, on Escape wherever focus is, and when focus moves
// out of it. Row menus must open outside the table's scroll box.
func TestPopoversCloseInBrowser(t *testing.T) {
	db := sqlite.Memory(t)
	ctx := context.Background()
	if err := shop.Migrate(ctx, db.StdDB(), nock.SQLite); err != nil {
		t.Fatal(err)
	}
	if err := shop.Seed(ctx, db); err != nil {
		t.Fatal(err)
	}
	panel, err := shop.NewPanel(db.StdDB(), nock.SQLite, sight.WithSubject(sighttest.Subjects(subjects)))
	if err != nil {
		t.Fatal(err)
	}
	csrf, err := fletch.CSRF([]byte(csrfSecret))
	if err != nil {
		t.Fatal(err)
	}
	app := fletch.New(fletch.WithNock(db), fletch.WithAuth(sighttest.Auth()))
	app.Use(secure.New(sight.StrictCSP()), csrf)
	if err := fletch.MountAdmin(app, panel); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(app.Handler())
	t.Cleanup(srv.Close)

	p := launchChrome(t)
	p.recordProblems()
	p.call("Network.enable", nil)
	p.call("Network.setExtraHTTPHeaders", map[string]any{"headers": map[string]string{sighttest.UserHeader: "olive"}})
	p.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 1280, "height": 800, "deviceScaleFactor": 1, "mobile": false})
	u := userInput{p}

	open := func(path string) {
		p.navigate(srv.URL + path)
		p.waitFor("Alpine started", `String(!!(window.Alpine && document.querySelector("[data-admin-panel]")))`, "true")
	}
	shown := func(sel string) string {
		return `(() => { const el = document.querySelector(` + jsq(sel) + `); return String(!!el && getComputedStyle(el).display !== "none") })()`
	}

	t.Run("belongs-to", func(t *testing.T) {
		p.t = t
		open("/admin/products/1/edit")
		root := `[data-field="category"] .belongs-one`
		value := root + ` .belongs-one-value`
		list := shown(root + ` .belongs-pop`)
		search := func(text string) {
			u.click(value)
			p.waitFor("opened", list, "true")
			p.waitFor("search focused", `String(document.activeElement?.classList.contains("belongs-one-input"))`, "true")
			p.call("Input.insertText", map[string]any{"text": text})
			p.waitFor("results for "+text, `String(document.querySelectorAll(`+jsq(root+` .belongs-opt`)+`).length > 0)`, "true")
		}

		search("o")
		u.click(`.page-head h1`)
		p.waitFor("closed by a click outside", list, "false")

		u.click(value)
		p.waitFor("reopened", list, "true")
		u.key("Escape")
		p.waitFor("closed by Escape", list, "false")

		search("o")
		for range 3 {
			if p.eval(`String(!!document.activeElement.closest(".belongs-one"))`) == "false" {
				break
			}
			u.key("Tab")
		}
		p.waitFor("closed when Tab leaves", list, "false")

		search("o")
		p.eval(`(() => { document.querySelector('[name="name"]').focus(); return "" })()`)
		p.waitFor("closed when focus moves away", list, "false")

		search("Tool")
		p.waitFor("Tools first", `String(document.querySelector(`+jsq(root+` .belongs-opt`)+`)?.textContent.includes("Tools"))`, "true")
		u.click(root + ` .belongs-opt`)
		p.waitFor("picked by mouse", `document.querySelector(`+jsq(root+` .belongs-one-title`)+`)?.textContent ?? ""`, "Tools")
		p.waitFor("closed after the pick", list, "false")
		p.noProblems()
	})

	t.Run("relation-attach", func(t *testing.T) {
		p.t = t
		open("/admin/products/3?tab=categories")
		list := shown(`.rel-attach .combo-list`)
		u.click(`.rel-attach .combo-input`)
		p.call("Input.insertText", map[string]any{"text": "s"})
		p.waitFor("attach results", list, "true")
		u.click(`.page-head h1`)
		p.waitFor("attach list closed by a click outside", list, "false")
		p.noProblems()
	})

	t.Run("row-menu", func(t *testing.T) {
		p.t = t
		open("/admin/products")
		last := `tbody tr:last-child .row-act`
		panel := last + ` .menu-panel`
		before := p.eval(`(() => { const s = document.querySelector(".table-scroll"); return s.scrollWidth + "x" + s.scrollHeight })()`)
		u.click(last + ` .icon-btn`)
		p.waitFor("row menu open", shown(panel), "true")
		if got := p.eval(`(() => { const s = document.querySelector(".table-scroll"); return s.scrollWidth + "x" + s.scrollHeight })()`); got != before {
			t.Fatalf("opening the last row's menu grew the table scroll box from %s to %s", before, got)
		}
		if got := p.eval(`(() => { const s = document.querySelector(".table-scroll"); return String(s.scrollHeight <= s.clientHeight) })()`); got != "true" {
			t.Fatalf("the table scroll box scrolls vertically with the menu open: %s", p.eval(`(() => { const s = document.querySelector(".table-scroll"); return [s.scrollWidth, s.clientWidth, s.scrollHeight, s.clientHeight].join(",") })()`))
		}
		inView := `(() => { const r = document.querySelector(` + jsq(panel) + `).getBoundingClientRect(); return String(r.top >= 0 && r.left >= 0 && r.bottom <= innerHeight && r.right <= innerWidth && r.height > 0) })()`
		if got := p.eval(inView); got != "true" {
			t.Fatalf("the menu is not fully inside the viewport: %s", p.eval(`JSON.stringify(document.querySelector(`+jsq(panel)+`).getBoundingClientRect())`))
		}
		hit := `(() => { const el = document.querySelector(` + jsq(panel+` .menu-item:last-child`) + `); const r = el.getBoundingClientRect(); return String(el.contains(document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2))) })()`
		if got := p.eval(hit); got != "true" {
			t.Fatalf("the menu's last item is covered or clipped")
		}

		u.click(`.page-head h1`)
		p.waitFor("closed by a click outside", shown(panel), "false")

		u.click(last + ` .icon-btn`)
		p.waitFor("reopened", shown(panel), "true")
		p.eval(`(() => { document.activeElement.blur(); return "" })()`)
		u.key("Escape")
		p.waitFor("closed by Escape with focus on the page", shown(panel), "false")

		u.click(last + ` .icon-btn`)
		p.waitFor("reopened", shown(panel), "true")
		u.key("Escape")
		p.waitFor("closed by Escape", shown(panel), "false")
		p.waitFor("focus back on the trigger", `String(document.activeElement === document.querySelector(`+jsq(last+` .icon-btn`)+`))`, "true")

		u.click(last + ` .icon-btn`)
		p.waitFor("reopened", shown(panel), "true")
		p.eval(`(() => { document.querySelector('.search input').focus(); return "" })()`)
		p.waitFor("closed when focus moves away", shown(panel), "false")

		u.click(last + ` .icon-btn`)
		p.waitFor("reopened", shown(panel), "true")
		p.eval(`(() => { window.dispatchEvent(new Event("resize")); return "" })()`)
		p.waitFor("closed on resize", shown(panel), "false")
		p.noProblems()
	})

	t.Run("menu-input-survives-resize", func(t *testing.T) {
		p.t = t
		open("/admin/products")
		u.click(`.filter-end .menu:first-child > button`)
		p.waitFor("views open", shown(`.views-panel`), "true")
		u.click(`#admin-view-name`)
		p.eval(`(() => { window.dispatchEvent(new Event("resize")); return "" })()`)
		if got := p.eval(shown(`.views-panel`)); got != "true" {
			t.Fatal("a resize, such as a phone keyboard opening, closed the menu while its input had focus")
		}
		p.eval(`(() => { window.scrollBy(0, 1); document.documentElement.dispatchEvent(new Event("scroll")); return "" })()`)
		p.waitFor("closed on scroll", shown(`.views-panel`), "false")
		p.noProblems()
	})

	t.Run("toolbar-menus", func(t *testing.T) {
		p.t = t
		open("/admin/products")
		for _, m := range []struct{ name, button, panel string }{
			{"filter", `.filter-bar > .menu > button`, `.filter-panel`},
			{"views", `.filter-end .menu:first-child > button`, `.views-panel`},
			{"columns", `.filter-end .menu:last-child > button`, `.columns-panel`},
		} {
			u.click(m.button)
			p.waitFor(m.name+" open", shown(m.panel), "true")
			u.click(`.page-head h1`)
			p.waitFor(m.name+" closed by a click outside", shown(m.panel), "false")

			u.click(m.button)
			p.waitFor(m.name+" reopened", shown(m.panel), "true")
			p.eval(`(() => { document.activeElement.blur(); return "" })()`)
			u.key("Escape")
			p.waitFor(m.name+" closed by Escape", shown(m.panel), "false")

			u.click(m.button)
			p.waitFor(m.name+" reopened", shown(m.panel), "true")
			p.eval(`(() => { document.querySelector('.search input').focus(); return "" })()`)
			p.waitFor(m.name+" closed when focus moves away", shown(m.panel), "false")
		}

		u.click(`.filter-bar > .menu > button`)
		p.waitFor("filter reopened", shown(`.filter-panel`), "true")
		u.click(`fieldset[data-filter="status"] input[value="draft"]`)
		p.waitFor("filter applied", `String(location.search.includes("f.status=draft"))`, "true")
		if got := p.eval(shown(`.filter-panel`)); got != "true" {
			t.Fatalf("a click inside the filter menu closed it")
		}
		p.noProblems()
	})

	t.Run("palette", func(t *testing.T) {
		p.t = t
		open("/admin/products")
		box := shown(`.palette-box`)
		u.click(`.search-trigger`)
		p.waitFor("palette open", box, "true")
		u.click(`.palette-foot`)
		u.key("Escape")
		p.waitFor("closed by Escape after a click inside", box, "false")

		u.click(`.search-trigger`)
		p.waitFor("palette reopened", box, "true")
		u.click(`.palette-backdrop`)
		p.waitFor("closed by a click outside", box, "false")
		p.noProblems()
	})
}

// userInput sends trusted mouse and key events through DevTools, so focus
// and Alpine's .outside modifier see what a person's input does.
type userInput struct{ p *cdp }

func (u userInput) click(sel string) {
	u.p.t.Helper()
	raw := u.p.eval(`(() => { const el = document.querySelector(` + jsq(sel) + `); if (!el) return "missing"; el.scrollIntoView({block: "nearest"}); const r = el.getBoundingClientRect(); return JSON.stringify({x: r.left + r.width / 2, y: r.top + r.height / 2}) })()`)
	var at struct{ X, Y float64 }
	if err := json.Unmarshal([]byte(raw), &at); err != nil {
		u.p.t.Fatalf("click %s: %s", sel, raw)
	}
	for _, typ := range []string{"mouseMoved", "mousePressed", "mouseReleased"} {
		u.p.call("Input.dispatchMouseEvent", map[string]any{"type": typ, "x": at.X, "y": at.Y, "button": "left", "clickCount": 1})
	}
}

var keyCodes = map[string]int{"Escape": 27, "Tab": 9, "Enter": 13, "ArrowDown": 40}

func (u userInput) key(name string) {
	u.p.t.Helper()
	for _, typ := range []string{"rawKeyDown", "keyUp"} {
		u.p.call("Input.dispatchKeyEvent", map[string]any{"type": typ, "key": name, "code": name, "windowsVirtualKeyCode": keyCodes[name]})
	}
}
