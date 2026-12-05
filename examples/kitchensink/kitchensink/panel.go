package kitchensink

import (
	"context"
	"database/sql"
	"html"
	"strings"

	"github.com/fletchhq/fletch/auth/rbac"
	"github.com/fletchhq/fletch/crest"
	"github.com/fletchhq/fletch/live"
	"github.com/fletchhq/sight"
)

// Roles are the panel's roles: owner sees everything; viewer can list and
// read but not change anything, see the secret field, or run actions.
var Roles = []rbac.Role{
	{Name: "owner", Permissions: []rbac.Permission{"*"}},
	{Name: "viewer", Permissions: []rbac.Permission{
		"admin:access", "components:view",
		"sink:list", "sink:view", "note:list", "note:view", "tag:list", "tag:view",
		"user:list", "user:view", "order:list", "order:view", "product:list", "product:view",
		"category:list", "category:view", "activity:list", "activity:view",
	}},
}

// Markdown renders Markdown fields as escaped paragraphs. A real app passes
// its own sanitizing renderer.
func Markdown(_ context.Context, src string) (crest.Component, error) {
	var b strings.Builder
	for _, para := range strings.Split(strings.TrimSpace(src), "\n\n") {
		if para = strings.TrimSpace(para); para != "" {
			b.WriteString("<p>" + html.EscapeString(para) + "</p>")
		}
	}
	return crest.RawString(b.String()), nil
}

// NewPanel builds the kitchen sink panel at /admin. db serves the
// read-only activity resource; the Nock database comes from WithDB or
// fletch.MountAdmin.
func NewPanel(db *sql.DB, opts ...sight.PanelOption) (*sight.Panel, error) {
	pol, err := rbac.NewPolicy(Roles...)
	if err != nil {
		return nil, err
	}
	base := []sight.PanelOption{
		sight.WithBrand(sight.Brand{Name: "Sight Kitchen Sink"}),
		sight.WithPolicy(pol),
		sight.WithTxAudit(sight.SQLAudit),
		sight.WithMarkdown(Markdown),
		sight.WithNav(sight.Group("Kitchen Sink", "box"), sight.Group("Catalog", "package"), sight.Group("People", "users")),
		sight.WithDashboard(Metrics()...),
	}
	p := sight.New("admin", append(base, opts...)...)
	cats, users, tags, notes := CategoryResource(), UserResource(), TagResource(), NoteResource()
	products := ProductResource(cats)
	orders := OrderResource(users, products).Actions(ship())
	users.Relations(sight.HasMany("orders", orders, OrderUser).Label("Orders"))
	items := SinkResource(cats, users, tags, notes).
		Actions(publish(), feature(), adjust(cats), archive(), openInspector(), reindex()).
		Cards(SinkCards()...)
	items.Pages(sight.RecordPage[SinkItem, int64]("inspector", "Inspector", func() live.Component { return &InspectorPage{items: items} },
		sight.Icon("search"), sight.Can("sink:view")))
	noteFields(notes, items)
	if err := p.Register(
		items, notes,
		sight.CustomPage("components", "Components", func() live.Component { return &ComponentsPage{} },
			sight.InGroup("Kitchen Sink"), sight.Icon("layout-dashboard"), sight.NavOrder(2), sight.Can("components:view")),
		products, cats, tags,
		users, orders, ActivityResource(db),
	); err != nil {
		return nil, err
	}
	return p, nil
}
