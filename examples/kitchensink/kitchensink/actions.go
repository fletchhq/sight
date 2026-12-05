package kitchensink

import (
	"context"
	"time"

	"github.com/fletchhq/fletch/nock"
	"github.com/fletchhq/fletch/quiver"
	"github.com/fletchhq/sight"
)

func touch(ctx context.Context, ids []int64, set ...nock.Assignment) error {
	_, err := nock.Exec(ctx, sight.Exec(ctx), nock.Update(SinkItems).Set(append(set, SinkUpdatedAt.Set(time.Now().UTC()))...).Where(SinkID.In(ids...)))
	return err
}

func idsOf(rows []*SinkItem) []int64 {
	ids := make([]int64, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	return ids
}

// publish is a row action with no input, shown only for unpublished items.
func publish() sight.ActionDef[SinkItem, int64] {
	return sight.Action[SinkItem, int64, struct{}]("publish", "Publish").Row().
		When(func(_ context.Context, it *SinkItem) bool { return it.Status != "published" }).
		Transactional().
		Run(func(ctx context.Context, rows []*SinkItem, _ struct{}, _ sight.RunInfo) (sight.Result, error) {
			if err := touch(ctx, idsOf(rows), SinkStatus.Set("published")); err != nil {
				return nil, err
			}
			return sight.Toastf("Published %s", rows[0].Name), nil
		})
}

// feature toggles the featured flag of one row or a selection and refreshes.
func feature() sight.ActionDef[SinkItem, int64] {
	return sight.Action[SinkItem, int64, struct{}]("feature", "Toggle featured").Both().
		Transactional().
		Run(func(ctx context.Context, rows []*SinkItem, _ struct{}, _ sight.RunInfo) (sight.Result, error) {
			for _, r := range rows {
				if err := touch(ctx, []int64{r.ID}, SinkFeatured.Set(!r.Featured)); err != nil {
					return nil, err
				}
			}
			return sight.Refresh(), nil
		})
}

// AdjustInput is the form of the adjust action: one input of every kind.
type AdjustInput struct {
	Delta    int64
	Price    int64
	Color    string
	Due      time.Time
	Category string
	Notify   bool
	Reason   string
	Note     string
}

// adjust is a row and bulk action whose dialog has every action input
// kind, with field and form validation.
func adjust(cats *sight.Resource[Category, string]) sight.ActionDef[SinkItem, int64] {
	return sight.Action[SinkItem, int64, AdjustInput]("adjust", "Adjust…").Both().
		Form(
			sight.InNumber("delta", func(in *AdjustInput) *int64 { return &in.Delta }).Label("Change quantity by").Required().
				Help("Negative numbers take stock out.").Min(-1000).Max(1000).AuditValue(),
			sight.InMoney("price", func(in *AdjustInput) *int64 { return &in.Price }, "USD").Label("New price").Help("Leave at 0.00 to keep the price."),
			sight.InSelect("color", func(in *AdjustInput) *string { return &in.Color }, colors[:4]...).Label("Color"),
			sight.InDate("due", func(in *AdjustInput) *time.Time { return &in.Due }).Label("New due date"),
			sight.InBelongsTo("category", func(in *AdjustInput) *string { return &in.Category }, cats).Label("Move to category"),
			sight.InToggle("notify", func(in *AdjustInput) *bool { return &in.Notify }).Label("Notify the owner"),
			sight.InText("reason", func(in *AdjustInput) *string { return &in.Reason }).Required().MaxLen(120).AuditValue(),
			sight.InTextarea("note", func(in *AdjustInput) *string { return &in.Note }).Label("Internal note").MaxLen(500),
		).
		Validate(func(_ context.Context, rows []*SinkItem, in *AdjustInput) error {
			if in.Delta == 0 {
				return sight.FieldError("delta", "must not be zero")
			}
			for _, r := range rows {
				if r.Quantity+in.Delta < 0 {
					return sight.FieldError("delta", "would take "+r.Name+" below zero")
				}
			}
			return nil
		}).
		Transactional().
		Run(func(ctx context.Context, rows []*SinkItem, in AdjustInput, _ sight.RunInfo) (sight.Result, error) {
			for _, r := range rows {
				set := []nock.Assignment{SinkQuantity.Set(r.Quantity + in.Delta)}
				if in.Price > 0 {
					set = append(set, SinkPrice.Set(in.Price))
				}
				if in.Color != "" {
					set = append(set, SinkColor.Set(in.Color))
				}
				if !in.Due.IsZero() {
					set = append(set, SinkDueOn.Set(in.Due))
				}
				if in.Category != "" {
					set = append(set, SinkCategory.Set(in.Category))
				}
				if err := touch(ctx, []int64{r.ID}, set...); err != nil {
					return nil, err
				}
			}
			return sight.Toastf("Adjusted %d item(s)", len(rows)), nil
		})
}

// RestockInput is the restock action's form.
type RestockInput struct{ Units int64 }

// restock is a row action shown beside the quantity field on the detail
// page and the edit form, through Field.Action, instead of in the page's
// action bar.
func restock() sight.ActionDef[SinkItem, int64] {
	return sight.Action[SinkItem, int64, RestockInput]("restock", "Restock…").Row().
		Form(sight.InNumber("units", func(in *RestockInput) *int64 { return &in.Units }).Label("Units to add").Required().Min(1).Max(1000)).
		Run(func(ctx context.Context, rows []*SinkItem, in RestockInput, _ sight.RunInfo) (sight.Result, error) {
			if err := touch(ctx, []int64{rows[0].ID}, SinkQuantity.Set(rows[0].Quantity+in.Units)); err != nil {
				return nil, err
			}
			return sight.Toastf("Restocked %s", rows[0].Name), nil
		})
}

// archive is a destructive row and bulk action behind a confirmation.
func archive() sight.ActionDef[SinkItem, int64] {
	return sight.Action[SinkItem, int64, struct{}]("archive", "Archive").Both().
		When(func(_ context.Context, it *SinkItem) bool { return it.Status != "archived" }).
		Confirm("Archive these items?", "Archived items leave the Published lens and their names become read-only.").
		Destructive().Transactional().
		Run(func(ctx context.Context, rows []*SinkItem, _ struct{}, _ sight.RunInfo) (sight.Result, error) {
			if err := touch(ctx, idsOf(rows), SinkStatus.Set("archived"), SinkActive.Set(false)); err != nil {
				return nil, err
			}
			return sight.Toastf("Archived %d item(s)", len(rows)), nil
		})
}

// openInspector is a row action that redirects to the item's record page.
func openInspector() sight.ActionDef[SinkItem, int64] {
	return sight.Action[SinkItem, int64, struct{}]("inspect", "Open inspector").Row().
		Run(func(_ context.Context, rows []*SinkItem, _ struct{}, _ sight.RunInfo) (sight.Result, error) {
			return sight.Redirect("/admin/kitchen_sink/" + itemID(rows[0].ID) + "/inspector"), nil
		})
}

// ReindexJob is the job of the queued reindex action.
type ReindexJob struct {
	IDs []int64 `json:"ids"`
}

// Kind is the job's quiver kind.
func (ReindexJob) Kind() string { return "kitchensink.reindex" }

// RegisterJobs registers the reindex worker, which reports its progress to
// the run tray.
func RegisterJobs(q quiver.Queue) {
	quiver.Handle(q, func(ctx context.Context, j *quiver.Job[ReindexJob]) error {
		n := len(j.Args.IDs)
		for i := range n {
			sight.Progress(ctx, i, n, "Reindexing item "+itemID(j.Args.IDs[i]))
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(400 * time.Millisecond):
			}
		}
		sight.Progress(ctx, n, n, "Done")
		return nil
	})
}

// reindex is a queued bulk action: it runs on a worker and shows its
// progress in the run tray.
func reindex() sight.ActionDef[SinkItem, int64] {
	return sight.Action[SinkItem, int64, struct{}]("reindex", "Reindex (queued)").Both().
		JobKind(ReindexJob{}.Kind()).
		Queue(func(_ context.Context, ids []int64, _ struct{}, _ sight.RunInfo) (quiver.JobArgs, error) {
			return ReindexJob{IDs: ids}, nil
		})
}

// ship is a bulk action on orders.
func ship() sight.ActionDef[Order, int64] {
	return sight.Action[Order, int64, struct{}]("ship", "Mark shipped").Bulk().
		Confirm("Mark the selected orders as shipped?").Transactional().
		Run(func(ctx context.Context, rows []*Order, _ struct{}, _ sight.RunInfo) (sight.Result, error) {
			ids := make([]int64, len(rows))
			for i, r := range rows {
				ids[i] = r.ID
			}
			if _, err := nock.Exec(ctx, sight.Exec(ctx), nock.Update(Orders).Set(OrderStatus.Set("shipped")).Where(OrderID.In(ids...))); err != nil {
				return nil, err
			}
			return sight.Toastf("Shipped %d order(s)", len(rows)), nil
		})
}
