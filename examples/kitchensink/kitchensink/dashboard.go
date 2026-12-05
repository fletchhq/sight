package kitchensink

import (
	"context"
	"time"

	"github.com/fletchhq/fletch/nock"
	"github.com/fletchhq/sight"
)

var usd = sight.FormatMoney("USD")

type statusCount struct {
	Status string `db:"status"`
	N      int64  `db:"n"`
}

type recentOrder struct {
	ID         int64     `db:"id"`
	Number     string    `db:"number"`
	Status     string    `db:"status"`
	TotalCents int64     `db:"total_cents"`
	PlacedAt   time.Time `db:"placed_at"`
}

func paidOrders() *nock.SelectQuery {
	return nock.Select().From(Orders).Where(OrderStatus.In("paid", "shipped"))
}

// Metrics are every dashboard widget kind: value metrics with ranges,
// formats, a help text, a link, and lower-is-better; line and bar trends;
// donut and stacked partitions; and a table widget.
func Metrics() []*sight.Metric {
	revenue := sight.ValueMetric("revenue", "Revenue", sight.SumOf(paidOrders(), OrderTotal, OrderPlacedAt)).Format(usd).
		Ranges(sight.Days(7), sight.Days(30), sight.MonthToDate).Help("Paid and shipped orders.")
	orders := sight.ValueMetric("orders", "Orders", sight.CountOf(nock.Select().From(Orders), OrderPlacedAt)).Refresh(30 * time.Second)
	refunds := sight.ValueMetric("refunds", "Refunds", sight.CountOf(nock.Select().From(Orders).Where(OrderStatus.Eq("refunded")), OrderPlacedAt)).
		LowerIsBetter().Link("/admin/orders?f.status=refunded", "Review")
	share := sight.ValueMetric("paid_share", "Paid share", func(ctx context.Context, r sight.Range) (sight.ValueResult, error) {
		count := func(from, to time.Time, q *nock.SelectQuery) (int64, error) {
			return nock.Count(ctx, sight.Exec(ctx), q.Where(OrderPlacedAt.Gte(from.UTC()), OrderPlacedAt.Lt(to.UTC())))
		}
		bp := func(rg sight.Range) (int64, error) {
			all, err := count(rg.From, rg.To, nock.Select().From(Orders))
			if err != nil || all == 0 {
				return 0, err
			}
			paid, err := count(rg.From, rg.To, paidOrders())
			return paid * 10000 / all, err
		}
		cur, err := bp(r)
		if err != nil {
			return sight.ValueResult{}, err
		}
		prev, err := bp(r.Previous())
		return sight.ValueResult{Current: cur, Previous: prev}, err
	}).Format(sight.FormatPercentBP)
	revenueTrend := sight.TrendMetric("revenue_trend", "Revenue per day", sight.TrendOf(paidOrders(), OrderPlacedAt, OrderTotal, sight.Day)).
		Format(usd).Bars().Width(2)
	orderTrend := sight.TrendMetric("order_trend", "Orders per week", func(ctx context.Context, r sight.Range) ([]sight.Point, error) {
		rows, err := nock.All[recentOrder](ctx, sight.Exec(ctx), nock.Select(OrderID, OrderNumber, OrderStatus, OrderTotal, OrderPlacedAt).From(Orders).
			Where(OrderPlacedAt.Gte(r.From.UTC()), OrderPlacedAt.Lt(r.To.UTC())))
		if err != nil {
			return nil, err
		}
		weeks := map[time.Time]int64{}
		for _, o := range rows {
			d := o.PlacedAt.UTC().Truncate(24 * time.Hour)
			weeks[d.AddDate(0, 0, -int(d.Weekday()))]++
		}
		var out []sight.Point
		for at := r.From.UTC().Truncate(24*time.Hour).AddDate(0, 0, -int(r.From.UTC().Weekday())); at.Before(r.To); at = at.AddDate(0, 0, 7) {
			out = append(out, sight.Point{At: at, Value: weeks[at]})
		}
		return out, nil
	}).Line().Bucket(sight.Week).Ranges(sight.Days(30), sight.Days(90)).Width(2)
	byStatus := sight.PartitionMetric("by_status", "Orders by status", func(ctx context.Context, r sight.Range) ([]sight.Slice, error) {
		rows, err := nock.All[statusCount](ctx, sight.Exec(ctx), nock.Select(OrderStatus, nock.As(nock.CountAll(), "n")).From(Orders).
			Where(OrderPlacedAt.Gte(r.From.UTC()), OrderPlacedAt.Lt(r.To.UTC())).GroupBy(OrderStatus).OrderBy(nock.Desc(nock.Raw("2"))))
		if err != nil {
			return nil, err
		}
		tones := map[string]sight.Tone{"refunded": sight.Danger, "pending": sight.Warning}
		out := make([]sight.Slice, 0, len(rows))
		for _, row := range rows {
			out = append(out, sight.Slice{Label: row.Status, Value: row.N, Tone: tones[row.Status]})
		}
		return out, nil
	}).Donut()
	byCategory := sight.PartitionMetric("by_category", "Revenue by category", func(ctx context.Context, r sight.Range) ([]sight.Slice, error) {
		type catSum struct {
			Category string `db:"category"`
			Total    int64  `db:"total"`
		}
		rows, err := nock.All[catSum](ctx, sight.Exec(ctx), nock.Select(ProductCategory, nock.As(nock.Raw("SUM(orders.total_cents)"), "total")).
			From(Orders).Join(Products, ProductID.EqCol(OrderProduct)).
			Where(OrderPlacedAt.Gte(r.From.UTC()), OrderPlacedAt.Lt(r.To.UTC())).GroupBy(ProductCategory).OrderBy(nock.Desc(nock.Raw("2"))))
		if err != nil {
			return nil, err
		}
		out := make([]sight.Slice, 0, len(rows))
		for _, row := range rows {
			out = append(out, sight.Slice{Label: row.Category, Value: row.Total})
		}
		return out, nil
	}).Stacked().Format(usd).Width(2)
	recent := sight.TableWidget("recent", "Recent orders", func(ctx context.Context) ([]recentOrder, error) {
		return nock.All[recentOrder](ctx, sight.Exec(ctx), nock.Select(OrderID, OrderNumber, OrderStatus, OrderTotal, OrderPlacedAt).
			From(Orders).OrderBy(OrderPlacedAt.Desc()).Limit(6))
	},
		sight.Column[recentOrder]{Label: "Order", Cell: func(o *recentOrder) string { return o.Number }, Link: func(o *recentOrder) string { return "/admin/orders/" + itemID(o.ID) }},
		sight.Column[recentOrder]{Label: "Status", Cell: func(o *recentOrder) string { return o.Status }},
		sight.Column[recentOrder]{Label: "Total", Numeric: true, Cell: func(o *recentOrder) string { return usd(o.TotalCents) }},
		sight.Column[recentOrder]{Label: "Placed", Numeric: true, Cell: func(o *recentOrder) string { return o.PlacedAt.UTC().Format("Jan 2, 3:04 PM") }},
	).Width(4).Link("/admin/orders", "All orders")
	return []*sight.Metric{revenue, orders, refunds, share, revenueTrend, orderTrend, byStatus, byCategory, recent}
}

// SinkCards are the cards on the kitchen sink index.
func SinkCards() []*sight.Metric {
	total := sight.ValueMetric("sink_value", "Catalog value", func(ctx context.Context, _ sight.Range) (sight.ValueResult, error) {
		v, err := nock.One[struct {
			N int64 `db:"n"`
		}](ctx, sight.Exec(ctx), nock.Select(nock.As(nock.Raw("COALESCE(SUM(price_cents * quantity), 0)"), "n")).From(SinkItems))
		return sight.ValueResult{Current: v.N}, err
	}).Format(usd)
	byColor := sight.PartitionMetric("sink_colors", "By color", func(ctx context.Context, _ sight.Range) ([]sight.Slice, error) {
		type c struct {
			Color string `db:"color"`
			N     int64  `db:"n"`
		}
		rows, err := nock.All[c](ctx, sight.Exec(ctx), nock.Select(SinkColor, nock.As(nock.CountAll(), "n")).From(SinkItems).GroupBy(SinkColor))
		out := make([]sight.Slice, 0, len(rows))
		for _, r := range rows {
			out = append(out, sight.Slice{Label: r.Color, Value: r.N})
		}
		return out, err
	}).Donut().Width(2)
	return []*sight.Metric{total, byColor}
}
