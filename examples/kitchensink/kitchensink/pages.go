package kitchensink

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/fletchhq/fletch/live"
	"github.com/fletchhq/fletch/nock"
	"github.com/fletchhq/sight"
	"github.com/fletchhq/sight/ui"
)

func itemID(id int64) string { return strconv.FormatInt(id, 10) }

// SendToast is the form of the components page's toast demo.
type SendToast struct {
	Message string `form:"message"`
	Tone    string `form:"tone"`
}

// Authorize lets anyone who can see the page send a toast to themselves.
func (*SendToast) Authorize(ctx context.Context) error { return sight.Require(ctx, "components:view") }

// ComponentsPage is a custom page that shows every sight/ui component and
// layout container: cards, tables, buttons, fields, badges, a dialog, a
// toast, pagination, empty states, stats, widgets, a sparkline, and
// progress bars.
type ComponentsPage struct {
	Widgets  []ui.WidgetData
	Products []productRow
	Spark    []int64
	Message  string
	Error    string
	Sent     int
}

var (
	tones       = []string{"neutral", "info", "success", "warning", "danger"}
	productCols = []ui.Column{{Label: "Product"}, {Label: "SKU"}, {Label: "Stock", Numeric: true}}
)

type productRow struct {
	Name  string `db:"name"`
	SKU   string `db:"sku"`
	Stock int64  `db:"stock"`
}

func (v *ComponentsPage) Mount(c *live.Ctx) error {
	for _, m := range Metrics() {
		switch m.Key() {
		case "revenue", "by_status", "revenue_trend":
			v.Widgets = append(v.Widgets, sight.WidgetOf(c, m, ""))
		}
	}
	rows, err := nock.All[struct {
		N int64 `db:"n"`
	}](c, sight.Exec(c), nock.Select(nock.As(nock.CountAll(), "n")).From(Orders).
		GroupBy(nock.Raw("date(placed_at)")).OrderBy(nock.Asc(nock.Raw("date(placed_at)"))))
	if err != nil {
		return err
	}
	for _, r := range rows {
		v.Spark = append(v.Spark, r.N)
	}
	v.Products, err = nock.All[productRow](c, sight.Exec(c), nock.Select(ProductName, ProductSKU, ProductStock).From(Products).OrderBy(ProductName.Asc()))
	return err
}

// Toast pushes a toast through sight.Notify, the way a custom page reports
// back without a reload.
func (v *ComponentsPage) Toast(ctx context.Context, in *SendToast) error {
	v.Error = ""
	msg := strings.TrimSpace(in.Message)
	if msg == "" {
		v.Error = "Enter a message."
		return nil
	}
	tone := sight.Tone(in.Tone)
	switch tone {
	case sight.Info, sight.Success, sight.Warning, sight.Danger:
	default:
		tone = sight.Neutral
	}
	v.Sent++
	v.Message = ""
	if c, ok := ctx.(*live.Ctx); ok {
		return sight.Notify(c, tone, msg)
	}
	return nil
}

// InspectorPage is a record page of a kitchen sink item: a summary in
// stats, its notes in a table, and its progress toward its quantity goal.
type InspectorPage struct {
	items  *sight.Resource[SinkItem, int64]
	Item   SinkItem
	Notes  []Note
	Price  string
	Due    string
	Health string
}

var noteCols = []ui.Column{{Label: "Note"}, {Label: "Pinned"}, {Label: "Created", Numeric: true}}

func (v *InspectorPage) Mount(c *live.Ctx) error {
	it, err := sight.CurrentRecord(c, v.items)
	if err != nil {
		return err
	}
	v.Item, v.Price, v.Due = *it, usd(it.PriceCents), "No due date"
	if it.DueOn != nil {
		v.Due = it.DueOn.Format("Jan 2, 2006")
	}
	v.Notes, err = nock.All[Note](c, sight.Exec(c), nock.Select().From(SinkNotes).Where(NoteItem.Eq(it.ID)).OrderBy(NoteCreated.Desc()))
	return err
}

func (v *InspectorPage) progress() ui.Progress {
	return ui.Progress{Label: "Toward a stock of 20", Value: int(min(v.Item.Quantity, 20)), Max: 20, Note: itemID(v.Item.Quantity) + " of 20", Tone: "success"}
}

func formatTime(t time.Time) string { return t.UTC().Format("Jan 2, 3:04 PM") }
