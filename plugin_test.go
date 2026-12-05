package sight_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/fletchhq/fletch/auth/rbac"
	"github.com/fletchhq/fletch/live"
	"github.com/fletchhq/sight"
)

type testPlugin struct {
	id      string
	install func(*sight.Installer) error
}

func (p testPlugin) PluginID() string { return p.id }
func (p testPlugin) Install(in *sight.Installer) error {
	if p.install == nil {
		return nil
	}
	return p.install(in)
}

func reportPlugin() testPlugin {
	return testPlugin{id: "reports", install: func(in *sight.Installer) error {
		in.Nav(sight.Group("Reports", "file-text"))
		in.Dashboard(sight.ValueMetric("rev", "Revenue", func(context.Context, sight.Range) (sight.ValueResult, error) {
			return sight.ValueResult{}, nil
		}).Can("report:revenue"))
		in.Stylesheet("/static/reports.css")
		return in.Register(sight.CustomPage("weekly", "Weekly", func() live.Component { return &reportPage{} },
			sight.InGroup("Reports"), sight.Can("report:view")))
	}}
}

func hasPerm(perms []rbac.Permission, want string) bool {
	return slices.ContainsFunc(perms, func(p rbac.Permission) bool { return string(p) == want })
}

func TestPluginInstallsDefinitionsThroughWithPlugins(t *testing.T) {
	w := newWorld(t, sight.WithPlugins(reportPlugin()))

	if got := w.panel.Plugins(); !slices.Equal(got, []string{"reports"}) {
		t.Fatalf("Plugins() = %v", got)
	}
	for _, want := range []string{"report:view", "report:revenue"} {
		if !hasPerm(w.panel.Permissions(), want) {
			t.Errorf("Permissions() lacks %s: %v", want, w.panel.Permissions())
		}
	}
	res := w.c.As("ada").Get("/admin/pages/weekly")
	wantStatus(t, res.Status, http.StatusOK, res.Body)
	if !strings.Contains(res.Body, `href="/static/reports.css"`) {
		t.Errorf("the plugin stylesheet is not linked:\n%s", res.Body)
	}
	home := w.c.As("ada").Get("/admin").Body
	if !strings.Contains(home, `href="/admin/pages/weekly"`) || !strings.Contains(home, "Reports") {
		t.Error("the plugin page or nav group is not in the sidebar")
	}
	if !strings.Contains(home, "Revenue") {
		t.Error("the plugin widget is not on the dashboard")
	}
}

func TestPluginGetsNoExtraPrivileges(t *testing.T) {
	w := newWorld(t, sight.WithPlugins(reportPlugin()))

	res := w.c.As("vera").Get("/admin/pages/weekly")
	wantStatus(t, res.Status, http.StatusForbidden, res.Body)
	if strings.Contains(w.c.As("vera").Get("/admin").Body, "/admin/pages/weekly") {
		t.Error("a plugin page behind Can is in the sidebar of a subject without it")
	}
	if strings.Contains(w.c.As("vera").Get("/admin").Body, "Revenue") {
		t.Error("a plugin widget behind Can is on the dashboard of a subject without it")
	}
	res = w.c.As("oscar").Get("/admin/pages/weekly")
	if res.Status == http.StatusOK {
		t.Errorf("a subject without panel access opened a plugin page: %d", res.Status)
	}
	wantStatus(t, w.c.Get("/admin/pages/weekly").Status, http.StatusFound, "")
}

func TestPluginResourceIsPolicyChecked(t *testing.T) {
	p := testPlugin{id: "orders-plugin", install: func(in *sight.Installer) error {
		var refunds []string
		return in.Register(orderResource(&orderRepo{}, &refunds))
	}}
	w := newWorldWith(t, func(o *orderRepo, s *store) []sight.Registrable {
		return []sight.Registrable{widgetResource(s)}
	}, sight.WithPlugins(p))

	if !hasPerm(w.panel.Permissions(), "order:refund") {
		t.Errorf("Permissions() lacks the plugin resource's permissions: %v", w.panel.Permissions())
	}
	wantStatus(t, w.c.As("ada").Get("/admin/orders").Status, http.StatusOK, "")
	wantStatus(t, w.c.As("oscar").Get("/admin/orders").Status, http.StatusForbidden, "")
}

func TestUseInstallsInOrder(t *testing.T) {
	p := sight.New("admin")
	if err := p.Use(testPlugin{id: "b"}, testPlugin{id: "a-1"}); err != nil {
		t.Fatal(err)
	}
	if err := p.Use(testPlugin{id: "c"}); err != nil {
		t.Fatal(err)
	}
	if got := p.Plugins(); !slices.Equal(got, []string{"b", "a-1", "c"}) {
		t.Errorf("Plugins() = %v, want installation order", got)
	}
	got := p.Plugins()
	got[0] = "mutated"
	if p.Plugins()[0] != "b" {
		t.Error("Plugins() returns the panel's own slice")
	}
}

func TestPluginIDIsValidated(t *testing.T) {
	for _, id := range []string{"", "Reports", "1reports", "-x", "a_b", "a b", "a.b", "a/b", "é"} {
		p := sight.New("admin")
		err := p.Use(testPlugin{id: id})
		if err == nil || !strings.Contains(err.Error(), "must match [a-z][a-z0-9-]*") {
			t.Errorf("Use(id %q) = %v", id, err)
		}
		if len(p.Plugins()) != 0 {
			t.Errorf("id %q was recorded", id)
		}
	}
	for _, id := range []string{"a", "reports", "a-b-1", "x9"} {
		if err := sight.New("admin").Use(testPlugin{id: id}); err != nil {
			t.Errorf("Use(id %q) = %v", id, err)
		}
	}
}

func TestNilPluginIsRefused(t *testing.T) {
	if err := sight.New("admin").Use(nil); err == nil || !strings.Contains(err.Error(), "nil plugin") {
		t.Errorf("Use(nil) = %v", err)
	}
}

func TestDuplicatePluginIDIsRefused(t *testing.T) {
	p := sight.New("admin")
	if err := p.Use(testPlugin{id: "reports"}); err != nil {
		t.Fatal(err)
	}
	err := p.Use(testPlugin{id: "reports"})
	if err == nil || !strings.Contains(err.Error(), `plugin "reports" is installed twice`) {
		t.Errorf("duplicate Use = %v", err)
	}
	if got := p.Plugins(); !slices.Equal(got, []string{"reports"}) {
		t.Errorf("Plugins() = %v", got)
	}

	p = sight.New("admin", sight.WithPlugins(testPlugin{id: "x"}, testPlugin{id: "x"}))
	if err := p.Adopt(nil); err == nil || !strings.Contains(err.Error(), `plugin "x" is installed twice`) {
		t.Errorf("duplicate in WithPlugins surfaced as %v", err)
	}
}

func TestUseAfterServingIsRefused(t *testing.T) {
	w := newWorld(t)
	err := w.panel.Use(testPlugin{id: "late"})
	if err == nil || !strings.Contains(err.Error(), "after the panel started serving") {
		t.Errorf("Use after serving = %v", err)
	}
	if len(w.panel.Plugins()) != 0 {
		t.Errorf("a late plugin was recorded: %v", w.panel.Plugins())
	}
}

func TestInstallerStylesheetIsValidated(t *testing.T) {
	bad := []string{
		"", "https://cdn.example/x.css", "http://cdn.example/x.css", "//cdn.example/x.css",
		"javascript:alert(1)", "data:text/css,x", "relative.css", `/a"b.css`, "/a'b.css", "/a<b.css", "/a b.css", `/a\b.css`,
	}
	for _, href := range bad {
		p := sight.New("admin")
		err := p.Use(testPlugin{id: "styled", install: func(in *sight.Installer) error {
			in.Stylesheet(href)
			return nil
		}})
		if err == nil || !strings.Contains(err.Error(), "same-origin path") {
			t.Errorf("Stylesheet(%q) = %v", href, err)
		}
		if len(p.Plugins()) != 0 {
			t.Errorf("Stylesheet(%q) left the plugin installed", href)
		}
	}
	p := sight.New("admin", sight.WithTheme(sight.Theme{Stylesheets: []string{"/theme.css"}}))
	err := p.Use(testPlugin{id: "styled", install: func(in *sight.Installer) error {
		in.Stylesheet("/static/a.css")
		in.Stylesheet("/static/a.css")
		in.Stylesheet("/static/b.css?v=2")
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
}

func TestStylesheetsAppendAfterTheTheme(t *testing.T) {
	w := newWorld(t,
		sight.WithTheme(sight.Theme{Stylesheets: []string{"/theme.css"}}),
		sight.WithPlugins(testPlugin{id: "styled", install: func(in *sight.Installer) error {
			in.Stylesheet("/static/a.css")
			in.Stylesheet("/static/a.css")
			return nil
		}}),
	)
	body := w.c.As("ada").Get("/admin").Body
	theme, plug := strings.Index(body, `href="/theme.css"`), strings.Index(body, `href="/static/a.css"`)
	if theme < 0 || plug < 0 || plug < theme {
		t.Errorf("stylesheet order wrong: theme at %d, plugin at %d", theme, plug)
	}
	if strings.Count(body, `href="/static/a.css"`) != 1 {
		t.Error("a repeated plugin stylesheet is linked twice")
	}
}

func TestFailedInstallRollsBack(t *testing.T) {
	boom := errors.New("boom")
	p := sight.New("admin", sight.WithNav(sight.Group("Base", "home")))
	var refunds []string
	if err := p.Register(orderResource(&orderRepo{}, &refunds)); err != nil {
		t.Fatal(err)
	}
	before, err := p.InspectJSON()
	if err != nil {
		t.Fatal(err)
	}
	permsBefore := p.Permissions()

	err = p.Use(testPlugin{id: "half", install: func(in *sight.Installer) error {
		in.Nav(sight.Group("Half", "x"))
		in.Dashboard(sight.ValueMetric("m", "M", nil).Can("half:metric"))
		in.Stylesheet("/static/half.css")
		if err := in.Register(sight.CustomPage("half", "Half", func() live.Component { return &reportPage{} }, sight.Can("half:view"))); err != nil {
			return err
		}
		return boom
	}})
	if !errors.Is(err, boom) || !strings.Contains(err.Error(), `plugin "half"`) {
		t.Fatalf("Use = %v", err)
	}
	after, err := p.InspectJSON()
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Errorf("a failed install changed the panel:\nbefore %s\nafter  %s", before, after)
	}
	if !slices.Equal(permsBefore, p.Permissions()) {
		t.Errorf("permissions changed: %v -> %v", permsBefore, p.Permissions())
	}
	if len(p.Plugins()) != 0 {
		t.Errorf("Plugins() = %v", p.Plugins())
	}
	if err := p.Use(testPlugin{id: "half", install: func(in *sight.Installer) error {
		return in.Register(sight.CustomPage("half", "Half", func() live.Component { return &reportPage{} }))
	}}); err != nil {
		t.Errorf("the page slug or plugin id stayed taken after the rollback: %v", err)
	}
}

func TestInstallPanicRollsBack(t *testing.T) {
	p := sight.New("admin")
	err := p.Use(testPlugin{id: "bad", install: func(in *sight.Installer) error {
		in.Stylesheet("/static/x.css")
		panic("kaboom")
	}})
	if err == nil || !strings.Contains(err.Error(), "kaboom") {
		t.Errorf("Use = %v", err)
	}
	if len(p.Plugins()) != 0 {
		t.Errorf("Plugins() = %v", p.Plugins())
	}
}

func TestIgnoredRegisterErrorStillFailsTheInstall(t *testing.T) {
	p := sight.New("admin")
	err := p.Use(testPlugin{id: "sloppy", install: func(in *sight.Installer) error {
		_ = in.Register(sight.CustomPage("Bad Slug", "x", nil))
		return nil
	}})
	if err == nil || !strings.Contains(err.Error(), "must match") {
		t.Errorf("Use = %v", err)
	}
	if len(p.Plugins()) != 0 {
		t.Errorf("Plugins() = %v", p.Plugins())
	}
}

func TestDashboardRejectsNilMetric(t *testing.T) {
	err := sight.New("admin").Use(testPlugin{id: "nilm", install: func(in *sight.Installer) error {
		in.Dashboard(nil)
		return nil
	}})
	if err == nil || !strings.Contains(err.Error(), "nil metric") {
		t.Errorf("Use = %v", err)
	}
}

func TestPluginCollidesWithExistingResource(t *testing.T) {
	var refunds []string
	p := sight.New("admin")
	if err := p.Register(orderResource(&orderRepo{}, &refunds)); err != nil {
		t.Fatal(err)
	}
	err := p.Use(testPlugin{id: "dup", install: func(in *sight.Installer) error {
		return in.Register(orderResource(&orderRepo{}, &refunds))
	}})
	if err == nil || !strings.Contains(err.Error(), `"orders" is registered twice`) {
		t.Errorf("Use = %v", err)
	}
}

func TestFailedWithPluginsSurfacesAtMount(t *testing.T) {
	p := sight.New("admin", sight.WithPlugins(testPlugin{id: "bad", install: func(*sight.Installer) error {
		return errors.New("no good")
	}}))
	err := p.Adopt(nil)
	if err == nil || !strings.Contains(err.Error(), `plugin "bad"`) || !strings.Contains(err.Error(), "no good") {
		t.Errorf("Adopt = %v", err)
	}
	if len(p.Plugins()) != 0 {
		t.Errorf("Plugins() = %v", p.Plugins())
	}
}

func TestInspectJSONListsPlugins(t *testing.T) {
	type doc struct {
		Plugins     []string `json:"plugins"`
		Permissions []string `json:"permissions"`
		Pages       []struct{ Slug string }
		Widgets     []struct{ Key string }
	}
	read := func(p *sight.Panel) doc {
		t.Helper()
		b, err := p.InspectJSON()
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), `"plugins":null`) {
			t.Fatalf("plugins is null: %s", b)
		}
		var d doc
		if err := json.Unmarshal(b, &d); err != nil {
			t.Fatal(err)
		}
		return d
	}

	empty := read(sight.New("admin"))
	if empty.Plugins == nil || len(empty.Plugins) != 0 {
		t.Errorf("a panel with no plugins has plugins = %#v", empty.Plugins)
	}

	w := newWorld(t, sight.WithPlugins(reportPlugin(), testPlugin{id: "another"}))
	d := read(w.panel)
	if !slices.Equal(d.Plugins, []string{"reports", "another"}) {
		t.Errorf("plugins = %v", d.Plugins)
	}
	if len(d.Pages) != 1 || d.Pages[0].Slug != "weekly" || len(d.Widgets) != 1 || d.Widgets[0].Key != "rev" {
		t.Errorf("the plugin's pages and widgets are not inspected: %+v", d)
	}
	if !slices.Contains(d.Permissions, "report:view") || !slices.Contains(d.Permissions, "report:revenue") {
		t.Errorf("inspect permissions = %v", d.Permissions)
	}
}

func TestInstallerExposesDefinitionsOnly(t *testing.T) {
	typ := reflect.TypeFor[*sight.Installer]()
	var got []string
	for m := range typ.Methods() {
		got = append(got, m.Name)
	}
	sort.Strings(got)
	if want := []string{"Dashboard", "Nav", "Register", "Stylesheet"}; !slices.Equal(got, want) {
		t.Errorf("*Installer methods = %v, want %v", got, want)
	}
	for f := range reflect.TypeFor[sight.Installer]().Fields() {
		if f.IsExported() {
			t.Errorf("Installer exports field %s", f.Name)
		}
	}
}

func TestPluginsInstallIndependentlyAcrossPanels(t *testing.T) {
	pl := reportPlugin()
	a, b := sight.New("admin"), sight.New("ops")
	if err := a.Use(pl); err != nil {
		t.Fatal(err)
	}
	if err := b.Use(pl); err != nil {
		t.Errorf("the same plugin on a second panel = %v", err)
	}
}
