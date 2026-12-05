package kitchensink_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/fletchhq/sight/sighttest"
)

// TestKitchenSinkInBrowser loads every page in headless Chrome under the
// strict CSP and fails on any CSP violation, console warning or error, or
// page error. It then checks the popovers with real mouse and key input:
// the BelongsTo dropdowns close on a click outside, Escape, and Tab; the
// last row's action menu opens inside the viewport without growing the
// table's scroll box; and the ui.Dialog closes on Escape and its backdrop.
func TestKitchenSinkInBrowser(t *testing.T) {
	srv := httptest.NewServer(newEnv(t).h)
	t.Cleanup(srv.Close)

	p := launchChrome(t)
	p.recordProblems()
	p.call("Network.enable", nil)
	p.call("Network.setExtraHTTPHeaders", map[string]any{"headers": map[string]string{sighttest.UserHeader: "olive"}})
	p.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 1280, "height": 800, "deviceScaleFactor": 1, "mobile": false})
	open := func(path string) {
		p.t.Helper()
		p.navigate(srv.URL + path)
		p.waitFor("Alpine started", `String(!!(window.Alpine && document.querySelector("[data-admin-panel]")))`, "true")
	}
	shown := func(sel string) string {
		return `(() => { const el = document.querySelector(` + jsq(sel) + `); return String(!!el && getComputedStyle(el).display !== "none") })()`
	}

	for _, path := range pages {
		t.Run("page"+strings.NewReplacer("/", "_", "?", "_", "=", "_").Replace(path), func(t *testing.T) {
			p.t = t
			open(path)
			p.noProblems()
		})
	}

	t.Run("belongs-to", func(t *testing.T) {
		p.t = t
		open("/admin/kitchen_sink/1/edit")
		for _, field := range []string{"category", "owner_id"} {
			root := `[data-field="` + field + `"] .belongs-one`
			value := root + ` .belongs-one-value`
			pop := shown(root + ` .belongs-pop`)
			if got := p.eval(`String(document.querySelector(` + jsq(root+` .belongs-one-input`) + `).getClientRects().length > 0)`); got != "false" {
				t.Fatalf("%s shows a search box while closed", field)
			}
			openIt := func(what string) {
				p.eval(`(() => { document.querySelector(` + jsq(value) + `).scrollIntoView({block: "center"}); return "" })()`)
				p.click(value)
				p.waitFor(field+" "+what, pop, "true")
				p.waitFor(field+" search focused", `String(document.activeElement === document.querySelector(`+jsq(root+` .belongs-one-input`)+`))`, "true")
			}
			search := func() {
				openIt("opened")
				p.call("Input.insertText", map[string]any{"text": "a"})
				p.waitFor(field+" results", `String(document.querySelectorAll(`+jsq(root+` .belongs-opt`)+`).length > 0)`, "true")
			}
			search()
			p.click(`.page-head h1`)
			p.waitFor(field+" closed by a click outside", pop, "false")
			openIt("reopened")
			p.key("Escape")
			p.waitFor(field+" closed by Escape", pop, "false")
			p.waitFor(field+" focus back on the value", `String(document.activeElement === document.querySelector(`+jsq(value)+`))`, "true")
			search()
			for range 3 {
				if p.eval(`String(document.querySelector(`+jsq(root)+`).contains(document.activeElement))`) == "false" {
					break
				}
				p.key("Tab")
			}
			p.waitFor(field+" closed when Tab leaves it", pop, "false")
		}
		root := `[data-field="category"] .belongs-one`
		p.click(root + ` .belongs-one-value`)
		p.waitFor("category opened", shown(root+` .belongs-pop`), "true")
		p.call("Input.insertText", map[string]any{"text": "Soft"})
		p.waitFor("Software listed", `String([...document.querySelectorAll(`+jsq(root+` .belongs-opt`)+`)].some((b) => b.textContent.includes("Software")))`, "true")
		p.eval(`(() => { [...document.querySelectorAll(` + jsq(root+` .belongs-opt`) + `)].find((b) => b.textContent.includes("Software")).click(); return "" })()`)
		p.waitFor("picked", `document.querySelector(`+jsq(root+` .belongs-one-title`)+`)?.textContent ?? ""`, "Software")
		p.waitFor("hidden input set", `document.querySelector('input[type=hidden][name="category"]').value`, "software")
		p.click(root + ` .belongs-one-clear`)
		p.waitFor("cleared", `document.querySelector('input[type=hidden][name="category"]').value`, "")
		p.noProblems()
	})

	t.Run("field-action-on-edit-form", func(t *testing.T) {
		p.t = t
		open("/admin/kitchen_sink/2/edit")
		btn := `[data-field="quantity"] .field-action`
		input := `[data-field="quantity"] input[name="quantity"]`
		modal := shown(`.modal-backdrop`)
		p.eval(`(() => { document.querySelector(` + jsq(btn) + `).scrollIntoView({block: "center"}); return "" })()`)
		beside := `(() => { const b = document.querySelector(` + jsq(btn) + `).getBoundingClientRect(), i = document.querySelector(` + jsq(input) + `).closest(".affix").getBoundingClientRect(); return String(b.left >= i.right && b.top < i.bottom && b.bottom > i.top) })()`
		if got := p.eval(beside); got != "true" {
			t.Fatalf("Restock… is not beside the quantity input")
		}
		p.click(btn)
		p.waitFor("restock dialog open", modal, "true")
		if got := p.eval(`String(!!document.querySelector(".modal-backdrop").closest("form, .form-scope"))`); got != "false" {
			t.Fatal("the action dialog is inside the edit form")
		}
		p.waitFor("focus in the dialog", `document.activeElement.name`, "units")
		p.key("Escape")
		p.waitFor("closed by Escape", modal, "false")
		p.click(btn)
		p.waitFor("restock dialog reopened", modal, "true")
		p.waitFor("focus in the dialog", `document.activeElement.name`, "units")
		p.call("Input.insertText", map[string]any{"text": "4"})
		p.click(`.modal-foot button[type=submit]`)
		p.waitFor("dialog closed after the run", modal, "false")
		p.waitFor("quantity follows the restock", `document.querySelector(`+jsq(input)+`).value`, "4")
		p.waitFor("form not dirty", `String(!!document.querySelector(".dirty-note") && getComputedStyle(document.querySelector(".dirty-note")).display !== "none")`, "false")
		p.noProblems()
	})

	t.Run("upload-fields-are-grid", func(t *testing.T) {
		p.t = t
		open("/admin/kitchen_sink/1/edit")
		for _, sel := range []string{`.field.k-file`, `.field.k-image`} {
			if got := p.eval(`getComputedStyle(document.querySelector(` + jsq(sel) + `)).display`); got != "grid" {
				t.Errorf("%s computes display %q, want grid", sel, got)
			}
		}
		p.noProblems()
	})

	t.Run("upload-remove-brings-the-picker-back", func(t *testing.T) {
		p.t = t
		open("/admin/kitchen_sink/1/edit")
		cover := `.dropzone[data-field="cover"]`
		if got := p.eval(`String(!!document.querySelector(` + jsq(cover+` .dz-input`) + `))`); got != "false" {
			t.Fatal("the filled cover shows its picker beside the image")
		}
		if n := p.eval(`String(document.querySelectorAll('.dropzone[data-field="gallery"] .dz-target .dz-item-remove').length)`); n != "2" {
			t.Fatalf("the gallery zone holds %s removable tiles, want 2", n)
		}
		p.eval(`(() => { document.querySelector(` + jsq(cover) + `).scrollIntoView({block: "center"}); return "" })()`)
		p.click(cover + ` .dz-remove`)
		p.waitFor("picker back", `String(!!document.querySelector(`+jsq(cover+` .dz-input`)+`) && !document.querySelector(`+jsq(cover+` .dz-current`)+`))`, "true")
		p.noProblems()
	})

	t.Run("markdown-preview", func(t *testing.T) {
		p.t = t
		open("/admin/kitchen_sink/1/edit")
		tab := `.md-edit[data-field="body"] .tab:nth-child(2)`
		p.eval(`(() => { document.querySelector(` + jsq(tab) + `).scrollIntoView({block: "center"}); return "" })()`)
		p.click(tab)
		p.waitFor("rendered preview", `document.querySelector('.md-edit[data-field="body"] .md-preview').innerHTML`, "<p>A <strong>Markdown</strong> body.</p>\n<p>With two paragraphs.</p>")
		p.waitFor("preview shown", shown(`.md-edit[data-field="body"] .md-preview`), "true")
		p.noProblems()
	})

	t.Run("last-row-menu", func(t *testing.T) {
		p.t = t
		open("/admin/kitchen_sink")
		if n := p.eval(`String(document.querySelectorAll(".table-scroll tbody tr").length)`); n != "3" {
			t.Fatalf("the kitchen sink table has %s rows, want 3", n)
		}
		trigger := `tbody tr:last-child .row-act .icon-btn`
		panel := `tbody tr:last-child .row-act .menu-panel`
		box := `(() => { const s = document.querySelector(".table-scroll"); return [s.scrollWidth, s.clientWidth, s.scrollHeight, s.clientHeight].join(",") })()`
		before := p.eval(box)
		p.click(trigger)
		p.waitFor("menu open", shown(panel), "true")
		if got := p.eval(box); got != before {
			t.Fatalf("the table scroll box went from %s to %s with the menu open", before, got)
		}
		if got := p.eval(`(() => { const s = document.querySelector(".table-scroll"); return String(s.scrollHeight === s.clientHeight && s.scrollWidth === s.clientWidth) })()`); got != "true" {
			t.Fatalf("the table scroll box scrolls: %s", p.eval(box))
		}
		if got := p.eval(`(() => { const r = document.querySelector(` + jsq(panel) + `).getBoundingClientRect(); return String(r.height > 0 && r.top >= 0 && r.left >= 0 && r.bottom <= innerHeight && r.right <= innerWidth) })()`); got != "true" {
			t.Fatalf("the menu is not inside the viewport: %s", p.eval(`JSON.stringify(document.querySelector(`+jsq(panel)+`).getBoundingClientRect())`))
		}
		if n, _ := strconv.Atoi(p.eval(`String(document.querySelectorAll(` + jsq(panel+` .menu-item`) + `).length)`)); n < 3 {
			t.Fatalf("the last row's menu has %d items, want several", n)
		}
		p.click(`.page-head h1`)
		p.waitFor("closed by a click outside", shown(panel), "false")
		p.click(trigger)
		p.waitFor("reopened", shown(panel), "true")
		p.key("Escape")
		p.waitFor("closed by Escape", shown(panel), "false")
		p.noProblems()
	})

	t.Run("dialog", func(t *testing.T) {
		p.t = t
		open("/admin/pages/components")
		backdrop := shown(`.dialog-backdrop`)
		p.click(`.dialog-trigger`)
		p.waitFor("dialog open", backdrop, "true")
		p.waitFor("focus in the dialog", `document.activeElement.id`, "dialog-field")
		p.key("Escape")
		p.waitFor("closed by Escape", backdrop, "false")
		p.waitFor("focus back on the trigger", `String(document.activeElement.classList.contains("dialog-trigger"))`, "true")
		p.click(`.dialog-trigger`)
		p.waitFor("dialog reopened", backdrop, "true")
		p.eval(`(() => { const b = document.querySelector(".dialog-backdrop"); b.dispatchEvent(new MouseEvent("click", {bubbles: true})); return "" })()`)
		p.waitFor("closed by the backdrop", backdrop, "false")
		p.noProblems()
	})

	t.Run("phone-no-overflow", func(t *testing.T) {
		p.t = t
		p.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 390, "height": 844, "deviceScaleFactor": 1, "mobile": true})
		t.Cleanup(func() {
			p.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 1280, "height": 800, "deviceScaleFactor": 1, "mobile": false})
		})
		for _, path := range []string{"/admin/kitchen_sink", "/admin/kitchen_sink/1", "/admin/kitchen_sink/1/edit"} {
			open(path)
			got := p.eval(`(() => { const d = document.documentElement; if (d.scrollWidth <= d.clientWidth) return "ok"; return d.scrollWidth + " > " + d.clientWidth + ": " + [...document.querySelectorAll("body *")].filter(e => e.getBoundingClientRect().right > d.clientWidth + 0.5 && !e.closest("[x-cloak], .table-scroll")).slice(0, 5).map(e => e.tagName + "." + [...e.classList].join(".") + "@" + Math.round(e.getBoundingClientRect().right)).join(" ") })()`)
			if got != "ok" {
				t.Errorf("%s overflows a 390px viewport: %s", path, got)
			}
		}
		p.noProblems()
	})
}

func jsq(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func findChrome(t *testing.T) string {
	t.Helper()
	if p := os.Getenv("FLETCH_CHROME"); p != "" {
		return p
	}
	for _, name := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	if runtime.GOOS == "darwin" {
		for _, p := range []string{"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome", "/Applications/Chromium.app/Contents/MacOS/Chromium"} {
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}
	}
	if os.Getenv("CI") == "true" {
		t.Fatal("CI=true but no Chrome or Chromium binary was found")
	}
	t.Skip("no Chrome or Chromium binary found")
	return ""
}

var devtoolsRE = regexp.MustCompile(`DevTools listening on (ws://\S+)`)

// cdp is a minimal Chrome DevTools Protocol client for one page.
type cdp struct {
	t    *testing.T
	c    *websocket.Conn
	next int
}

func launchChrome(t *testing.T) *cdp {
	t.Helper()
	bin := findChrome(t)
	dir, err := os.MkdirTemp("", "kitchensink-chrome-")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, bin, "--headless=new", "--disable-gpu", "--no-sandbox", "--no-first-run",
		"--no-default-browser-check", "--remote-debugging-port=0", "--user-data-dir="+dir, "about:blank")
	stderr, _ := cmd.StderrPipe()
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatalf("start %s: %v", bin, err)
	}
	t.Cleanup(func() {
		cancel()
		_ = cmd.Wait()
		_ = os.RemoveAll(dir)
	})
	found := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(stderr)
		for sc.Scan() {
			if m := devtoolsRE.FindStringSubmatch(sc.Text()); m != nil {
				found <- m[1]
			}
		}
	}()
	var browserWS string
	select {
	case browserWS = <-found:
	case <-time.After(30 * time.Second):
		t.Fatal("headless Chrome did not report its DevTools endpoint")
	}
	host := strings.TrimPrefix(browserWS, "ws://")
	host = host[:strings.Index(host, "/")]
	var pageWS string
	for deadline := time.Now().Add(10 * time.Second); pageWS == "" && time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		res, err := http.Get("http://" + host + "/json/list")
		if err != nil {
			continue
		}
		var targets []struct{ Type, WebSocketDebuggerURL string }
		err = json.NewDecoder(res.Body).Decode(&targets)
		res.Body.Close()
		if err != nil {
			t.Fatalf("decode targets: %v", err)
		}
		for _, tg := range targets {
			if tg.Type == "page" {
				pageWS = tg.WebSocketDebuggerURL
			}
		}
	}
	if pageWS == "" {
		t.Fatal("no page target in headless Chrome")
	}
	dctx, dcancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer dcancel()
	c, _, err := websocket.Dial(dctx, pageWS, nil)
	if err != nil {
		t.Fatalf("dial DevTools: %v", err)
	}
	c.SetReadLimit(64 << 20)
	t.Cleanup(func() { _ = c.CloseNow() })
	return &cdp{t: t, c: c}
}

func (p *cdp) call(method string, params map[string]any) json.RawMessage {
	p.t.Helper()
	p.next++
	id := p.next
	b, _ := json.Marshal(map[string]any{"id": id, "method": method, "params": params})
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := p.c.Write(ctx, websocket.MessageText, b); err != nil {
		p.t.Fatalf("%s: %v", method, err)
	}
	for {
		_, data, err := p.c.Read(ctx)
		if err != nil {
			p.t.Fatalf("%s: %v", method, err)
		}
		var m struct {
			ID     int
			Result json.RawMessage
			Error  *struct{ Message string }
		}
		_ = json.Unmarshal(data, &m)
		if m.ID != id {
			continue
		}
		if m.Error != nil {
			p.t.Fatalf("%s: %s", method, m.Error.Message)
		}
		return m.Result
	}
}

func (p *cdp) navigate(url string) {
	p.t.Helper()
	p.call("Page.navigate", map[string]any{"url": url})
	p.waitFor("load "+url, `document.readyState`, "complete")
}

func (p *cdp) eval(expr string) string {
	p.t.Helper()
	var r struct {
		Result struct{ Value any }
	}
	_ = json.Unmarshal(p.call("Runtime.evaluate", map[string]any{"expression": expr, "returnByValue": true}), &r)
	return fmt.Sprint(r.Result.Value)
}

func (p *cdp) waitFor(what, expr, want string) {
	p.t.Helper()
	var got string
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(25 * time.Millisecond) {
		if got = p.eval(expr); got == want {
			return
		}
	}
	p.t.Fatalf("%s: %s = %q, want %q", what, expr, got, want)
}

// click sends a trusted mouse click at the center of the element, so focus
// moves as it does for a person.
func (p *cdp) click(sel string) {
	p.t.Helper()
	raw := p.eval(`(() => { const el = document.querySelector(` + jsq(sel) + `); if (!el) return "missing"; el.scrollIntoView({block: "nearest"}); const r = el.getBoundingClientRect(); return JSON.stringify({x: r.left + r.width / 2, y: r.top + r.height / 2}) })()`)
	var at struct{ X, Y float64 }
	if err := json.Unmarshal([]byte(raw), &at); err != nil {
		p.t.Fatalf("click %s: %s", sel, raw)
	}
	for _, typ := range []string{"mouseMoved", "mousePressed", "mouseReleased"} {
		p.call("Input.dispatchMouseEvent", map[string]any{"type": typ, "x": at.X, "y": at.Y, "button": "left", "clickCount": 1})
	}
}

var keyCodes = map[string]int{"Escape": 27, "Tab": 9}

func (p *cdp) key(name string) {
	p.t.Helper()
	for _, typ := range []string{"rawKeyDown", "keyUp"} {
		p.call("Input.dispatchKeyEvent", map[string]any{"type": typ, "key": name, "code": name, "windowsVirtualKeyCode": keyCodes[name]})
	}
}

// recordProblems makes every page record CSP violations, console errors and
// warnings, and uncaught errors in window.problems.
func (p *cdp) recordProblems() {
	p.call("Page.enable", nil)
	p.call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": `
window.problems = [];
document.addEventListener("securitypolicyviolation", (e) => problems.push("csp " + e.violatedDirective + " " + e.blockedURI));
for (const k of ["warn", "error"]) {
  const orig = console[k];
  console[k] = (...a) => { problems.push(k + " " + a.map(String).join(" ")); orig.apply(console, a); };
}
window.addEventListener("error", (e) => problems.push("error " + e.message));
`})
}

func (p *cdp) noProblems() {
	p.t.Helper()
	if got := p.eval(`JSON.stringify(window.problems)`); got != "[]" {
		p.t.Fatalf("page problems: %s", got)
	}
}
