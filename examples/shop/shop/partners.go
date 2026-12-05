package shop

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/fletchhq/fletch/auth/rbac"
	"github.com/fletchhq/fletch/nock"
	"github.com/fletchhq/sight"
)

// errNoPartner denies a partner-panel subject without a partner attribute.
var errNoPartner = errors.New("shop: the subject has no partner")

// partnerOf is the partner the subject belongs to.
func partnerOf(ctx context.Context) (string, error) {
	s, _ := rbac.SubjectFrom(ctx)
	if p, ok := s.Attrs["partner"].(string); ok && p != "" {
		return p, nil
	}
	return "", errNoPartner
}

// partnerScope restricts a table to the subject's partner through col.
func partnerScope(col nock.Col[string]) sight.NockOption {
	return sight.Scope(func(ctx context.Context) (nock.Expr, error) {
		p, err := partnerOf(ctx)
		if err != nil {
			return nil, err
		}
		return col.Eq(p), nil
	})
}

// partnerRevenue is the subject's own order revenue, so partners compare
// periods without seeing anyone else's numbers.
func partnerRevenue() *sight.Metric {
	sum := func(ctx context.Context, r sight.Range) (int64, error) {
		p, err := partnerOf(ctx)
		if err != nil {
			return 0, err
		}
		return nock.Scalar[int64](ctx, sight.Exec(ctx), nock.Select(nock.As(nock.Raw("COALESCE(SUM(total_cents), 0)"), "v")).From(Orders).
			Where(OrderPartner.Eq(p), OrderStatus.Neq("voided"), OrderPlacedAt.Gte(r.From.UTC()), OrderPlacedAt.Lt(r.To.UTC())))
	}
	return sight.ValueMetric("my_revenue", "Your order revenue", func(ctx context.Context, r sight.Range) (sight.ValueResult, error) {
		cur, err := sum(ctx, r)
		if err != nil {
			return sight.ValueResult{}, err
		}
		prev, err := sum(ctx, r.Previous())
		return sight.ValueResult{Current: cur, Previous: prev}, err
	}).Format(sight.FormatMoney("USD"))
}

// NewPartnerPanel is the partner portal at /partners: each partner sees
// its own orders, payout lines, and profile, and nothing of any other
// partner. Margins and uplines stay hidden: partners hold neither
// order:see-margin nor partner:see-upline.
func NewPartnerPanel(db *sql.DB, d nock.Dialect, opts ...sight.PanelOption) (*sight.Panel, error) {
	pol, err := Policy()
	if err != nil {
		return nil, err
	}
	base := []sight.PanelOption{
		sight.WithBrand(sight.Brand{Name: "BioTide Partners"}),
		sight.WithPolicy(pol),
		sight.WithTxAudit(sight.SQLAudit),
		sight.WithNav(sight.Group("Commerce", "shopping-cart"), sight.Group("Partners", "handshake")),
		sight.WithDashboard(partnerRevenue()),
	}
	p := sight.New("partners", append(base, opts...)...)
	plans := PlanResource()
	lines := PayoutLineResource(partnerScope(PayoutLineWho))
	profile := partnerResource(readOnly[Partner, string]{sight.NockRepo[Partner](Partners, PartnerID, partnerScope(PartnerID))}, plans, lines)
	payoutLineFields(lines, profile)
	orderLines := OrderLineResource(OrderLineRepo{DB: db, Dialect: d})
	if err := p.Register(
		OrderResource(OrderRepo{DB: db, Dialect: d}, orderLines),
		orderLines,
		profile,
		plans,
		lines,
	); err != nil {
		return nil, fmt.Errorf("shop: partner panel: %w", err)
	}
	return p, nil
}
