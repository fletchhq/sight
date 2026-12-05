package shop

import (
	"context"
	"database/sql"
	"html"
	"slices"
	"strings"

	"github.com/fletchhq/fletch/auth/rbac"
	"github.com/fletchhq/fletch/crest"
	"github.com/fletchhq/fletch/live"
	"github.com/fletchhq/fletch/nock"
	"github.com/fletchhq/sight"
)

// Roles of the back office.
var Roles = []rbac.Role{
	{Name: "owner", Permissions: []rbac.Permission{"*"}},
	{Name: "manager", Permissions: []rbac.Permission{
		"admin:access",
		"product:list", "product:view", "product:create", "product:update", "product:delete", "product:archive",
		"product:adjust-stock", "product:export",
		"category:list", "category:view", "category:create", "category:update",
		"coa_lot:list", "coa_lot:view", "coa_lot:create", "coa_lot:update", "coa_lot:delete", "coa_lot:publish",
		"order:list", "order:view", "order:refund", "order:void", "order:fulfill", "order:export", "order_line:list", "order_line:view",
		"plan:list", "plan:view", "partner:list", "partner:view", "partner:create", "partner:update",
		"payout:list", "payout:view", "payout:create", "payout:approve", "payout_line:list", "payout_line:view",
		"settings:view", "settings:update",
	}},
	{Name: "clerk", Permissions: []rbac.Permission{
		"admin:access", "product:list", "product:view", "coa_lot:list", "coa_lot:view",
		"order:list", "order:view", "order_line:list", "order_line:view", "settings:view",
	}},
	{Name: "partner", Permissions: []rbac.Permission{
		"partners:access", "order:list", "order:view", "payout_line:list", "payout_line:view", "partner:list", "partner:view",
	}},
	{Name: "customer", Permissions: []rbac.Permission{"product:list"}},
}

// Policy is the rbac policy of the panel: archived products are frozen for
// everyone but owners.
func Policy() (*rbac.Policy, error) {
	pol, err := rbac.NewPolicy(Roles...)
	if err != nil {
		return nil, err
	}
	pol.RegisterResource("product", func(_ context.Context, s rbac.Subject, perm rbac.Permission, res any) error {
		p, ok := res.(*Product)
		if ok && p.Status == "archived" && perm != "product:view" && perm != "product:list" && !slices.Contains(s.Roles, "owner") {
			return rbac.ErrForbidden
		}
		return nil
	})
	return pol, nil
}

// archive is a row action that needs product:archive and shows only for
// products that are not archived yet.
func archive() sight.ActionDef[Product, int64] {
	return sight.Action[Product, int64, struct{}]("archive", "Archive").
		When(func(_ context.Context, p *Product) bool { return p.Status != "archived" }).
		Confirm("Archive this product?").Destructive().Transactional().
		Run(func(ctx context.Context, rows []*Product, _ struct{}, _ sight.RunInfo) (sight.Result, error) {
			for _, p := range rows {
				if _, err := nock.Exec(ctx, sight.Exec(ctx), nock.Update(Products).
					Set(ProductStatus.Set("archived"), ProductActive.Set(false)).Where(ProductID.Eq(p.ID))); err != nil {
					return nil, err
				}
			}
			return sight.Toastf("Archived %s", rows[0].Name), nil
		})
}

// Markdown renders product descriptions as escaped paragraphs. A real app
// passes its own sanitizing Markdown renderer.
func Markdown(_ context.Context, src string) (crest.Component, error) {
	var b strings.Builder
	for _, para := range strings.Split(strings.TrimSpace(src), "\n\n") {
		if para = strings.TrimSpace(para); para != "" {
			b.WriteString("<p>" + html.EscapeString(para) + "</p>")
		}
	}
	return crest.RawString(b.String()), nil
}

// NewPanel defines the back office at /admin. db serves the orders
// repository; the Nock database comes from WithDB or fletch.MountAdmin.
func NewPanel(db *sql.DB, d nock.Dialect, opts ...sight.PanelOption) (*sight.Panel, error) {
	pol, err := Policy()
	if err != nil {
		return nil, err
	}
	base := []sight.PanelOption{
		sight.WithBrand(sight.Brand{Name: "Meridian Supply"}),
		sight.WithPolicy(pol),
		sight.WithTxAudit(sight.SQLAudit),
		sight.WithMarkdown(Markdown),
		sight.WithNav(sight.Group("Catalog", "package"), sight.Group("Commerce", "shopping-cart"), sight.Group("Partners", "handshake")),
		Dashboard(),
	}
	p := sight.New("admin", append(base, opts...)...)
	cats, lots := CategoryResource(), LotResource()
	products := ProductResource(cats, lots).Actions(archive(), adjustStock())
	lotFields(lots, products)
	lines := OrderLineResource(OrderLineRepo{DB: db, Dialect: d})
	orders := OrderResource(OrderRepo{DB: db, Dialect: d}, lines).Actions(voidOrder())
	orders.Pages(sight.RecordPage[Order, string]("fulfillment", "Fulfillment", func() live.Component { return &FulfillmentPage{orders: orders} },
		sight.Icon("truck"), sight.Can("order:fulfill")))
	plans, payoutLines := PlanResource(), PayoutLineResource()
	partners := PartnerResource(plans, payoutLines)
	payoutLineFields(payoutLines, partners)
	if err := p.Register(
		products,
		cats,
		lots,
		orders,
		lines,
		partners,
		plans,
		PayoutRunResource(payoutLines),
		payoutLines,
		sight.CustomPage("commission-run", "New commission run", func() live.Component { return &CommissionRunPage{} },
			sight.InGroup("Partners"), sight.Icon("wallet"), sight.Can("payout:create")),
		sight.CustomPage("settings", "Settings", func() live.Component { return &SettingsPage{} },
			sight.Icon("settings"), sight.Can("settings:view"), sight.NavOrder(100)),
	); err != nil {
		return nil, err
	}
	return p, nil
}
