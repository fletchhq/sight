package kitchensink

import (
	"context"
	"database/sql"
	"strconv"
	"strings"
	"time"

	"github.com/fletchhq/fletch/nock"
	"github.com/fletchhq/sight"
)

// Activity is a row of the audit log.
type Activity struct {
	ID         int64
	OccurredAt time.Time
	Actor      string
	Action     string
	Resource   string
	Outcome    string
}

// ActivityRepo is a hand-written, read-only repository over the audit log.
// It reads the key-only FilterSelect and FilterDateRange filters itself.
type ActivityRepo struct{ DB *sql.DB }

const activityCols = `SELECT id, occurred_at, actor, action, resource, outcome FROM fletch_audit_log`

func scanActivity(rows interface{ Scan(...any) error }) (Activity, error) {
	var a Activity
	err := rows.Scan(&a.ID, &a.OccurredAt, &a.Actor, &a.Action, &a.Resource, &a.Outcome)
	return a, err
}

// List implements sight.Repository.
func (r ActivityRepo) List(ctx context.Context, q sight.ListQuery) (sight.Page[Activity], error) {
	var where []string
	var args []any
	if s := strings.TrimSpace(q.Search); s != "" {
		where = append(where, "(action LIKE ? OR resource LIKE ?)")
		args = append(args, "%"+s+"%", "%"+s+"%")
	}
	for _, f := range q.Filters {
		switch f.Key {
		case "outcome":
			if len(f.Values) > 0 {
				where = append(where, "outcome IN (?"+strings.Repeat(",?", len(f.Values)-1)+")")
				for _, v := range f.Values {
					args = append(args, v)
				}
			}
		case "when":
			from, to := sight.DateRange(ctx, f)
			if !from.IsZero() {
				where = append(where, "occurred_at >= ?")
				args = append(args, from.UTC())
			}
			if !to.IsZero() {
				where = append(where, "occurred_at < ?")
				args = append(args, to.UTC())
			}
		}
	}
	cond := ""
	if len(where) > 0 {
		cond = " WHERE " + strings.Join(where, " AND ")
	}
	var total int64
	if err := r.DB.QueryRowContext(ctx, "SELECT count(*) FROM fletch_audit_log"+cond, args...).Scan(&total); err != nil {
		return sight.Page[Activity]{}, err
	}
	order := " ORDER BY occurred_at DESC, id DESC"
	if len(q.Sort) > 0 && q.Sort[0].Key == "occurred_at" && !q.Sort[0].Desc {
		order = " ORDER BY occurred_at, id"
	}
	rows, err := r.DB.QueryContext(ctx, activityCols+cond+order+" LIMIT "+strconv.Itoa(q.PerPage)+" OFFSET "+strconv.Itoa(q.Offset()), args...)
	if err != nil {
		return sight.Page[Activity]{}, err
	}
	defer rows.Close()
	var out []Activity
	for rows.Next() {
		a, err := scanActivity(rows)
		if err != nil {
			return sight.Page[Activity]{}, err
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return sight.Page[Activity]{}, err
	}
	return sight.NewPage(out, q, total), nil
}

// Find implements sight.Repository.
func (r ActivityRepo) Find(ctx context.Context, id int64) (Activity, error) {
	a, err := scanActivity(r.DB.QueryRowContext(ctx, activityCols+" WHERE id = ?", id))
	if err == sql.ErrNoRows {
		return a, nock.ErrNotFound
	}
	return a, err
}

var outcomeTones = map[string]sight.Tone{"success": sight.Success, "failure": sight.Danger, "denied": sight.Warning}

var outcomes = []sight.Option{sight.Opt("success", "Success").Tone(sight.Success), sight.Opt("failure", "Failure").Tone(sight.Danger), sight.Opt("denied", "Denied").Tone(sight.Warning)}

// ActivityResource is a read-only resource: its repository has no Writer,
// so there are no create, edit, or delete routes.
func ActivityResource(db *sql.DB) *sight.Resource[Activity, int64] {
	return sight.NewResource("activity", ActivityRepo{DB: db}, sight.Labels("Activity", "Activity"), sight.Icon("zap"),
		sight.InGroup("People"), sight.Kind("activity"), sight.PerPage(25)).
		Key(func(a *Activity) int64 { return a.ID }).
		Title(func(a *Activity) string { return a.Action }).
		Fields(
			sight.DateTime("occurred_at", sight.Get(func(a *Activity) time.Time { return a.OccurredAt })).Label("When").Sortable(),
			sight.Text("action", sight.Get(func(a *Activity) string { return a.Action })).Searchable(),
			sight.Text("resource", sight.Get(func(a *Activity) string { return a.Resource })),
			sight.Text("actor", sight.Get(func(a *Activity) string { return a.Actor })),
			sight.Badge("outcome", func(a *Activity) (string, sight.Tone) {
				if t, ok := outcomeTones[a.Outcome]; ok {
					return a.Outcome, t
				}
				return a.Outcome, sight.Neutral
			}),
		).
		Filters(
			sight.FilterSelect("outcome", "Outcome", outcomes...).Multiple(),
			sight.FilterDateRange("when", "When"),
		)
}
