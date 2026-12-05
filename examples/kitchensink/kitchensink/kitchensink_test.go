package kitchensink_test

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/fletchhq/fletch/auth/rbac"
	"github.com/fletchhq/fletch/nock/sqlite"
	"github.com/fletchhq/fletch/router/secure"
	"github.com/fletchhq/sight"
	"github.com/fletchhq/sight/examples/kitchensink/kitchensink"
	"github.com/fletchhq/sight/sighttest"
)

var runRE = regexp.MustCompile(`\b[0-9a-f]{24}\b`)

var subjects = map[string]rbac.Subject{
	"olive": {Roles: []string{"owner"}, Attrs: map[string]any{"name": "Olive Owner"}},
	"vic":   {Roles: []string{"viewer"}, Attrs: map[string]any{"name": "Vic Viewer"}},
}

type env struct {
	h  http.Handler
	db *sqlite.DB
}

func newEnv(t *testing.T) env {
	t.Helper()
	db := sqlite.Memory(t)
	app, err := kitchensink.NewApp(context.Background(), db, kitchensink.Config{
		Auth:       sighttest.Auth(),
		Subject:    sighttest.Subjects(subjects),
		CSRFSecret: "kitchensink-test-csrf-secret-0123456789",
		Middleware: []func(http.Handler) http.Handler{secure.New(sight.StrictCSP())},
	})
	if err != nil {
		t.Fatal(err)
	}
	return env{h: app.Handler(), db: db}
}

// pages are every screen of the kitchen sink.
var pages = []string{
	"/admin", "/admin/kitchen_sink", "/admin/kitchen_sink?lens=by-price", "/admin/kitchen_sink?lens=featured",
	"/admin/kitchen_sink/1", "/admin/kitchen_sink/1/edit", "/admin/kitchen_sink/new", "/admin/kitchen_sink/3/edit",
	"/admin/kitchen_sink/1/inspector", "/admin/pages/components",
	"/admin/products", "/admin/products/1/edit", "/admin/categories", "/admin/tags", "/admin/users", "/admin/users/1",
	"/admin/orders", "/admin/orders/1/edit", "/admin/activity",
}

func TestEveryPageRenders(t *testing.T) {
	c := sighttest.New(t, newEnv(t).h).As("olive")
	for _, p := range pages {
		res := c.Get(p)
		if res.Status != http.StatusOK {
			t.Errorf("GET %s = %d", p, res.Status)
			continue
		}
		for _, bad := range []string{"style=", "could not load", "unsafe-eval"} {
			if strings.Contains(res.Body, bad) {
				t.Errorf("GET %s has %q", p, bad)
			}
		}
	}
}

func TestKitchenSinkShowsEveryWidget(t *testing.T) {
	c := sighttest.New(t, newEnv(t).h).As("olive")
	form := c.Get("/admin/kitchen_sink/1/edit").Body
	for _, kind := range []string{
		"k-text", "k-textarea", "k-markdown", "k-json", "k-keyvalue", "k-number", "k-money", "k-boolean", "k-toggle",
		"k-select", "k-status", "k-multiselect", "k-tags", "k-date", "k-datetime", "k-file", "k-image", "k-belongsto",
	} {
		if !strings.Contains(form, `class="field `+kind) {
			t.Errorf("the edit form has no %s field", kind)
		}
	}
	index := c.Get("/admin/kitchen_sink").Body
	if n := strings.Count(index, `aria-label="Row actions"`); n != 3 {
		t.Errorf("the kitchen sink index has %d row menus, want 3 (one per seeded row)", n)
	}
	for _, want := range []string{`data-filter="status"`, `data-filter="domain"`, `data-filter="due_on"`, `data-key="featured"`, "Catalog value", "columns-panel"} {
		if !strings.Contains(index, want) {
			t.Errorf("the kitchen sink index has no %s", want)
		}
	}
	if body := c.Get("/admin/activity").Body; !strings.Contains(body, `data-filter="outcome"`) || strings.Contains(body, "/admin/activity/new") {
		t.Error("activity is not a filtered, read-only resource")
	}
	if body := c.Get("/admin/tags").Body; !strings.Contains(body, `data-filter="trashed"`) {
		t.Error("tags have no Trashed filter")
	}
}

func TestActionsRun(t *testing.T) {
	e := newEnv(t)
	c := sighttest.New(t, e.h).As("olive")
	res := c.Post("/admin/kitchen_sink/2/actions/publish", nil)
	if res.Status != http.StatusSeeOther {
		t.Fatalf("publish = %d\n%s", res.Status, res.Body)
	}
	l := c.Live("/admin/kitchen_sink/2")
	adjust := func(values map[string]any) sighttest.Frame {
		f := l.Push("action.open", map[string]any{"key": "adjust", "row": "2"})
		if f.Err != nil {
			t.Fatalf("action.open: %v", f.Err)
		}
		run := runRE.FindString(f.Raw)
		if run == "" {
			t.Fatalf("action.open rendered no dialog: %s", f.Raw)
		}
		return l.Push("action.run", map[string]any{"run": run, "values": values})
	}
	if f := adjust(map[string]any{"delta": "5", "price": "0.00", "reason": "Restock", "color": "amber", "category": "supplies"}); f.Err != nil {
		t.Fatalf("adjust: %v", f.Err)
	}
	var status, color, cat string
	var qty int64
	if err := e.db.StdDB().QueryRow(`SELECT status, color, category, quantity FROM sink_items WHERE id = 2`).Scan(&status, &color, &cat, &qty); err != nil {
		t.Fatal(err)
	}
	if status != "published" || color != "amber" || cat != "supplies" || qty != 5 {
		t.Fatalf("item 2 after the actions = %s %s %s %d", status, color, cat, qty)
	}
	if f := adjust(map[string]any{"delta": "-99", "reason": "Shrink"}); !strings.Contains(f.Raw, "below zero") {
		t.Fatalf("an adjustment below zero was not refused: %s", f.Raw)
	}
}

func TestViewerSeesNoSecretAndNoActions(t *testing.T) {
	c := sighttest.New(t, newEnv(t).h).As("vic")
	if body := c.Get("/admin/kitchen_sink/1").Body; strings.Contains(body, "s3cr3t") {
		t.Error("a viewer sees the secret field")
	}
	if body := c.Get("/admin/kitchen_sink").Body; strings.Contains(body, `data-key="archive"`) {
		t.Error("a viewer is offered the archive action")
	}
	if res := c.Get("/admin/kitchen_sink/1/edit"); res.Status != http.StatusForbidden {
		t.Errorf("a viewer opened the edit form: %d", res.Status)
	}
}
